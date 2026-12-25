// This Source Code Form is subject to the terms of the Mozilla Public License, v. 2.0.
// If a copy of the MPL was not distributed with this file, You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"context"
	"slices"
	"sync"
	"time"
)

// directLinks are the connections straight to phones nearby, past the Wi-Fi network, which the
// window can make (../mac/Direct.swift). Each is an address on this computer that leads to one phone.
type directLinks struct {
	mu   sync.Mutex
	open []string
	came chan struct{} // holds one when there is another
}

func (d *directLinks) add(address string) {
	d.mu.Lock()
	d.open = append(d.open, address)
	d.mu.Unlock()
	select {
	case d.came <- struct{}{}:
	default:
	}
}

// newest gives the last one first.
func (d *directLinks) newest() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	l := slices.Clone(d.open)
	slices.Reverse(l)
	return l
}

func (d *directLinks) forget() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.open = nil
}

const (
	worthDirect = 50e6 // bytes to copy that are worth looking for a direct link
	askDirect   = 5 * time.Second
)

// goDirect moves the phone to a direct link, if one leads to it by the end of wait. Whoever is there
// has to prove that it is the linked phone first, as on Wi-Fi.
func (p *phone) goDirect(d *directLinks, wait time.Duration) bool {
	ctx, cancel := context.WithTimeout(closing, wait)
	defer cancel()
	for {
		for _, address := range d.newest() {
			ask, done := context.WithTimeout(ctx, askDirect)
			q, err := hello(ask, "http://"+address, p.token)
			done()
			if err == nil && q.known {
				p.wifi, p.base = p.base, q.base
				return true
			}
		}
		select {
		case <-d.came:
		case <-time.After(time.Second): // the first try on a link often fails
		case <-ctx.Done():
			return false
		}
	}
}

// orWifi does something with the phone, once more over Wi-Fi when a direct link broke.
func (p *phone) orWifi(do func() error) error {
	err := do()
	if p.wifi != "" && phoneLeft(err) && closing.Err() == nil {
		p.base, p.wifi = p.wifi, ""
		err = do()
	}
	return err
}

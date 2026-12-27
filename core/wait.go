// This Source Code Form is subject to the terms of the Mozilla Public License, v. 2.0.
// If a copy of the MPL was not distributed with this file, You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"context"
	"io"
	"net/http"
	"time"
)

// how often to try a phone that isn't there. It gives up soon after its sync button was tapped.
var knockEvery = 3 * time.Second

// calls gives a phone whose sync button is tapped, until ctx ends, and those on which syncing in the
// background was turned on or off. This side keeps a request open
// for that, so that nothing here has to be open to the network.
func (s *screen) calls(ctx context.Context, phones []linked) (called, turned chan *phone) {
	called, turned = make(chan *phone), make(chan *phone)
	for _, l := range phones {
		if l.Waits {
			go l.wait(ctx, &s.bells, called, turned)
		}
	}
	return called, turned
}

func (l linked) wait(ctx context.Context, b *bells, called, turned chan<- *phone) {
	rest := func() {
		select {
		case <-time.After(knockEvery):
		case <-ctx.Done():
		}
	}
	for ctx.Err() == nil {
		if b.hears(l.Key) { // then its button comes over Bluetooth (bell.go), and it may be asleep
			rest()
			continue
		}
		began := time.Now()
		ask, done := context.WithTimeout(ctx, knockEvery)
		p, err := hello(ask, "http://"+l.Address, l.Key)
		done()
		if err == nil && p.known {
			if !p.waits {
				return
			}
			if p.wake != l.Wake {
				l.Wake = p.wake
				select {
				case turned <- p:
				case <-ctx.Done():
				}
			}
			if p.tapped(ctx) {
				select {
				case called <- p:
				case <-ctx.Done():
				}
				return
			}
		}
		if time.Since(began) < 2*knockEvery { // otherwise the phone held it as long as it wants to
			rest()
		}
	}
}

// tapped waits for the phone's sync button, which the phone lets it do for about 25 seconds.
func (p *phone) tapped(ctx context.Context) bool {
	ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	a, err := p.do(ctx, "GET", "/api/wait", "")
	if err != nil {
		return false
	}
	defer a.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(a.Body, 16))
	return a.StatusCode == http.StatusOK && string(b) == "sync"
}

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

// calls gives a phone whose sync button is tapped, until ctx ends. This side keeps a request open
// for that, so that nothing here has to be open to the network.
func calls(ctx context.Context, phones []linked) <-chan *phone {
	called := make(chan *phone)
	for _, l := range phones {
		if l.Waits {
			go l.wait(ctx, called)
		}
	}
	return called
}

func (l linked) wait(ctx context.Context, called chan<- *phone) {
	base, err := baseURL(l.Address)
	if err != nil {
		return
	}
	for ctx.Err() == nil {
		began := time.Now()
		ask, done := context.WithTimeout(ctx, knockEvery)
		p, err := hello(ask, base, l.Token)
		done()
		if err == nil && p.known {
			if !p.waits {
				return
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
			select {
			case <-time.After(knockEvery):
			case <-ctx.Done():
			}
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

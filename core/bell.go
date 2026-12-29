// This Source Code Form is subject to the terms of the Mozilla Public License, v. 2.0.
// If a copy of the MPL was not distributed with this file, You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"
)

// An iPhone suspends Rawzy soon after it leaves the screen, and then nothing on the network reaches
// it. Bluetooth still does: the window (../mac/Bell.swift, ../windows/Bell.cs) offers a Bluetooth
// service for each phone, the bell, and the phone stays connected to it. Ringing it wakes Rawzy on the
// phone, and keeps it awake while it rings. Only that goes over Bluetooth; the photos go over Wi-Fi as
// always.
type bells struct {
	mu     sync.Mutex
	near   map[string]bool // the phones that hear theirs, by key
	there  map[string]bool // the phones whose bell the window offers
	pushed pushed
	came   chan struct{} // holds one when there is something in pushed
}

// pushed are the phones that came near, or whose sync button was tapped.
type pushed struct {
	keys   []string
	called bool // one was tapped
}

var (
	// how often to wake a phone that is near to see whether it has something new
	ringEvery = 15 * time.Minute
	// and how soon again when it went away in the middle
	ringAgain = time.Minute
	// how long a phone may take to wake up and be back on Wi-Fi
	wakeUp = 20 * time.Second
)

// bell is the number of the Bluetooth service for a phone. Only the two that know the key can tell
// whose it is, and it doesn't give the key away.
func (l linked) bell() string {
	k, err := hex.DecodeString(l.Key)
	if err != nil {
		return ""
	}
	h := hmac.New(sha256.New, k)
	h.Write([]byte("Rawzy bell"))
	b := h.Sum(nil)[:16]
	b[6], b[8] = b[6]&0x0f|0x80, b[8]&0x3f|0x80 // a UUID of the kind that anyone may make up
	return fmt.Sprintf("%X-%X-%X-%X-%X", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}

// bells are those of the linked phones that listen for one. The system may ask whether this app can use
// Bluetooth, so that waits until the person wants syncing in the background, here or on the phone. On the phone
// that is asked right after linking, and then iOS asks to connect to this computer.
func (c *config) bells() (l []string) {
	for _, p := range c.phones() {
		if p.Bell && (p.Wake || !p.New && c.watching()) {
			l = append(l, p.bell())
		}
	}
	return l
}

// hear takes what the window says about a bell: "near" when its phone began to listen, "gone", or
// "called" when the sync button on the phone was tapped. "at" and an address is where the phone is on
// the Wi-Fi. "offered" is that the window has it now. The address is only a place to look: whether it is the phone, hello tells.
func (s *screen) hear(what, bell string) {
	phones := s.cfg.phones()
	i := slices.IndexFunc(phones, func(l linked) bool { return l.bell() == bell })
	if i < 0 {
		return
	}
	b, key := &s.bells, phones[i].Key
	if at, ok := strings.CutPrefix(what, "at "); ok {
		mine, _ := net.InterfaceAddrs()
		if ip, err := netip.ParseAddr(at); err == nil && local(ip, mine) {
			s.cfg.moved(key, net.JoinHostPort(at, defaultPort))
		}
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.near == nil {
		b.near, b.there = map[string]bool{}, map[string]bool{}
	}
	if what == "offered" {
		b.there[key] = true
		go (&phone{base: "http://" + phones[i].Address, key: key}).ready()
		return
	}
	b.near[key] = what != "gone"
	if what == "gone" {
		return
	}
	b.pushed.keys = append(b.pushed.keys, key)
	b.pushed.called = b.pushed.called || what == "called"
	select {
	case b.came <- struct{}{}:
	default:
	}
}

func (b *bells) hears(key string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.near[key]
}

// offer tells a phone that doesn't hear its bell yet that it is there.
func (s *screen) offer(p *phone) {
	b := &s.bells
	b.mu.Lock()
	defer b.mu.Unlock()
	if p.wake && b.there[p.key] && !b.near[p.key] {
		go p.ready()
	}
}

func (b *bells) take() (p pushed) {
	b.mu.Lock()
	defer b.mu.Unlock()
	p, b.pushed = b.pushed, pushed{}
	return p
}

// ring has the window ring the bells of these phones until the next call, and gives those that hear it.
func (s *screen) ring(phones []linked) (heard []string) {
	var ringing []string
	for _, l := range phones {
		if l.Bell && s.bells.hears(l.Key) {
			heard, ringing = append(heard, l.Key), append(ringing, l.bell())
			s.rung[l.Key] = onTheWall()
		}
	}
	s.setRinging(ringing)
	return heard
}

// keepAwake rings while photos are copied from these phones, so that they don't fall asleep in the middle,
// even when Rawzy leaves their screen. One that doesn't hear its bell yet may do so before the end.
func (s *screen) keepAwake(there []*phone) {
	var ringing []string
	for _, l := range s.cfg.phones() {
		if l.Bell && slices.ContainsFunc(there, func(p *phone) bool { return p.key == l.Key }) {
			ringing = append(ringing, l.bell())
			s.rung[l.Key] = onTheWall()
		}
	}
	s.setRinging(ringing)
}

func (s *screen) setRinging(bells []string) {
	if !slices.Equal(bells, s.ringing) {
		s.ringing = bells
		s.again()
	}
}

// reach is lastKnown for phones that are waking up: it goes on until all of those are there.
func (s *screen) reach(phones []linked, waking []string) []*phone {
	began, scanned := time.Now(), false
	for {
		phones = s.cfg.now(phones) // awake, they say where they are
		there, missing := lastKnown(phones, 3*time.Second)
		if !slices.ContainsFunc(missing, func(l linked) bool { return slices.Contains(waking, l.Key) }) {
			return there
		}
		if !scanned && time.Since(began) > wakeUp/4 { // it may have a new address
			scanned = true
			for _, p := range scan(places(missing), defaultPort, keys(missing), 2*time.Second) {
				if p.known {
					there = append(there, p)
				}
			}
			if len(there) == len(phones) {
				return there
			}
		}
		if time.Since(began) > wakeUp {
			return there
		}
		time.Sleep(wakeUp / 40)
	}
}

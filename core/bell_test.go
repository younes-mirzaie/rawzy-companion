// This Source Code Form is subject to the terms of the Mozilla Public License, v. 2.0.
// If a copy of the MPL was not distributed with this file, You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// The same key gives the same UUID on the phone (Bell.swift in Rawzy for iPhone).
func TestBellOfAKey(t *testing.T) {
	if b := (linked{Key: strings.Repeat("01", keySize)}).bell(); b != wantBell {
		t.Fatal(b)
	}
}

const wantBell = "78D8F884-03E9-8582-B3B0-521369B6C20D"

// sleeper is a phone that answers only while its bell rings, and the screen it is linked to.
func sleeper(t *testing.T, background bool) (s *screen, b string, rings, lists *atomic.Int32) {
	home := t.TempDir()
	for _, v := range []string{"XDG_CONFIG_HOME", "AppData", "HOME"} {
		t.Setenv(v, home)
	}
	rings, lists = &atomic.Int32{}, &atomic.Int32{}
	var awake atomic.Bool
	phone := newPhone(func(w http.ResponseWriter, r *http.Request) {
		if !awake.Load() {
			panic(http.ErrAbortHandler)
		}
		switch r.URL.Path {
		case "/api/hello":
			fmt.Fprint(w, `{"bell":true}`)
		case "/api/list":
			lists.Add(1)
			fmt.Fprint(w, `[{"id":"1","name":"1.dng","size":5}]`)
		default:
			fmt.Fprint(w, "12345")
		}
	})
	t.Cleanup(phone.Close)
	l := linked{Address: strings.TrimPrefix(phone.URL, "http://"), Key: mine, Bell: true}
	b = l.bell()
	show := func(v view) {
		if len(v.Bells) != 1 || v.Bells[0] != b {
			t.Error("doesn't offer the bell", v)
		}
		if on := len(v.Ring) == 1 && v.Ring[0] == b; on != awake.Swap(on) && on {
			rings.Add(1)
		}
	}
	s = &screen{cfg: &config{Phones: []linked{l}, Background: background, base: t.TempDir()}, show: show, answers: make(chan string, 1),
		changed: make(chan struct{}, 1), scanned: strings.Join(neighbors(), " "), scannedAt: time.Now(),
		due: map[string]time.Time{}, rung: map[string]time.Time{}, bells: bells{came: make(chan struct{}, 1)}}
	return s, b, rings, lists
}

// A phone that sleeps is woken when it comes near, and then left alone for a while.
func TestWakesAPhoneThatComesNear(t *testing.T) {
	s, b, rings, lists := sleeper(t, true)
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		for {
			select {
			case <-stop:
				close(done)
				return
			default:
				s.watch()
			}
		}
	}()
	defer func() { close(stop); s.changed <- struct{}{}; <-done }()
	time.Sleep(200 * time.Millisecond)
	if rings.Load() != 0 {
		t.Fatal("rang for a phone that isn't near")
	}
	s.hear("near", b)
	for i := 0; i < 100 && len(names(t, s.cfg.base)) == 0; i++ {
		time.Sleep(20 * time.Millisecond)
	}
	if n := names(t, s.cfg.base); len(n) != 1 || rings.Load() != 1 {
		t.Fatal(n, rings.Load())
	}
	time.Sleep(200 * time.Millisecond)
	s.hear("gone", b)
	s.hear("near", b)
	time.Sleep(200 * time.Millisecond)
	if lists.Load() != 1 || rings.Load() != 1 {
		t.Fatal("woke it again at once", lists.Load(), rings.Load())
	}
	s.hear("called", b)
	for i := 0; i < 100 && lists.Load() < 2; i++ {
		time.Sleep(20 * time.Millisecond)
	}
	if lists.Load() != 2 {
		t.Fatal("the button on the phone did nothing")
	}
}

// The sync button here wakes the phone, also when it isn't set to sync in the background; that the
// phone comes near doesn't start a sync then.
func TestButtonWakesPhone(t *testing.T) {
	s, b, rings, _ := sleeper(t, false)
	s.hear("near", b)
	ended := make(chan bool, 1)
	go func() {
		_, pressed := s.wait(view{Title: "Up to date", Button: "Sync again"}, time.Minute)
		ended <- pressed
	}()
	select {
	case <-ended:
		t.Fatal("nobody asked")
	case <-time.After(200 * time.Millisecond):
	}
	s.answers <- ""
	if !<-ended || rings.Load() != 0 {
		t.Fatal("the button did nothing")
	}
	left := make(chan struct{})
	go func() { s.run(); close(left) }()
	defer func() { // it waits for the next press, and must not run into another test
		for {
			select {
			case s.answers <- "":
			case <-left:
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
	}()
	for i := 0; i < 100 && len(names(t, s.cfg.base)) == 0; i++ {
		time.Sleep(20 * time.Millisecond)
	}
	if n := names(t, s.cfg.base); len(n) != 1 || rings.Load() != 1 {
		t.Fatal(n, rings.Load())
	}
}

func TestStartupFollowsBackground(t *testing.T) {
	c := &config{}
	for _, want := range []struct{ background, no, startup bool }{{false, false, false}, {true, false, true}, {true, true, false}, {false, true, false}} {
		c.Background, c.NoStartup = want.background, want.no
		if _, _, _, startup := c.shown(); startup != want.startup {
			t.Error(want, startup)
		}
	}
}

func TestNoteShowsOnce(t *testing.T) {
	var got []string
	s := &screen{cfg: &config{}, show: func(v view) { got = append(got, v.Note) }, note: "3 items synced"}
	s.again()
	s.again()
	if len(got) != 2 || got[0] != "3 items synced" || got[1] != "" {
		t.Errorf("%q", got)
	}
}

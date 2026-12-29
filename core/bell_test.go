// This Source Code Form is subject to the terms of the Mozilla Public License, v. 2.0.
// If a copy of the MPL was not distributed with this file, You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"context"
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
			fmt.Fprint(w, `{"bell":true,"wake":true}`)
		case "/api/list":
			lists.Add(1)
			fmt.Fprint(w, `[{"id":"1","name":"1.dng","size":5}]`)
		default:
			fmt.Fprint(w, "12345")
		}
	})
	t.Cleanup(phone.Close)
	l := linked{Address: strings.TrimPrefix(phone.URL, "http://"), Key: mine, Bell: true, Wake: true}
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

// A phone that hears its bell isn't asked over Wi-Fi all the time, until it doesn't hear it any more.
func TestLeavesAPhoneWithABellAlone(t *testing.T) {
	defer func(d time.Duration) { knockEvery = d }(knockEvery)
	knockEvery = 20 * time.Millisecond
	var knocks atomic.Int32
	phone := newPhone(func(w http.ResponseWriter, r *http.Request) {
		knocks.Add(1)
		panic(http.ErrAbortHandler)
	})
	defer phone.Close()
	l := linked{Address: strings.TrimPrefix(phone.URL, "http://"), Key: mine, Waits: true, Bell: true, Wake: true}
	s := &screen{cfg: &config{Phones: []linked{l}}, bells: bells{came: make(chan struct{}, 1)}}
	s.hear("near", l.bell())
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	s.calls(ctx, s.cfg.phones())
	time.Sleep(200 * time.Millisecond)
	if n := knocks.Load(); n != 0 {
		t.Fatal("knocked", n)
	}
	s.hear("gone", l.bell())
	for i := 0; i < 100 && knocks.Load() < 2; i++ {
		time.Sleep(20 * time.Millisecond)
	}
	if knocks.Load() < 2 {
		t.Fatal("didn't knock again")
	}
}

// Asked for before the phone hears the bell, as right after this app was opened, the sync goes on once it does.
func TestGoesOnWhenThePhoneComes(t *testing.T) {
	s, b, _, lists := sleeper(t, false)
	looks := make(chan bool, 9)
	show := s.show
	s.show = func(v view) {
		show(v)
		if v.Button == "Look again" {
			looks <- true
		}
	}
	done := make(chan struct{})
	go func() {
		for lists.Load() == 0 {
			s.run()
		}
		close(done)
	}()
	<-looks
	s.hear("near", b)
	for i := 0; i < 250 && lists.Load() == 0; i++ {
		time.Sleep(20 * time.Millisecond)
	}
	if lists.Load() == 0 {
		t.Fatal("still says that the phone isn't there")
	}
	for { // an answer counts only for the view that shows then
		select {
		case <-done:
			return
		case s.answers <- "":
		case <-time.After(20 * time.Millisecond):
		}
	}
}

// The sync button here wakes the phone, also when it isn't set to sync in the background; that the
// phone comes near doesn't start a sync then.
// A copy that breaks off goes on at once while the phone hears its bell, which rings all the time.
func TestGoesOnWhileThePhoneIsNear(t *testing.T) {
	var asked atomic.Int32
	server := newPhone(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/hello":
			fmt.Fprint(w, `{"bell":true,"wake":true}`)
		case "/api/list":
			fmt.Fprint(w, `[{"id":"1","name":"1.dng","size":5},{"id":"2","name":"2.dng","size":5}]`)
		default:
			if asked.Add(1) == 2 {
				panic(http.ErrAbortHandler)
			}
			fmt.Fprint(w, "12345")
		}
	})
	defer server.Close()
	l := linked{Address: strings.TrimPrefix(server.URL, "http://"), Key: mine, Bell: true, Wake: true}
	var rings []string
	s := &screen{cfg: &config{Phones: []linked{l}, Background: true, base: t.TempDir()}, answers: make(chan string, 1), changed: make(chan struct{}, 1),
		due: map[string]time.Time{}, rung: map[string]time.Time{}, bells: bells{came: make(chan struct{}, 1)}}
	s.show = func(v view) {
		if r := fmt.Sprint(v.Ring); len(rings) == 0 || rings[len(rings)-1] != r {
			rings = append(rings, r)
		}
		if v.State == "done" {
			select {
			case s.answers <- "":
			default:
			}
		}
	}
	s.hear("near", l.bell())
	p, _ := hello(t.Context(), server.URL, mine)
	s.sync([]*phone{p}, false)
	if n := names(t, s.cfg.base); len(n) != 2 || s.unsaid != (tally{}) || s.note != "" && s.note != "2 photos synced" {
		t.Fatal(n, s.unsaid, s.note)
	}
	if fmt.Sprint(rings) != fmt.Sprintf("[[%s] []]", l.bell()) {
		t.Fatal("didn't ring all the time", rings)
	}
}

func TestButtonWakesPhone(t *testing.T) {
	s, b, rings, _ := sleeper(t, false)
	s.hear("near", b)
	ended := make(chan bool, 1)
	go func() {
		pressed := s.wait(view{Title: "Up to date", Button: "Sync again"}, time.Minute)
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
		if _, _, _, startup, _ := c.shown(); startup != want.startup {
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
	s.cfg.NoNotes, s.note = true, "3 items synced"
	s.again()
	s.cfg.NoNotes = false
	s.again()
	if got[2] != "" || got[3] != "" {
		t.Errorf("turned off: %q", got)
	}
}

func TestTally(t *testing.T) {
	var a tally
	if a.String() != "" {
		t.Error(a)
	}
	for _, step := range [][2]string{{"1.dng", "1 photo"}, {"2.DNG", "2 photos"}, {"3.MOV", "2 photos and 1 video"}, {"4.mov", "2 photos and 2 videos"}} {
		if a.add(step[0], 1); a.String() != step[1] {
			t.Error(a)
		}
	}
	if b := (tally{videos: 1}); b.String() != "1 video" {
		t.Error(b)
	}
}

// The bell is offered once the person wants syncing in the background, on either side.
func TestOffersTheBellWhenWanted(t *testing.T) {
	for _, c := range []struct {
		l          linked
		background bool
		want       int
	}{{linked{Bell: true}, false, 0}, {linked{Bell: true}, true, 1}, {linked{Bell: true, Wake: true}, false, 1},
		{linked{Bell: true, Wake: true, New: true}, false, 1}, {linked{Bell: true, New: true}, true, 0}, {linked{}, true, 0}} {
		c.l.Key = mine
		if got := (&config{Phones: []linked{c.l}, Background: c.background}).bells(); len(got) != c.want {
			t.Error(c, got)
		}
	}
}

// When syncing in the background is turned on on the phone, this side offers the bell, and tells the
// phone once the window has it. Also while it still asks about a new phone.
func TestTurnedOnOnThePhone(t *testing.T) {
	for _, asks := range []bool{false, true} {
		turnOn(t, asks)
	}
}

func turnOn(t *testing.T, asks bool) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	t.Setenv("AppData", t.TempDir())
	told := make(chan struct{}, 1)
	server := newPhone(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/hello":
			fmt.Fprint(w, `{"wait":true,"bell":true,"wake":true}`)
		case "/api/bell":
			told <- struct{}{}
			w.WriteHeader(http.StatusNoContent)
		default:
			<-r.Context().Done()
		}
	})
	defer server.Close()
	l := linked{Address: strings.TrimPrefix(server.URL, "http://"), Key: mine, Bell: true, Waits: true, New: asks}
	offered := make(chan struct{}, 9)
	s := &screen{cfg: &config{Phones: []linked{l}}, answers: make(chan string, 1), changed: make(chan struct{}, 1),
		bells: bells{came: make(chan struct{}, 1)}, show: func(v view) {
			if len(v.Bells) == 1 {
				offered <- struct{}{}
			}
		}}
	ended := make(chan bool)
	go func() {
		if asks {
			if p := s.keep(&phone{base: server.URL, key: mine, waits: true, bell: true}); !p.wake {
				t.Error("forgot that it was turned on")
			}
		} else {
			s.wait(view{Title: "Up to date", Button: "Sync again"}, time.Minute)
		}
		ended <- true
	}()
	for _, c := range []chan struct{}{offered, told} {
		select {
		case <-c:
		case <-time.After(5 * time.Second):
			t.Fatal("nothing happened")
		}
		if c == offered {
			s.hear("offered", l.bell())
		}
	}
	s.answers <- ""
	<-ended
	server.CloseClientConnections()
}

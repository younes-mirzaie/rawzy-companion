// This Source Code Form is subject to the terms of the Mozilla Public License, v. 2.0.
// If a copy of the MPL was not distributed with this file, You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"fmt"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// In the background a phone that comes and goes, and pauses in the middle, ends up copied whole.
func TestBackgroundGoesOnAfterPauses(t *testing.T) {
	home := t.TempDir()
	for _, v := range []string{"XDG_CONFIG_HOME", "AppData", "HOME"} {
		t.Setenv(v, home)
	}
	defer func(a, b, c time.Duration) { lookAgain, syncAgain, goOn = a, b, c }(lookAgain, syncAgain, goOn)
	lookAgain, syncAgain, goOn = 20*time.Millisecond, 20*time.Millisecond, 20*time.Millisecond
	var raws, hellos atomic.Int32
	phone := newPhone(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/hello":
			if hellos.Add(1) < 3 {
				panic(http.ErrAbortHandler) // asleep
			}
			fmt.Fprint(w, `{}`)
		case r.URL.Path == "/api/list":
			fmt.Fprint(w, `[{"id":"1","name":"1.dng","size":5},{"id":"2","name":"2.dng","size":5},{"id":"3","name":"3.dng","size":5}]`)
		case raws.Add(1)%2 == 0:
			http.Error(w, "The phone is pausing.", http.StatusServiceUnavailable)
		default:
			fmt.Fprint(w, "12345")
		}
	})
	defer phone.Close()
	var seen []string
	c := &config{Phones: []linked{{Address: strings.TrimPrefix(phone.URL, "http://"), Key: mine}}, Background: true, base: t.TempDir()}
	s := &screen{cfg: c, show: func(v view) { seen = append(seen, v.Title) }, answers: make(chan string), changed: make(chan struct{}, 1),
		scanned: strings.Join(neighbors(), " "), scannedAt: time.Now(), due: map[string]time.Time{}, rung: map[string]time.Time{}}
	for i := 0; i < 50 && s.synced.IsZero(); i++ {
		if s.watch() {
			t.Fatal("nobody pressed the button")
		}
	}
	if n := names(t, c.base); len(n) != 3 || s.synced.IsZero() {
		t.Fatal(n, seen)
	}
	if seen[0] != "Waiting for your phone" || seen[len(seen)-1] != "Up to date" {
		t.Fatal(seen)
	}
}

// A new phone's folder can be changed before anything is copied, but not to that of another phone.
func TestConfirmsNewPhone(t *testing.T) {
	home := t.TempDir()
	for _, v := range []string{"XDG_CONFIG_HOME", "AppData", "HOME"} {
		t.Setenv(v, home)
	}
	base, own := t.TempDir(), t.TempDir()
	c := &config{Phones: []linked{{Address: "192.168.1.20:8096", Key: "a", Name: "Lumia"}}, base: base}
	c.remember(&phone{base: "http://192.168.1.30:8096", key: "b", name: "iPhone"})
	views := make(chan view, 1)
	s := &screen{cfg: c, show: func(v view) { views <- v }, answers: make(chan string), places: make(chan string, 1)}
	done := make(chan bool)
	go func() { s.confirm(linked{Key: "b"}.mark()); close(done) }()
	if v := <-views; v.Answer != "iPhone" || v.Place != filepath.Join(base, "iPhone") || v.Button == "" {
		t.Fatal(v)
	}
	s.places <- base
	if v := <-views; !strings.HasPrefix(v.Error, "Lumia already") || v.Place != filepath.Join(base, "iPhone") {
		t.Fatal(v)
	}
	s.places <- own
	if v := <-views; v.Error != "" || v.Place != own {
		t.Fatal(v)
	}
	s.answers <- " Trip "
	<-done
	if l := loadConfig().phones()[1]; l.New || l.name() != "Trip" || l.Folder != own {
		t.Fatal(l)
	}
}

// The sync button on a phone starts a sync here, with and without syncing in the background, also
// when the phone was away at first.
func TestPhoneAsksForSync(t *testing.T) {
	defer func(d time.Duration) { knockEvery = d }(knockEvery)
	knockEvery = 50 * time.Millisecond
	for _, background := range []bool{false, true} {
		home := t.TempDir()
		for _, v := range []string{"XDG_CONFIG_HOME", "AppData", "HOME"} {
			t.Setenv(v, home)
		}
		var hellos, waits, lists atomic.Int32
		phone := newPhone(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/api/hello":
				if hellos.Add(1) < 3 {
					panic(http.ErrAbortHandler)
				}
				fmt.Fprint(w, `{"wait":true}`)
			case "/api/wait":
				if waits.Add(1) == 1 {
					w.WriteHeader(http.StatusNoContent)
				} else {
					fmt.Fprint(w, "sync")
				}
			case "/api/list":
				lists.Add(1)
				fmt.Fprint(w, `[{"id":"1","name":"1.dng","size":5}]`)
			default:
				fmt.Fprint(w, "12345")
			}
		})
		c := &config{Phones: []linked{{Address: strings.TrimPrefix(phone.URL, "http://"), Key: mine, Waits: true}}, Background: background, base: t.TempDir()}
		s := &screen{cfg: c, show: func(view) {}, answers: make(chan string), changed: make(chan struct{}, 1), due: map[string]time.Time{}, rung: map[string]time.Time{}}
		if !s.wait(view{Title: "Up to date", Button: "Sync again"}, time.Minute) || s.caller == nil {
			t.Fatal("the button on the phone did nothing")
		}
		go s.run()
		for i := 0; i < 100 && len(names(t, c.base)) == 0; i++ {
			time.Sleep(20 * time.Millisecond)
		}
		if n := names(t, c.base); len(n) != 1 || waits.Load() < 2 || !c.phones()[0].Waits {
			t.Fatal(background, n, waits.Load())
		}
		phone.CloseClientConnections()
	}
}

// A linked phone that isn't found never brings up the QR code, also when a phone answers that isn't
// linked. The screen says what is wrong.
func TestNotFoundShowsNoCode(t *testing.T) {
	home := t.TempDir()
	for _, v := range []string{"XDG_CONFIG_HOME", "AppData", "HOME"} {
		t.Setenv(v, home)
	}
	views := make(chan view, 1)
	c := &config{Phones: []linked{{Address: "127.0.0.1:1", Key: theirs}}, base: t.TempDir()}
	s := &screen{cfg: c, show: func(v view) { views <- v }, answers: make(chan string, 1), changed: make(chan struct{}, 1),
		due: map[string]time.Time{}, rung: map[string]time.Time{}}
	go s.connect()
	v := <-views
	for ; v.Busy; v = <-views {
	}
	if v.QR != nil || v.Ask != "" || v.Button != "Look again" || v.Detail == "" {
		t.Fatal(v)
	}
	if v = unfound(c.phones(), true); v.QR != nil || !strings.Contains(v.Detail, "isn't linked") {
		t.Fatal(v)
	}
}

// A button pressed for one view doesn't answer the next.
func TestLateAnswer(t *testing.T) {
	s := &screen{cfg: &config{}, show: func(view) {}, answers: make(chan string, 1)}
	s.answers <- "late"
	s.put(view{Title: "Phone linked", Button: "Start syncing"})
	select {
	case a := <-s.answers:
		t.Fatal(a)
	default:
	}
}

func TestAgo(t *testing.T) {
	now := time.Date(2026, 3, 10, 12, 0, 0, 0, time.UTC)
	for age, want := range map[time.Duration]string{
		-time.Minute:     "just now",
		59 * time.Second: "just now",
		time.Minute:      "1 minute ago",
		59 * time.Minute: "59 minutes ago",
		time.Hour:        "1 hour ago",
		23 * time.Hour:   "23 hours ago",
		24 * time.Hour:   "yesterday",
		48 * time.Hour:   "2 days ago",
		167 * time.Hour:  "6 days ago",
		168 * time.Hour:  "Mar 3, 2026",
	} {
		if got := ago(now.Add(-age), now); got != want {
			t.Errorf("%v: %q, not %q", age, got, want)
		}
	}
}

// Without a network there is no QR code to scan, and it comes once there is one.
func TestLinkingWaitsForNetwork(t *testing.T) {
	defer func(f func() bool, d time.Duration) { offline, lookEvery = f, d }(offline, lookEvery)
	var off atomic.Bool
	off.Store(true)
	offline, lookEvery = off.Load, 20*time.Millisecond
	views := make(chan view, 1)
	s := &screen{cfg: &config{base: t.TempDir()}, show: func(v view) { views <- v }, answers: make(chan string, 1)}
	done := make(chan *phone)
	go func() { done <- s.link(true) }()
	if v := <-views; v.Title != "No network" || v.QR != nil || v.Button != "Cancel" {
		t.Fatal(v)
	}
	off.Store(false)
	if v := <-views; v.QR == nil || v.Button != "Cancel" {
		t.Fatal(v)
	}
	off.Store(true)
	if v := <-views; v.Title != "No network" || v.QR != nil {
		t.Fatal(v)
	}
	s.answers <- ""
	if p := <-done; p != nil {
		t.Fatal(p)
	}
}

func TestLocalNetworks(t *testing.T) {
	const up = net.FlagUp | net.FlagBroadcast
	for name, flags := range map[string]net.Flags{"en0": up, "Wi-Fi": up, "vEthernet (External)": up} {
		if !isLocal(name, flags) {
			t.Error(name)
		}
	}
	for name, flags := range map[string]net.Flags{"en1": 0, "lo0": net.FlagUp | net.FlagLoopback, "utun3": net.FlagUp | net.FlagPointToPoint,
		"vEthernet (WSL (Hyper-V firewall))": up, "vEthernet (Default Switch)": up} {
		if isLocal(name, flags) {
			t.Error(name)
		}
	}
}

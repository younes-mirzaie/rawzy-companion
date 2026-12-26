// This Source Code Form is subject to the terms of the Mozilla Public License, v. 2.0.
// If a copy of the MPL was not distributed with this file, You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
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
	key := sha256.Sum256([]byte("mine"))
	var raws, hellos atomic.Int32
	phone := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/hello":
			if hellos.Add(1) < 3 {
				panic(http.ErrAbortHandler) // asleep
			}
			m := hmac.New(sha256.New, key[:])
			m.Write([]byte(r.URL.Query().Get("nonce")))
			fmt.Fprintf(w, `{"app":"Raw Photos","proof":%q}`, hex.EncodeToString(m.Sum(nil)))
		case r.URL.Path == "/api/list":
			fmt.Fprint(w, `[{"id":"1","name":"1.dng","size":5},{"id":"2","name":"2.dng","size":5},{"id":"3","name":"3.dng","size":5}]`)
		case raws.Add(1)%2 == 0:
			http.Error(w, "The phone is pausing.", http.StatusServiceUnavailable)
		default:
			fmt.Fprint(w, "12345")
		}
	}))
	defer phone.Close()
	var seen []string
	c := &config{Phones: []linked{{Address: strings.TrimPrefix(phone.URL, "http://"), Token: "mine"}}, Background: true, base: t.TempDir()}
	s := &screen{cfg: c, show: func(v view) { seen = append(seen, v.Title) }, answers: make(chan string), changed: make(chan struct{}, 1),
		scanned: strings.Join(neighbors(), " "), scannedAt: time.Now(), due: map[string]time.Time{}}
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
	c := &config{Phones: []linked{{Address: "192.168.1.20:8096", Token: "a", Name: "Lumia"}}, base: base}
	c.remember(&phone{base: "http://192.168.1.30:8096", token: "b", name: "iPhone"})
	views := make(chan view, 1)
	s := &screen{cfg: c, show: func(v view) { views <- v }, answers: make(chan string), places: make(chan string, 1)}
	done := make(chan bool)
	go func() { s.confirm(who("b")); close(done) }()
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
		key := sha256.Sum256([]byte("mine"))
		var hellos, waits, lists atomic.Int32
		phone := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/api/hello":
				if hellos.Add(1) < 3 {
					panic(http.ErrAbortHandler)
				}
				m := hmac.New(sha256.New, key[:])
				m.Write([]byte(r.URL.Query().Get("nonce")))
				fmt.Fprintf(w, `{"app":"Raw Photos","proof":%q,"wait":true}`, hex.EncodeToString(m.Sum(nil)))
			case "/api/wait":
				if c, err := r.Cookie("raws"); err != nil || c.Value != "mine" {
					w.WriteHeader(http.StatusUnauthorized)
				} else if waits.Add(1) == 1 {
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
		}))
		c := &config{Phones: []linked{{Address: strings.TrimPrefix(phone.URL, "http://"), Token: "mine", Waits: true}}, Background: background, base: t.TempDir()}
		s := &screen{cfg: c, show: func(view) {}, answers: make(chan string), changed: make(chan struct{}, 1), due: map[string]time.Time{}}
		if _, pressed := s.wait(view{Title: "Up to date", Button: "Sync again"}, time.Minute); !pressed || s.caller == nil {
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

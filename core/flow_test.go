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
	c := &config{Phones: []linked{{Address: strings.TrimPrefix(phone.URL, "http://"), Token: "mine"}}, Background: true}
	s := &screen{cfg: c, folder: t.TempDir(), show: func(v view) { seen = append(seen, v.Title) }, answers: make(chan string), changed: make(chan struct{}, 1),
		scanned: strings.Join(neighbors(), " "), scannedAt: time.Now(), due: map[string]time.Time{}}
	for i := 0; i < 50 && s.synced.IsZero(); i++ {
		if s.watch() {
			t.Fatal("nobody pressed the button")
		}
	}
	if n := names(t, s.folder); len(n) != 3 || s.synced.IsZero() {
		t.Fatal(n, seen)
	}
	if seen[0] != "Waiting for the phone" || seen[len(seen)-1] != "Up to date" {
		t.Fatal(seen)
	}
}

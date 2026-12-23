// This Source Code Form is subject to the terms of the Mozilla Public License, v. 2.0.
// If a copy of the MPL was not distributed with this file, You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func fakePhone(t *testing.T, short bool) *phone {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if short {
			w.Header().Set("Content-Length", "10")
		}
		fmt.Fprint(w, "12345")
	}))
	t.Cleanup(s.Close)
	return &phone{base: s.URL}
}

func names(t *testing.T, dir string) (l []string) {
	e, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range e {
		l = append(l, f.Name())
	}
	return
}

func TestAddsOnlyWhatIsMissing(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "a.dng"), []byte("edited here"), 0o644)
	l := []photo{{ID: "1", Name: "a.dng", Size: 5}, {ID: "2", Name: "b.dng", Size: 5, Date: 1700000000000}, {ID: "3", Name: "../c.dng", Size: 5}}
	if err := syncTo(dir, fakePhone(t, false), l); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "a.dng")); string(b) != "edited here" {
		t.Fatal("replaced a file that was there")
	}
	if n := names(t, dir); len(n) != 2 || n[1] != "b.dng" {
		t.Fatal(n)
	}
	if n := names(t, filepath.Dir(dir)); len(n) != 1 {
		t.Fatal("wrote outside the folder", n)
	}
	if s, _ := os.Stat(filepath.Join(dir, "b.dng")); !s.ModTime().Equal(time.UnixMilli(1700000000000)) {
		t.Fatal("wrong date")
	}
}

func TestBrokenCopyLeavesNothing(t *testing.T) {
	for _, short := range []bool{true, false} {
		dir := t.TempDir()
		size := int64(10)
		if err := syncTo(dir, fakePhone(t, short), []photo{{ID: "1", Name: "a.dng", Size: size}}); !errors.Is(err, errStopped) {
			t.Fatal(err)
		}
		if n := names(t, dir); len(n) != 0 {
			t.Fatal(n)
		}
	}
}

func TestSilentPhone(t *testing.T) {
	defer func(d time.Duration) { stall = d }(stall)
	stall = 100 * time.Millisecond
	quit := make(chan bool)
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "10")
		fmt.Fprint(w, "123")
		w.(http.Flusher).Flush()
		<-quit
	}))
	defer s.Close()
	defer close(quit)
	if err := syncTo(t.TempDir(), &phone{base: s.URL}, []photo{{ID: "1", Name: "a.dng", Size: 10}}); !errors.Is(err, errStopped) {
		t.Fatal(err)
	}
}

func TestAddresses(t *testing.T) {
	for in, want := range map[string]string{
		"192.168.1.20": "http://192.168.1.20:8096", " 192.168.1.20:9000 ": "http://192.168.1.20:9000",
		"http://192.168.1.20:8096/": "http://192.168.1.20:8096", "": "", "hello there": "",
	} {
		if got, _ := baseURL(in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
}

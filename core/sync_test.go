// This Source Code Form is subject to the terms of the Mozilla Public License, v. 2.0.
// If a copy of the MPL was not distributed with this file, You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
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
	if n, err := syncTo(dir, fakePhone(t, false), l, nil, func(progress) {}); err != nil || n != 1 {
		t.Fatal(n, err)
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
		if _, err := syncTo(dir, fakePhone(t, short), []photo{{ID: "1", Name: "a.dng", Size: size}}, nil, func(progress) {}); !errors.Is(err, errStopped) {
			t.Fatal(err)
		}
		if n := names(t, dir); len(n) != 0 {
			t.Fatal(n)
		}
	}
}

func TestGoesOnWhereItStopped(t *testing.T) {
	for _, changed := range []bool{false, true} {
		dir := t.TempDir()
		content, tag, cut := "0123456789", `"1"`, true
		var asked []string
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			asked = append(asked, r.Header.Get("Range"))
			w.Header().Set("ETag", tag)
			if cut {
				w.Header().Set("Content-Length", "10")
				io.WriteString(w, content[:4])
				return
			}
			http.ServeContent(w, r, "a.mov", time.Time{}, strings.NewReader(content))
		}))
		p, l := &phone{base: s.URL}, []photo{{ID: "1", Name: "a.mov", Size: 10}}
		if _, err := syncTo(dir, p, l, nil, func(progress) {}); !errors.Is(err, errStopped) {
			t.Fatal(err)
		}
		if n := names(t, dir); len(n) != 1 || n[0] != "a.mov.part" {
			t.Fatal(n)
		}
		cut = false
		if changed {
			content, tag = "abcdefghij", `"2"`
		}
		if n, err := syncTo(dir, p, l, nil, func(progress) {}); n != 1 || err != nil {
			t.Fatal(n, err)
		}
		if b, _ := os.ReadFile(filepath.Join(dir, "a.mov")); string(b) != content || asked[1] != "bytes=4-" || len(unfinished) != 0 {
			t.Fatal(string(b), asked, unfinished)
		}
		s.Close()
	}
}

func TestDirectLink(t *testing.T) {
	content := strings.Repeat("0123456789", 6e6)
	broken := false
	serve := func(direct bool) (*httptest.Server, *int) {
		n := new(int)
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/api/hello" {
				key := sha256.Sum256([]byte("mine"))
				mac := hmac.New(sha256.New, key[:])
				mac.Write([]byte(r.URL.Query().Get("nonce")))
				fmt.Fprintf(w, `{"app":"Raw Photos","direct":true,"proof":"%x"}`, mac.Sum(nil))
				return
			}
			*n++
			w.Header().Set("ETag", `"1"`)
			if direct && broken {
				w.Header().Set("Content-Length", fmt.Sprint(len(content)))
				io.WriteString(w, content[:30e6])
				return
			}
			http.ServeContent(w, r, "a.mov", time.Time{}, strings.NewReader(content))
		}))
		t.Cleanup(s.Close)
		return s, n
	}
	wifi, onWifi := serve(false)
	link, onLink := serve(true)
	for _, broken = range []bool{false, true} {
		*onWifi, *onLink = 0, 0
		d := &directLinks{came: make(chan struct{}, 1)}
		p := &phone{base: wifi.URL, token: "mine"}
		time.AfterFunc(50*time.Millisecond, func() { d.add(strings.TrimPrefix(link.URL, "http://")) })
		dir, done := t.TempDir(), int64(0)
		n, err := syncTo(dir, p, []photo{{ID: "1", Name: "a.mov", Size: int64(len(content))}},
			func(w time.Duration) bool { return p.goDirect(d, w) }, func(at progress) { done = max(done, at.done) })
		if n != 1 || err != nil || done > int64(len(content)) {
			t.Fatal(n, err, done)
		}
		if b, _ := os.ReadFile(filepath.Join(dir, "a.mov")); string(b) != content {
			t.Fatal("not the same")
		}
		if *onLink != 1 || (*onWifi == 1) != broken || (p.base == wifi.URL) != broken {
			t.Fatal(broken, *onLink, *onWifi, p.base)
		}
	}
	d := &directLinks{came: make(chan struct{}, 1)}
	d.add(strings.TrimPrefix(link.URL, "http://"))
	if p := (&phone{base: wifi.URL, token: "another"}); p.goDirect(d, 50*time.Millisecond) || p.base != wifi.URL {
		t.Fatal("went to a phone that isn't linked")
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
	if _, err := syncTo(t.TempDir(), &phone{base: s.URL}, []photo{{ID: "1", Name: "a.dng", Size: 10}}, nil, func(progress) {}); !errors.Is(err, errStopped) {
		t.Fatal(err)
	}
}

// helloPhone answers like the phone does for one paired token.
func helloPhone(t *testing.T, address, token string) (sawToken *bool) {
	l, err := net.Listen("tcp", address)
	if err != nil {
		t.Skip("this system has no ", address)
	}
	sawToken = new(bool)
	s := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*sawToken = *sawToken || r.Header.Get("Cookie") != ""
		key := sha256.Sum256([]byte(token))
		who := sha256.Sum256(key[:])
		proof := ""
		if r.URL.Query().Get("who") == hex.EncodeToString(who[:8]) {
			m := hmac.New(sha256.New, key[:])
			m.Write([]byte(r.URL.Query().Get("nonce")))
			proof = hex.EncodeToString(m.Sum(nil))
		}
		fmt.Fprintf(w, `{"app":"Raw Photos","proof":%q}`, proof)
	})}
	go s.Serve(l)
	t.Cleanup(func() { s.Close() })
	return
}

func TestScanFindsThePairedPhone(t *testing.T) {
	_, port, _ := net.SplitHostPort(freeAddress(t))
	other := helloPhone(t, "127.0.0.21:"+port, "someone else's")
	helloPhone(t, "127.0.0.22:"+port, "mine")
	hosts := []string{"127.0.0.20", "127.0.0.21", "127.0.0.22"}
	var known []string
	for _, p := range scan(hosts, port, []string{"mine"}, time.Second) {
		if p.known {
			known = append(known, p.base)
		}
	}
	if len(known) != 1 || known[0] != "http://127.0.0.22:"+port {
		t.Fatal(known)
	}
	for _, p := range scan(hosts, port, []string{""}, time.Second) {
		if p.known {
			t.Fatal("known without a token")
		}
	}
	if there, missing := lastKnown([]linked{{Address: "127.0.0.21:" + port, Token: "mine"}, {Address: "127.0.0.22:" + port, Token: "mine"}}, time.Second); len(there) != 1 || len(missing) != 1 {
		t.Fatal(there, missing)
	}
	both := 0
	for _, p := range scan(hosts, port, []string{"mine", "someone else's"}, time.Second) {
		if p.known {
			both++
		}
	}
	if both != 2 {
		t.Fatal("found", both, "of two linked phones")
	}
	if *other {
		t.Fatal("sent the token to another phone")
	}
}

func freeAddress(t *testing.T) string {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().String()
}

func TestAround(t *testing.T) {
	for in, want := range map[string]int{"192.168.1.20/24": 253, "192.168.4.1/22": 1021, "10.1.2.3/8": 253, "172.20.10.2/28": 13, "10.0.0.1/32": 0} {
		ip, n, _ := net.ParseCIDR(in)
		n.IP = ip
		if got := around(n); len(got) != want {
			t.Errorf("%s: %d", in, len(got))
		}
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

func TestClosingMidCopy(t *testing.T) {
	defer func() { closing, stopCopying = context.WithCancel(context.Background()) }()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write(make([]byte, 1000))
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer s.Close()
	dir := t.TempDir()
	_, err := syncTo(dir, &phone{base: s.URL}, []photo{{ID: "1", Name: "a.dng", Size: 2000}}, nil, func(progress) { stopCopying() })
	if err == nil || len(names(t, dir)) != 0 {
		t.Fatal(err, names(t, dir))
	}
}

func TestPhotoFolder(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("LocalAppData", home)
	installed := filepath.Join(home, "Applications", "Rawzy.app")
	if runtime.GOOS == "windows" {
		installed = filepath.Join(home, "Programs", "Sync", "Rawzy.exe")
	}
	if f := photoFolder(installed, &config{}); f != "" {
		t.Fatal("photos among the apps", f)
	}
	if f := photoFolder(installed, &config{Folder: "chosen"}); f != "chosen" {
		t.Fatal(f)
	}
	photos := filepath.Join(home, "Photos")
	os.Mkdir(photos, 0o755)
	if f := photoFolder(filepath.Join(photos, "x"), &config{}); f != photos || len(names(t, photos)) != 0 {
		t.Fatal(f, names(t, photos))
	}
	if f := photoFolder(filepath.Join(home, "missing", "x"), &config{}); f != "" {
		t.Fatal("photos where nothing can be written", f)
	}
}

// A phone that clears copied photos hears of exact copies only, whether made now or earlier.
func TestProvesExactCopies(t *testing.T) {
	sum := sha256.Sum256([]byte("12345"))
	var proven, wrong []string
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			fmt.Fprint(w, "12345")
			return
		}
		id := strings.TrimPrefix(r.URL.Path, "/api/copied/")
		if b, _ := io.ReadAll(r.Body); id == "damaged" || string(b) != hex.EncodeToString(sum[:]) {
			wrong = append(wrong, id)
			w.WriteHeader(http.StatusConflict)
			return
		}
		proven = append(proven, id)
	}))
	defer s.Close()
	dir := t.TempDir()
	for name, text := range map[string]string{"same.dng": "12345", "edited.dng": "1234x", "longer.dng": "123456", "done.dng": "12345", "off.dng": "12345"} {
		os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644)
	}
	no, yes := false, true
	l := []photo{{ID: "same", Name: "same.dng", Size: 5, Copied: &no}, {ID: "edited", Name: "edited.dng", Size: 5, Copied: &no}, {ID: "longer", Name: "longer.dng", Size: 5, Copied: &no},
		{ID: "done", Name: "done.dng", Size: 5, Copied: &yes}, {ID: "off", Name: "off.dng", Size: 5}, {ID: "new", Name: "new.dng", Size: 5, Copied: &no}}
	for range 2 {
		if _, err := syncTo(dir, &phone{base: s.URL}, l, nil, func(progress) {}); err != nil {
			t.Fatal(err)
		}
		l[0].Copied, l[5].Copied = &yes, &yes
	}
	if fmt.Sprint(proven, wrong) != "[new same] [edited]" {
		t.Fatal(proven, wrong)
	}
	if n, err := syncTo(dir, &phone{base: s.URL}, []photo{{ID: "damaged", Name: "damaged.dng", Size: 5, Copied: &no}}, nil, func(progress) {}); n != 0 || !errors.Is(err, errDiffers) {
		t.Fatal(n, err)
	}
	if n := names(t, dir); len(n) != 6 {
		t.Fatal("kept a damaged copy or removed another file", n)
	}
}

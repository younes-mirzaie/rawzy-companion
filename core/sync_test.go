// This Source Code Form is subject to the terms of the Mozilla Public License, v. 2.0.
// If a copy of the MPL was not distributed with this file, You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"context"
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
	s := newPhone(func(w http.ResponseWriter, r *http.Request) {
		if short {
			w.Header().Set("Content-Length", "10")
		}
		fmt.Fprint(w, "12345")
	})
	t.Cleanup(s.Close)
	return &phone{base: s.URL, key: mine}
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
	if n, err := syncTo(dir, fakePhone(t, false), l, nil, func(progress) {}); err != nil || n != (tally{photos: 1}) {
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
	dir := t.TempDir()
	if _, err := syncTo(dir, fakePhone(t, true), []photo{{ID: "1", Name: "a.dng", Size: 10}}, nil, func(progress) {}); !errors.Is(err, errStopped) {
		t.Fatal(err)
	}
	if n := names(t, dir); len(n) != 0 {
		t.Fatal(n)
	}
}

// A photo that can't be copied doesn't hold up the others, and a wrong size in the list doesn't matter.
func TestOneBadPhoto(t *testing.T) {
	s := newPhone(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/raw/unreadable":
			http.Error(w, "Couldn't read it.", http.StatusInternalServerError)
		case "/raw/gone":
			http.NotFound(w, r)
		default:
			fmt.Fprint(w, "12345")
		}
	})
	defer s.Close()
	dir, no := t.TempDir(), false
	l := []photo{{ID: "unreadable", Name: "a.dng", Size: 5}, {ID: "gone", Name: "b.dng", Size: 5}, {ID: "1", Name: "smaller.dng", Size: 4},
		{ID: "2", Name: "larger.dng", Size: 6}, {ID: "3", Name: "same.dng", Size: 5, Copied: &no}, {ID: "4", Name: "SAME.dng", Size: 5, Copied: &no}, {ID: "5", Name: "last.dng", Size: 5}}
	n, err := syncTo(dir, &phone{base: s.URL, key: mine}, l, nil, func(progress) {})
	var out *leftOut
	if n.photos != 4 || !errors.As(err, &out) || out.n != 2 || stops(err) {
		t.Fatal(n, err)
	}
	if n := names(t, dir); fmt.Sprint(n) != "[larger.dng last.dng same.dng smaller.dng]" {
		t.Fatal(n)
	}
}

// Without its folder, a sync ends at once.
func TestFolderGone(t *testing.T) {
	asked := 0
	s := newPhone(func(w http.ResponseWriter, r *http.Request) { asked++ })
	defer s.Close()
	l := []photo{{ID: "1", Name: "a.dng", Size: 5}, {ID: "2", Name: "b.dng", Size: 5}}
	if n, err := syncTo(filepath.Join(t.TempDir(), "gone"), &phone{base: s.URL, key: mine}, l, nil, func(progress) {}); n != (tally{}) || !stops(err) || asked != 0 {
		t.Fatal(n, err, asked)
	}
}

func TestGoesOnWhereItStopped(t *testing.T) {
	for _, changed := range []bool{false, true} {
		dir := t.TempDir()
		content, tag, cut := "0123456789", `"1"`, true
		var asked []string
		s := newPhone(func(w http.ResponseWriter, r *http.Request) {
			asked = append(asked, r.Header.Get("Range"))
			w.Header().Set("ETag", tag)
			if cut {
				w.Header().Set("Content-Length", "10")
				io.WriteString(w, content[:4])
				return
			}
			http.ServeContent(w, r, "a.mov", time.Time{}, strings.NewReader(content))
		})
		p, l := &phone{base: s.URL, key: mine}, []photo{{ID: "1", Name: "a.mov", Size: 10}}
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
		if n, err := syncTo(dir, p, l, nil, func(progress) {}); n != (tally{videos: 1}) || err != nil {
			t.Fatal(n, err)
		}
		if b, _ := os.ReadFile(filepath.Join(dir, "a.mov")); string(b) != content || asked[1] != "bytes=4-" || len(unfinished) != 0 {
			t.Fatal(string(b), asked, unfinished)
		}
		s.Close()
	}
}

// The phone says what comes next, so photos that are only in iCloud don't hold up the others.
func TestPhonePicks(t *testing.T) {
	var got []string
	asked := 0
	s := newPhone(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/next" {
			got = append(got, strings.TrimPrefix(r.URL.Path, "/raw/"))
			fmt.Fprint(w, "12345")
			return
		}
		b, _ := io.ReadAll(r.Body)
		switch asked++; asked {
		case 1:
			if string(b) != "cloud\nhere\nlast" {
				t.Error(string(b))
			}
			fmt.Fprint(w, "here")
		case 2:
			w.WriteHeader(http.StatusNoContent)
		case 3:
			fmt.Fprint(w, "cloud")
		default:
			http.Error(w, "Couldn't.", http.StatusInternalServerError)
		}
	})
	defer s.Close()
	waits := 0
	l := []photo{{ID: "cloud", Name: "a.dng", Size: 5}, {ID: "here", Name: "b.dng", Size: 5}, {ID: "last", Name: "c.dng", Size: 5}}
	n, err := syncTo(t.TempDir(), &phone{base: s.URL, key: mine, picks: true}, l, nil, func(at progress) {
		if at.waiting {
			waits++
			if at.index != 2 || at.count != 3 || at.done != 5 {
				t.Error(at)
			}
		}
	})
	if n.photos != 3 || err != nil || fmt.Sprint(got) != "[here cloud last]" || waits != 1 {
		t.Fatal(n, err, got, waits)
	}
}

// When iCloud takes too long, the sync ends and can go on later.
func TestCloudTakesTooLong(t *testing.T) {
	defer func(d time.Duration) { cloudWait = d }(cloudWait)
	cloudWait = 50 * time.Millisecond
	s := newPhone(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(10 * time.Millisecond)
		w.WriteHeader(http.StatusNoContent)
	})
	defer s.Close()
	_, err := syncTo(t.TempDir(), &phone{base: s.URL, key: mine, picks: true}, []photo{{ID: "1", Name: "a.dng", Size: 5}}, nil, func(progress) {})
	if !errors.Is(err, errStopped) {
		t.Fatal(err)
	}
}

func TestDirectLink(t *testing.T) {
	content := strings.Repeat("0123456789", 6e6)
	broken := false
	serve := func(direct bool) (*httptest.Server, *int) {
		n := new(int)
		s := newPhone(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/api/hello" {
				fmt.Fprint(w, `{"direct":true}`)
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
		})
		t.Cleanup(s.Close)
		return s, n
	}
	wifi, onWifi := serve(false)
	link, onLink := serve(true)
	for _, broken = range []bool{false, true} {
		*onWifi, *onLink = 0, 0
		d := &directLinks{came: make(chan struct{}, 1)}
		p := &phone{base: wifi.URL, key: mine}
		time.AfterFunc(50*time.Millisecond, func() { d.add(strings.TrimPrefix(link.URL, "http://")) })
		dir, done := t.TempDir(), int64(0)
		n, err := syncTo(dir, p, []photo{{ID: "1", Name: "a.mov", Size: int64(len(content))}},
			func(w time.Duration) bool { return p.goDirect(d, w) }, func(at progress) { done = max(done, at.done) })
		if n != (tally{videos: 1}) || err != nil || done > int64(len(content)) {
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
	if p := (&phone{base: wifi.URL, key: theirs}); p.goDirect(d, 50*time.Millisecond) || p.base != wifi.URL {
		t.Fatal("went to a phone that isn't linked")
	}
}

func TestSilentPhone(t *testing.T) {
	defer func(d time.Duration) { stall = d }(stall)
	stall = 100 * time.Millisecond
	quit := make(chan bool)
	s := newPhone(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "10")
		fmt.Fprint(w, "123")
		w.(http.Flusher).Flush()
		<-quit
	})
	defer s.Close()
	defer close(quit)
	if _, err := syncTo(t.TempDir(), &phone{base: s.URL, key: mine}, []photo{{ID: "1", Name: "a.dng", Size: 10}}, nil, func(progress) {}); !errors.Is(err, errStopped) {
		t.Fatal(err)
	}
}

// helloPhone answers like a phone that is linked with this key.
func helloPhone(t *testing.T, address, key string) {
	l, err := net.Listen("tcp", address)
	if err != nil {
		t.Skip("this system has no ", address)
	}
	s := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, `{}`) })}
	go s.Serve(newDoor(l, key))
	t.Cleanup(func() { s.Close() })
}

func TestScanFindsThePairedPhone(t *testing.T) {
	_, port, _ := net.SplitHostPort(freeAddress(t))
	helloPhone(t, "127.0.0.21:"+port, theirs)
	helloPhone(t, "127.0.0.22:"+port, mine)
	hosts := []string{"127.0.0.20", "127.0.0.21", "127.0.0.22"}
	var known []string
	for _, p := range scan(hosts, port, []string{mine}, time.Second) {
		if p.known {
			known = append(known, p.base)
		}
	}
	if len(known) != 1 || known[0] != "http://127.0.0.22:"+port {
		t.Fatal(known)
	}
	for _, p := range scan(hosts, port, []string{""}, time.Second) {
		if p.known {
			t.Fatal("known without a key")
		}
	}
	if there, missing := lastKnown([]linked{{Address: "127.0.0.21:" + port, Key: mine}, {Address: "127.0.0.22:" + port, Key: mine}}, time.Second); len(there) != 1 || len(missing) != 1 {
		t.Fatal(there, missing)
	}
	both := 0
	for _, p := range scan(hosts, port, []string{mine, theirs}, time.Second) {
		if p.known {
			both++
		}
	}
	if both != 2 {
		t.Fatal("found", both, "of two linked phones")
	}
}

func TestScanOverIPv6(t *testing.T) {
	l, err := net.Listen("tcp", "[::1]:0")
	if err != nil {
		t.Skip("no IPv6 here")
	}
	address := l.Addr().String()
	l.Close()
	_, port, _ := net.SplitHostPort(address)
	helloPhone(t, address, mine)
	helloPhone(t, "127.0.0.1:"+port, mine)
	found := scan([]string{"::1"}, port, []string{mine}, time.Second)
	if len(found) != 1 || !found[0].known || found[0].base != "http://"+address {
		t.Fatal(found)
	}
	// at the address that is kept from then on, and once although it answers at two
	if there, _ := lastKnown([]linked{{Address: address, Key: mine}}, time.Second); len(there) != 1 {
		t.Fatal("not at its last address")
	}
	if found = scan([]string{"::1", "127.0.0.1"}, port, []string{mine, theirs}, time.Second); len(found) != 1 {
		t.Fatal("found the same phone", len(found), "times")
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

func TestClosingMidCopy(t *testing.T) {
	defer func() { closing, stopCopying = context.WithCancel(context.Background()) }()
	s := newPhone(func(w http.ResponseWriter, r *http.Request) {
		w.Write(make([]byte, 1000))
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	})
	defer s.Close()
	dir := t.TempDir()
	_, err := syncTo(dir, &phone{base: s.URL, key: mine}, []photo{{ID: "1", Name: "a.dng", Size: 2000}}, nil, func(progress) { stopCopying() })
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
	differs = map[string]bool{} // from an earlier run of this test
	sum := sha256.Sum256([]byte("12345"))
	var proven, wrong []string
	s := newPhone(func(w http.ResponseWriter, r *http.Request) {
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
	})
	defer s.Close()
	dir := t.TempDir()
	for name, text := range map[string]string{"same.dng": "12345", "edited.dng": "1234x", "longer.dng": "123456", "done.dng": "12345", "off.dng": "12345"} {
		os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644)
	}
	no, yes := false, true
	l := []photo{{ID: "same", Name: "same.dng", Size: 5, Copied: &no}, {ID: "edited", Name: "edited.dng", Size: 5, Copied: &no}, {ID: "longer", Name: "longer.dng", Size: 5, Copied: &no},
		{ID: "done", Name: "done.dng", Size: 5, Copied: &yes}, {ID: "off", Name: "off.dng", Size: 5}, {ID: "new", Name: "new.dng", Size: 5, Copied: &no}}
	for range 2 {
		if _, err := syncTo(dir, &phone{base: s.URL, key: mine}, l, nil, func(progress) {}); err != nil {
			t.Fatal(err)
		}
		l[0].Copied, l[5].Copied = &yes, &yes
	}
	if fmt.Sprint(proven, wrong) != "[new same] [edited]" {
		t.Fatal(proven, wrong)
	}
	if n, err := syncTo(dir, &phone{base: s.URL, key: mine}, []photo{{ID: "damaged", Name: "damaged.dng", Size: 5, Copied: &no}}, nil, func(progress) {}); n != (tally{}) || err == nil || stops(err) {
		t.Fatal(n, err)
	}
	if n := names(t, dir); len(n) != 6 {
		t.Fatal("kept a damaged copy or removed another file", n)
	}
}

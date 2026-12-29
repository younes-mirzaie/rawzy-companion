// This Source Code Form is subject to the terms of the Mozilla Public License, v. 2.0.
// If a copy of the MPL was not distributed with this file, You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
)

const defaultPort = "8096"

var (
	errPair        = errors.New("unlinked on the phone")
	errUnreachable = errors.New("can't reach the phone. Open Rawzy on the same Wi-Fi")
	errPausing     = errors.New("phone is busy")
	errDiffers     = errors.New("a copy didn't match the original")
	errStopped     = errors.New("copy interrupted. Keep Rawzy open on the phone")
	errGone        = errors.New("no longer on the phone")
)

// phoneLeft is whether err only means that the phone went away, not that something is wrong here.
func phoneLeft(err error) bool {
	return errors.Is(err, errUnreachable) || errors.Is(err, errStopped) || errors.Is(err, errPausing)
}

// how long the phone may go silent before a copy counts as stopped
var stall = 30 * time.Second

// how long the phone may take to get a photo from iCloud before the sync goes on another time
var cloudWait = 10 * time.Minute

type photo struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Size int64  `json:"size"`
	Date int64  `json:"date"` // milliseconds since 1970
	// whether the phone knows that a computer has an exact copy; nil when it doesn't want to know,
	// because it isn't set to clear copied photos
	Copied *bool `json:"copied"`
}

type phone struct {
	base   string
	id     string // its own number; newer iPhones say
	key    string // from the QR code, in hex; it encrypts everything
	name   string // what it calls itself, once known; newer phones say
	known  bool   // it knows the key, so this computer is linked to it
	direct bool   // it can be reached by a direct link too
	waits  bool   // it has a sync button that this side can wait for
	bell   bool   // Bluetooth can wake it
	wake   bool   // and the person wants that
	picks  bool   // it says which photo to copy next, and gets the others from iCloud meanwhile
	wifi   string // its base on Wi-Fi, while base is a direct link
}

// deviceName is what the phone calls this computer in its list of linked devices.
var deviceName = sync.OnceValue(func() string {
	if runtime.GOOS == "darwin" { // the host name there has no spaces or apostrophes
		b, err := exec.Command("/usr/sbin/scutil", "--get", "ComputerName").Output()
		if name := strings.TrimSpace(string(b)); err == nil && name != "" {
			return name
		}
	}
	name, err := os.Hostname()
	if err != nil {
		return "Computer"
	}
	return strings.TrimSuffix(name, ".local")
})

// platform tells the phone which symbol to show beside that name.
func platform() string {
	if runtime.GOOS == "darwin" {
		return "mac"
	}
	return runtime.GOOS
}

// do asks the phone; headers are names and values in turn.
func (p *phone) do(ctx context.Context, method, path, body string, headers ...string) (*http.Response, error) {
	r, err := http.NewRequestWithContext(ctx, method, p.base+path, strings.NewReader(body))
	if err != nil {
		return nil, err
	}
	r.Header.Set("X-Device", url.PathEscape(deviceName()))
	r.Header.Set("X-Platform", platform())
	for i := 0; i < len(headers); i += 2 {
		r.Header.Set(headers[i], headers[i+1])
	}
	a, err := clientFor(p.key).Do(r)
	if errors.Is(err, errPair) {
		return nil, errPair
	}
	if errors.Is(err, errOther) {
		return nil, errOther
	}
	if err != nil {
		return nil, errUnreachable
	}
	if a.StatusCode == http.StatusOK || a.StatusCode == http.StatusPartialContent || a.StatusCode == http.StatusNoContent {
		return a, nil
	}
	defer a.Body.Close()
	if a.StatusCode == http.StatusServiceUnavailable {
		return nil, errPausing
	}
	if a.StatusCode == http.StatusConflict {
		return nil, errDiffers
	}
	if a.StatusCode == http.StatusNotFound {
		return nil, errGone
	}
	b, _ := io.ReadAll(io.LimitReader(a.Body, 300))
	msg := strings.TrimRight(strings.TrimSpace(string(b)), ".")
	if msg == "" {
		msg = "the phone couldn't answer"
	}
	return nil, errors.New(msg)
}

// ready tells the phone that its bell is there now, so that it can ask the person to connect to it.
func (p *phone) ready() {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if a, err := p.do(ctx, "GET", "/api/bell", ""); err == nil {
		a.Body.Close()
	}
}

func (p *phone) list() ([]photo, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	a, err := p.do(ctx, "GET", "/api/list", "")
	if errors.Is(err, errGone) {
		return nil, errors.New("the phone couldn't answer")
	}
	if err != nil {
		return nil, err
	}
	defer a.Body.Close()
	var l []photo
	if json.NewDecoder(a.Body).Decode(&l) != nil {
		return nil, errors.New("the phone couldn't answer")
	}
	return l, nil
}

// maxPick is how many photos the phone is asked about at once: a request has room for some 700.
const maxPick = 500

// pick asks the phone which of the photos to copy next, as an index. A photo that is only in iCloud has
// to come to the phone first; the phone starts on the next few of those. It is -1 when none is there yet,
// which the phone takes 2 seconds to say.
func (p *phone) pick(photos []photo) (int, error) {
	if !p.picks {
		return 0, nil
	}
	photos = photos[:min(len(photos), maxPick)]
	ids := make([]string, len(photos))
	for i, ph := range photos {
		ids[i] = ph.ID
	}
	ctx, cancel := context.WithTimeout(closing, stall)
	defer cancel()
	a, err := p.do(ctx, "POST", "/api/next", strings.Join(ids, "\n"))
	if err != nil {
		if stops(err) {
			return 0, err
		}
		return 0, nil // in the order of the list, as with other phones
	}
	defer a.Body.Close()
	if a.StatusCode == http.StatusNoContent {
		return -1, nil
	}
	id, err := io.ReadAll(io.LimitReader(a.Body, 100))
	if err != nil {
		return 0, errStopped
	}
	return max(slices.Index(ids, string(id)), 0), nil
}

// prove tells the phone the SHA-256 of a copy, which the phone compares with its own photo.
func (p *phone) prove(ph photo, file string) error {
	f, err := os.Open(file)
	if err != nil {
		return err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(closing, 15*time.Minute) // the phone reads its own whole file, too
	defer cancel()
	a, err := p.do(ctx, "POST", "/api/copied/"+url.PathEscape(ph.ID), hex.EncodeToString(h.Sum(nil)))
	if err == nil {
		a.Body.Close()
	}
	return err
}

// copyTo writes one photo to f and reports each step's byte count. When f has the start of it from
// an earlier try, with this tag, it goes on from there. It returns the tag of what f has now.
func (p *phone) copyTo(f *os.File, ph photo, tag string, step func(int)) (string, error) {
	var got int64
	var headers []string
	if tag != "" {
		var err error
		if got, err = f.Seek(0, io.SeekEnd); err != nil {
			return "", err
		}
		headers = []string{"Range", fmt.Sprintf("bytes=%d-", got), "If-Range", tag}
	}
	ctx, cancel := context.WithCancel(closing)
	defer cancel()
	quiet := time.AfterFunc(time.Minute, cancel)
	defer quiet.Stop()
	a, err := p.do(ctx, "GET", "/raw/"+url.PathEscape(ph.ID), "", headers...)
	if err != nil {
		return tag, err
	}
	defer a.Body.Close()
	if a.StatusCode == http.StatusPartialContent {
		if !strings.HasPrefix(a.Header.Get("Content-Range"), fmt.Sprintf("bytes %d-", got)) {
			return "", errStopped
		}
		step(int(got))
	} else if got > 0 { // it changed on the phone: from the start
		got = 0
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			return "", err
		}
		if err := f.Truncate(0); err != nil {
			return "", err
		}
	}
	tag = a.Header.Get("ETag")
	// the phone may have been wrong about the size in its list; what it says now counts
	size := ph.Size
	if a.ContentLength >= 0 {
		size = got + a.ContentLength
	}
	quiet.Reset(stall)
	buf := make([]byte, 256<<10)
	for {
		n, err := a.Body.Read(buf)
		if n > 0 {
			quiet.Reset(stall)
			if _, e := f.Write(buf[:n]); e != nil {
				return "", e
			}
			got += int64(n)
			step(n)
		}
		if err != nil {
			break
		}
	}
	if got != size {
		return tag, errStopped
	}
	return tag, nil
}

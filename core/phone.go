// This Source Code Form is subject to the terms of the Mozilla Public License, v. 2.0.
// If a copy of the MPL was not distributed with this file, You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

const defaultPort = "8096"

var (
	errPair        = errors.New("the phone doesn't know this computer any more. Try again to pair with it")
	errUnreachable = errors.New("can't reach the phone. Check that Rawzy is open there with Web access on, and that both are on the same Wi-Fi")
	errPausing     = errors.New("the phone is pausing. Try again in a moment")
	errDiffers     = errors.New("a copy differs from the photo on the phone. Try again to copy it once more")
	errStopped     = errors.New("the copy stopped early. Keep Rawzy open on the phone, then try again")
)

// phoneLeft is whether err only means that the phone went away, not that something is wrong here.
func phoneLeft(err error) bool {
	return errors.Is(err, errUnreachable) || errors.Is(err, errStopped) || errors.Is(err, errPausing)
}

// how long the phone may go silent before a copy counts as stopped
var stall = 30 * time.Second

// no proxies: the phone is on the same network
var client = &http.Client{Transport: &http.Transport{
	DialContext:           (&net.Dialer{Timeout: 6 * time.Second}).DialContext,
	ResponseHeaderTimeout: time.Minute,
}}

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
	base, token string
	name        string // what it calls itself, once known; newer phones say
	known       bool   // it proved that this computer is paired with it
	noCode      bool   // it links by QR code only
}

// baseURL turns what someone typed (192.168.1.20, http://192.168.1.20:8096/) into http://host:port.
func baseURL(typed string) (string, error) {
	bad := errors.New("that doesn't look like an address. It looks like 192.168.1.20")
	s := strings.TrimSpace(typed)
	if !strings.Contains(s, "://") {
		s = "http://" + s
	}
	u, err := url.Parse(s)
	if err != nil || u.Hostname() == "" || strings.ContainsAny(u.Hostname(), " \t") {
		return "", bad
	}
	port := u.Port()
	if port == "" {
		port = defaultPort
	}
	return "http://" + net.JoinHostPort(u.Hostname(), port), nil
}

// deviceName is what the phone calls this computer in its list of linked devices.
func deviceName() string {
	name, err := os.Hostname()
	if err != nil {
		return "Computer"
	}
	return strings.TrimSuffix(name, ".local")
}

func (p *phone) do(ctx context.Context, method, path, body string) (*http.Response, error) {
	r, err := http.NewRequestWithContext(ctx, method, p.base+path, strings.NewReader(body))
	if err != nil {
		return nil, err
	}
	r.Header.Set("X-Device", url.PathEscape(deviceName()))
	if p.token != "" {
		r.AddCookie(&http.Cookie{Name: "raws", Value: p.token})
	}
	a, err := client.Do(r)
	if err != nil {
		return nil, errUnreachable
	}
	if a.StatusCode == http.StatusOK {
		return a, nil
	}
	defer a.Body.Close()
	if a.StatusCode == http.StatusUnauthorized {
		return nil, errPair
	}
	if a.StatusCode == http.StatusServiceUnavailable {
		return nil, errPausing
	}
	if a.StatusCode == http.StatusConflict {
		return nil, errDiffers
	}
	msg, _ := io.ReadAll(io.LimitReader(a.Body, 300))
	if len(msg) == 0 {
		return nil, errors.New("the phone couldn't answer. Try again")
	}
	return nil, errors.New(strings.TrimSuffix(string(msg), "."))
}

func (p *phone) list() ([]photo, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	a, err := p.do(ctx, "GET", "/api/list", "")
	if err != nil {
		return nil, err
	}
	defer a.Body.Close()
	var l []photo
	if json.NewDecoder(a.Body).Decode(&l) != nil {
		return nil, errors.New("the answer didn't come from Rawzy. Check the address")
	}
	return l, nil
}

func (p *phone) pair(code string) error {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	a, err := p.do(ctx, "POST", "/api/pair", code)
	if err != nil {
		return err
	}
	defer a.Body.Close()
	for _, c := range a.Cookies() {
		if c.Name == "raws" {
			p.token = c.Value
			return nil
		}
	}
	return errors.New("the answer didn't come from Rawzy. Check the address")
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
	ctx, cancel := context.WithTimeout(closing, time.Minute)
	defer cancel()
	a, err := p.do(ctx, "POST", "/api/copied/"+url.PathEscape(ph.ID), hex.EncodeToString(h.Sum(nil)))
	if err == nil {
		a.Body.Close()
	}
	return err
}

// copyTo writes one photo to w and reports each step's byte count.
func (p *phone) copyTo(w io.Writer, ph photo, step func(int)) error {
	ctx, cancel := context.WithCancel(closing)
	defer cancel()
	a, err := p.do(ctx, "GET", "/raw/"+url.PathEscape(ph.ID), "")
	if err != nil {
		return err
	}
	defer a.Body.Close()
	quiet := time.AfterFunc(stall, cancel)
	defer quiet.Stop()
	buf := make([]byte, 256<<10)
	var got int64
	for {
		n, err := a.Body.Read(buf)
		if n > 0 {
			quiet.Reset(stall)
			if _, e := w.Write(buf[:n]); e != nil {
				return e
			}
			got += int64(n)
			step(n)
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return errStopped
		}
	}
	if got != ph.Size {
		return errStopped
	}
	return nil
}

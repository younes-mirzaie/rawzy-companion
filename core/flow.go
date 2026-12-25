// This Source Code Form is subject to the terms of the Mozilla Public License, v. 2.0.
// If a copy of the MPL was not distributed with this file, You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"os"
	"runtime"
	"strings"
	"time"

	"rsc.io/qr"
)

// how long to wait in the background: for the phone to be there, after a sync, and when the phone
// ended the connection, which it does every half minute because Windows allows it no more
var lookAgain, syncAgain, goOn = 30 * time.Second, 5 * time.Minute, 5 * time.Second

// run syncs because the person asked, and shows what is wrong. It returns whether they ask again.
func (s *screen) run() (again bool) {
	if !s.folderThere() {
		_, again = s.wait(noFolder, lookAgain)
		return again
	}
	p := s.connect()
	if p == nil {
		return false
	}
	return s.sync(p)
}

// watch syncs if the phone happens to be there. It returns whether the person asked for a sync.
func (s *screen) watch() (asked bool) {
	if !s.folderThere() {
		_, asked = s.wait(noFolder, lookAgain)
		return asked
	}
	if p := s.nearby(); p != nil {
		return s.sync(p)
	}
	_, asked = s.wait(s.waiting(), lookAgain)
	return asked
}

func (s *screen) waiting() view {
	v := view{Title: "Waiting for the phone", Button: "Sync now",
		Detail: "New photos are copied when the phone is awake or charging on this Wi-Fi."}
	if !s.synced.IsZero() {
		v.Detail += " Last synced " + s.synced.Format("January 2 at 3:04 PM") + "."
	}
	return v
}

// nearby is the linked phone, if it answers. It looks through the whole network only when that is
// another one than before, and otherwise every half hour, in case the phone got a new address.
func (s *screen) nearby() *phone {
	if p := lastKnown(s.cfg, 10*time.Second); p != nil {
		return p
	}
	hosts := neighbors()
	network := strings.Join(hosts, " ")
	if network == s.scanned && time.Since(s.scannedAt) < 30*time.Minute {
		return nil
	}
	s.scanned, s.scannedAt = network, time.Now()
	for _, p := range scan(hosts, defaultPort, s.cfg.Token, 2*time.Second) {
		if p.known {
			s.keep(p)
			return p
		}
	}
	return nil
}

var noFolder = view{Title: "The photo folder isn't there", Detail: "Connect the drive it is on, or choose another folder.", Button: "Try again"}

// folderThere: a folder on a drive that isn't there must not be made anew somewhere else.
func (s *screen) folderThere() bool {
	i, err := os.Stat(s.folder)
	return err == nil && i.IsDir()
}

// sync copies what is new and waits. It returns whether the person asked for the next sync.
func (s *screen) sync(p *phone) (again bool) {
	s.put(view{Title: "Looking for new photos", Busy: true, Progress: -1})
	photos, err := p.list()
	var copied int
	if err == nil {
		copied, err = syncTo(s.folder, p, photos, func(at progress) {
			if at.checking {
				s.put(view{Title: fmt.Sprintf("Checking %d of %d", at.index, at.count), Detail: at.name,
					Progress: float64(at.index-1) / float64(at.count)})
				return
			}
			s.put(view{
				Title:    fmt.Sprintf("Copying %d of %d", at.index, at.count),
				Detail:   at.name + ", " + size(at.total-at.done) + " left",
				Progress: float64(at.done) / float64(max(at.total, 1)),
			})
		})
	}
	if phoneLeft(err) && s.cfg.watching() {
		_, again = s.wait(s.waiting(), goOn)
		return again
	}
	v := view{Button: "Sync again"}
	switch {
	case err != nil:
		v.Title, v.Detail, v.Button = "Sync stopped", sentence(err), "Try again"
		if copied > 0 {
			v.Detail = count(copied) + " copied. " + v.Detail
		}
	case len(photos) == 0:
		v.Title, v.Detail = "No raw photos yet", "New ones on the phone are copied the next time you sync."
	case copied == 0:
		v.Title, v.Detail = "Up to date", count(len(photos))+" from the phone."
	default:
		v.Title, v.Detail = "Up to date", count(copied)+" copied just now."
	}
	if err == nil {
		s.synced = time.Now()
	}
	if s.notice != "" {
		v.Detail += " " + s.notice
	}
	_, again = s.wait(v, syncAgain)
	return again
}

func sentence(err error) string {
	s := err.Error()
	return strings.ToUpper(s[:1]) + s[1:] + "."
}

const nowhere = "Open Rawzy on the phone and turn on Web access. The phone and this computer must be on the same Wi-Fi."

func localNetworkHint() string {
	if runtime.GOOS != "darwin" {
		return ""
	}
	return " Also check that Rawzy is allowed in System Settings, Privacy & Security, Local Network."
}

// connect finds the linked phone, or links one, and remembers it for next time. Nil when it gave up
// waiting, to sync in the background.
func (s *screen) connect() *phone {
	cfg := s.cfg
	for typed := ""; ; {
		var p *phone
		if cfg.Token != "" {
			s.put(view{Title: "Looking for the phone", Busy: true, Progress: -1})
			var err error
			p, err = find(typed, cfg)
			if p == nil && !errors.Is(err, errMany) {
				v := view{Title: "The phone wasn't found", Button: "Look again", Ask: "Phone address (optional)", Hint: "192.168.1.20",
					Detail: nowhere + localNetworkHint()}
				if err != nil && !errors.Is(err, errUnreachable) {
					v.Title, v.Detail = "Couldn't connect to the phone", sentence(err)
				}
				var pressed bool
				if typed, pressed = s.wait(v, lookAgain); !pressed {
					return nil
				}
				continue
			}
		}
		if p == nil || !p.known {
			p = s.link(p)
		}
		s.keep(p)
		return p
	}
}

// keep remembers the phone. When it can't, the phone has to be linked again next time.
func (s *screen) keep(p *phone) {
	s.cfg.change(func() { s.cfg.Address, s.cfg.Token = strings.TrimPrefix(p.base, "http://"), p.token })
}

// how often to look for the phone while the QR code shows
var lookEvery = 3 * time.Second

// link shows a QR code with a new key and waits until a phone knows that key, because it scanned the
// code, or until the phone's own code is typed here instead.
func (s *screen) link(near *phone) *phone {
	k := make([]byte, 24)
	rand.Read(k)
	key := hex.EncodeToString(k)
	v := view{Title: "Link your phone",
		Detail: "On the phone, open Rawzy, then Web access, and tap Scan QR code."}
	if c, err := qr.Encode("rawphotos:link?key="+key+"&name="+url.PathEscape(deviceName()), qr.M); err == nil {
		v.QR = c.PNG()
	}
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	seen := make(chan []*phone)
	go func() {
		for {
			l := scan(neighbors(), defaultPort, key, 2*time.Second)
			select {
			case seen <- l:
			case <-ctx.Done():
				return
			}
			select {
			case <-time.After(lookEvery):
			case <-ctx.Done():
				return
			}
		}
	}()
	// a phone that was near stays: it can miss a knock, and the typed address may be out of reach of scan
	show := func() {
		if near != nil && near.noCode {
			v.Ask, v.Hint, v.Digits, v.Button = "", "", false, ""
		} else if near != nil {
			v.Ask, v.Hint, v.Digits, v.Button = "Or type the phone's code", "", true, "Link"
		} else {
			v.Ask, v.Hint, v.Digits, v.Button = "Phone address (optional)", "192.168.1.20", false, "Connect"
		}
		s.put(v)
	}
	if near != nil {
		show()
	} else {
		s.put(v)
	}
	try := func(base string) *phone {
		c, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		p, err := hello(c, base, key)
		if err != nil {
			return nil
		}
		return p
	}
	again := time.NewTicker(lookEvery)
	defer again.Stop()
	for first := true; ; {
		select {
		case l := <-seen:
			for _, p := range l {
				if p.known {
					return p
				}
			}
			if near == nil && len(l) == 1 {
				near = l[0]
				show()
			} else if first && near == nil {
				show()
			}
			first = false
		case <-again.C:
			if near != nil {
				if p := try(near.base); p != nil && p.known {
					return p
				}
			}
		case text := <-s.answers:
			text = strings.TrimSpace(text)
			v.Error = ""
			if near != nil {
				err := near.pair(text)
				if err == nil {
					return near
				}
				v.Error = sentence(err)
				if errors.Is(err, errUnreachable) {
					near = nil
				}
			} else if base, err := baseURL(text); err != nil {
				v.Error = sentence(err)
			} else if near = try(base); near == nil {
				v.Error = "Rawzy didn't answer there. " + nowhere
			} else if near.known {
				return near
			}
			show()
		}
	}
}

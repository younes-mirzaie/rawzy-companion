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
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"rsc.io/qr"
)

// how long to wait in the background: for the phone to be there, after a sync, and when the phone
// ended the connection, which it does every half minute because Windows allows it no more
var lookAgain, syncAgain, goOn = 30 * time.Second, 5 * time.Minute, 5 * time.Second

// run syncs because the person asked, and shows what is wrong. It returns whether they ask again.
func (s *screen) run() (again bool) {
	if p := s.caller; p != nil {
		s.caller = nil
		return s.sync([]*phone{p}, false)
	}
	there := s.connect()
	if len(there) == 0 {
		return false
	}
	return s.sync(there, true)
}

// watch syncs the phones that happen to be there, each in its own time, so that one that is away
// doesn't hold up another. It returns whether the person asked for a sync.
func (s *screen) watch() (asked bool) {
	var now []linked
	for _, l := range s.cfg.phones() {
		if !time.Now().Before(s.due[l.Token]) {
			now = append(now, l)
			s.due[l.Token] = time.Now().Add(lookAgain)
		}
	}
	if there := s.nearby(now); len(there) > 0 {
		return s.sync(there, false)
	}
	return s.rest()
}

// rest shows how things are until the next phone is due.
func (s *screen) rest() (asked bool) {
	v := s.result
	if v.Title == "" || time.Since(s.resultAt) > syncAgain {
		v = s.waiting()
	}
	next := time.Now().Add(syncAgain)
	for _, l := range s.cfg.phones() {
		if d := s.due[l.Token]; d.Before(next) {
			next = d
		}
	}
	_, asked = s.wait(v, time.Until(next))
	return asked
}

func (s *screen) waiting() view {
	v := view{Title: "Waiting for the phone", Button: "Sync now",
		Detail: "New photos are copied when the phone is awake or charging on this Wi-Fi."}
	if len(s.cfg.phones()) > 1 {
		v.Title, v.Detail = "Waiting for your phones", "New photos are copied when a phone is awake or charging on this Wi-Fi."
	}
	if !s.synced.IsZero() {
		v.Detail += " Last synced " + s.synced.Format("January 2 at 3:04 PM") + "."
	}
	return v
}

// nearby gives those of the phones that answer. It looks through the whole network only when that is
// another one than before, and otherwise every half hour, in case a phone got a new address.
func (s *screen) nearby(phones []linked) []*phone {
	there, missing := lastKnown(phones, 10*time.Second)
	if len(missing) == 0 {
		return there
	}
	hosts := neighbors()
	network := strings.Join(hosts, " ")
	if network == s.scanned && time.Since(s.scannedAt) < 30*time.Minute {
		return there
	}
	s.scanned, s.scannedAt = network, time.Now()
	for _, p := range scan(hosts, defaultPort, tokens(missing), 2*time.Second) {
		if p.known {
			there = append(there, p)
		}
	}
	return there
}

// sync copies what is new on these phones and waits. When the person asked for it, it also says
// which phones weren't there. It returns whether the person asks for the next sync.
func (s *screen) sync(there []*phone, asked bool) (again bool) {
	phones := s.cfg.phones()
	several := len(phones) > 1
	var problems []string
	var total, copied int
	videos := false
	synced := map[string]bool{}
	for _, p := range there {
		s.cfg.remember(p) // it may have a new address
		i := slices.IndexFunc(phones, func(l linked) bool { return l.Token == p.token })
		if i < 0 {
			continue
		}
		l := phones[i]
		synced[l.Token] = true
		t, c, v, err := s.copyFrom(p, l, several)
		total, copied, videos = total+t, copied+c, videos || v
		s.due[l.Token] = time.Now().Add(syncAgain)
		switch {
		case err == nil:
			s.synced = time.Now()
		case phoneLeft(err) && s.cfg.watching():
			s.due[l.Token] = time.Now().Add(goOn)
			delete(synced, l.Token)
			s.result = view{}
		case several:
			problems = append(problems, l.name()+": "+sentence(err))
		default:
			problems = append(problems, sentence(err))
		}
	}
	if len(synced) == 0 {
		return s.rest()
	}
	v := view{Title: "Up to date", Button: "Sync again"}
	switch {
	case len(problems) > 0:
		v.Title, v.Button = "Sync stopped", "Try again"
		if copied > 0 {
			v.Detail = count(copied, videos) + " copied. "
		}
		v.Detail += strings.Join(problems, " ")
	case total == 0:
		v.Title, v.Detail = "Nothing to copy yet", "What is new on the phone is copied the next time you sync."
	case copied == 0:
		v.Detail = count(total, videos) + " from the phone."
	default:
		v.Detail = count(copied, videos) + " copied just now."
	}
	if asked {
		for _, l := range phones {
			if !slices.ContainsFunc(there, func(p *phone) bool { return p.token == l.Token }) {
				v.Detail += " " + l.name() + " wasn't found."
			}
		}
	}
	if s.notice != "" {
		v.Detail += " " + s.notice
	}
	s.result, s.resultAt = v, time.Now()
	if s.cfg.watching() {
		return s.rest()
	}
	_, again = s.wait(v, syncAgain)
	return again
}

// copyFrom copies what is new on one phone. It returns how many photos the phone has, how many
// were copied, and whether there are videos among them.
func (s *screen) copyFrom(p *phone, l linked, several bool) (total, copied int, videos bool, err error) {
	from := ""
	if several {
		from = " from " + l.name()
	}
	s.put(view{Title: "Looking for new photos" + from, Busy: true, Progress: -1})
	photos, err := p.list()
	if err != nil {
		return 0, 0, false, err
	}
	folder := s.cfg.folder(l)
	if !filepath.IsAbs(l.Folder) && l.Folder != "" {
		os.Mkdir(folder, 0o755) // the app's own idea, so it makes it
	}
	// a folder on a drive that isn't there must not be made anew somewhere else
	if i, err := os.Stat(folder); err != nil || !i.IsDir() {
		return 0, 0, false, errors.New("the photo folder isn't there. Connect the drive it is on, or choose another folder in Settings")
	}
	var faster func(time.Duration) bool
	if p.direct && runtime.GOOS == "darwin" { // only the Mac app makes direct links
		defer s.stopDirect()
		faster = func(wait time.Duration) bool {
			if !s.direct {
				s.direct = true
				s.put(s.last)
			}
			return p.goDirect(&s.links, wait)
		}
	}
	copied, err = syncTo(folder, p, photos, faster, func(at progress) {
		if at.checking {
			s.put(view{Title: fmt.Sprintf("Checking %d of %d", at.index, at.count) + from, Detail: at.name,
				Progress: float64(at.index-1) / float64(at.count)})
			return
		}
		s.put(view{
			Title:    fmt.Sprintf("Copying %d of %d", at.index, at.count) + from,
			Detail:   at.name + ", " + size(at.total-at.done) + " left",
			Progress: float64(at.done) / float64(max(at.total, 1)),
		})
	})
	videos = slices.ContainsFunc(photos, func(ph photo) bool { return strings.EqualFold(filepath.Ext(ph.Name), ".mov") })
	return len(photos), copied, videos, err
}

// stopDirect has the window end its direct links and stop looking, which takes battery.
func (s *screen) stopDirect() {
	if s.direct {
		s.direct = false
		s.links.forget()
		s.put(s.last)
	}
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
	return " Also check that Rawzy Companion is allowed in System Settings, Privacy & Security, Local Network."
}

// connect finds the linked phones, or links the first one. None when it gave up waiting, to sync in
// the background.
func (s *screen) connect() []*phone {
	phones := s.cfg.phones()
	if len(phones) == 0 {
		return []*phone{s.keep(s.link(nil, false))}
	}
	for typed := ""; ; {
		s.put(view{Title: "Looking for the phone", Busy: true, Progress: -1})
		there, stranger, err := find(typed, phones)
		if len(there) > 0 {
			return there
		}
		// the only phone doesn't know this computer any more: link it again
		if len(phones) == 1 && (stranger != nil || errors.Is(err, errMany)) {
			p := s.link(stranger, false)
			s.cfg.change(func() { s.cfg.Phones[0].Token = p.token })
			return []*phone{s.keep(p)}
		}
		v := view{Title: "The phone wasn't found", Button: "Look again", Ask: "Phone address (optional)", Hint: "192.168.1.20",
			Detail: nowhere + localNetworkHint()}
		if len(phones) > 1 {
			v.Title = "None of your phones was found"
		}
		if err != nil && !errors.Is(err, errUnreachable) && !errors.Is(err, errMany) {
			v.Title, v.Detail = "Couldn't connect to the phone", sentence(err)
		}
		var pressed bool
		if typed, pressed = s.wait(v, lookAgain); !pressed {
			return nil
		}
		if p := s.caller; p != nil {
			s.caller = nil
			return []*phone{p}
		}
	}
}

// keep remembers the phone and, when it is new, asks for its name and folder. When it can't be
// kept, the phone has to be linked again next time.
func (s *screen) keep(p *phone) *phone {
	if p.name == "" { // after typing its code, it hasn't said yet
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		if known, err := hello(ctx, p.base, p.token); err == nil && known.known {
			p = known
		}
		cancel()
	}
	s.cfg.remember(p)
	for _, l := range s.cfg.phones() {
		if l.Token == p.token && l.New {
			s.confirm(l.mark())
		}
	}
	return p
}

// confirm lets the person name a new phone and see or change where its photos go, before any is
// copied there.
func (s *screen) confirm(mark string) {
	v := view{Title: "Your phone is linked", Detail: "Name it and check where its photos go.",
		Ask: "Name", Hint: "Phone", Button: "Start syncing"}
	for {
		phones := s.cfg.phones()
		i := slices.IndexFunc(phones, func(l linked) bool { return l.mark() == mark })
		if i < 0 {
			return
		}
		v.Answer, v.Place = phones[i].Name, s.cfg.folder(phones[i])
		s.put(v)
		select {
		case folder := <-s.places:
			v.Error = ""
			if user := s.cfg.setFolder(mark, folder); user != "" {
				v.Error = user + " already uses that folder. Choose another."
			}
		case name := <-s.answers:
			s.cfg.confirm(mark, strings.TrimSpace(name))
			return
		}
	}
}

// linkAnother links one more phone, unless the person cancels. It returns true, to sync now.
func (s *screen) linkAnother() bool {
	if p := s.link(nil, len(s.cfg.phones()) > 0); p != nil {
		s.keep(p)
	}
	return true
}

// how often to look for the phone while the QR code shows
var lookEvery = 3 * time.Second

// link shows a QR code with a new key and waits until a phone knows that key, because it scanned the
// code, or until the phone's own code is typed here instead. Another phone, after the first, links by
// QR code only; the button then cancels, and it returns nil.
func (s *screen) link(near *phone, another bool) *phone {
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
			l := scan(neighbors(), defaultPort, []string{key}, 2*time.Second)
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
		if another {
			v.Button = "Cancel"
		} else if near != nil && near.noCode {
			v.Ask, v.Hint, v.Digits, v.Button = "", "", false, ""
		} else if near != nil {
			v.Ask, v.Hint, v.Digits, v.Button = "Or type the phone's code", "", true, "Link"
		} else {
			v.Ask, v.Hint, v.Digits, v.Button = "Phone address (optional)", "192.168.1.20", false, "Connect"
		}
		s.put(v)
	}
	if near != nil || another {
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
			if another {
				return nil
			}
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

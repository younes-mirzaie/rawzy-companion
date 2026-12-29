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

// onTheWall is now by the clock on the wall. The other clock, which Go compares times by when it can,
// stands still while a Mac sleeps.
func onTheWall() time.Time { return time.Now().Round(0) }

// run syncs because the person asked, and shows what is wrong. It returns whether they ask again.
func (s *screen) run() (again bool) {
	if p := s.caller; p != nil {
		s.caller = nil
		return s.sync([]*phone{p}, false)
	}
	there := s.connect()
	if len(there) == 0 {
		s.ring(nil)
		return false
	}
	return s.sync(there, true)
}

// watch syncs the phones that happen to be there, each in its own time, so that one that is away
// doesn't hold up another. It returns whether the person asked for a sync.
func (s *screen) watch() (asked bool) {
	if there := s.there; len(there) > 0 {
		s.there = nil
		return s.sync(there, false)
	}
	if s.looking == nil {
		var now, asleep []linked
		for _, l := range s.cfg.phones() {
			if !time.Now().Before(s.due[l.Key]) {
				now = append(now, l)
				s.due[l.Key] = onTheWall().Add(lookAgain)
				if last, ok := s.rung[l.Key]; !ok || time.Since(last) > ringEvery {
					asleep = append(asleep, l)
				}
			}
		}
		waking := s.ring(asleep)
		if len(now) > 0 {
			// meanwhile the buttons here and on the phones work
			found := make(chan []*phone, 1)
			s.looking = found
			go func() {
				if len(waking) > 0 {
					found <- s.reach(now, waking)
				} else {
					found <- s.nearby(now)
				}
			}()
		}
	}
	return s.rest()
}

// rest shows how things are until the next phone is due.
func (s *screen) rest() (asked bool) {
	v := s.result
	if v.Title == "" || time.Since(s.resultAt) > syncAgain {
		v = s.waiting()
	}
	next := time.Now().Add(min(syncAgain, time.Minute)) // soon after this computer slept, too
	for _, l := range s.cfg.phones() {
		// while it still looks for phones, that ends the wait
		if d := s.due[l.Key]; s.looking == nil && d.Before(next) {
			next = d
		}
	}
	return s.wait(v, time.Until(next))
}

func (s *screen) waiting() view {
	v := view{Title: "Waiting for your phone", State: "phone", Button: "Sync now"}
	if len(s.cfg.phones()) > 1 {
		v.Title = "Waiting for your phones"
	}
	if !s.synced.IsZero() {
		v.Detail = "Last sync: " + ago(s.synced, time.Now())
	}
	if offline() {
		v.Title, v.State, v.Detail = "No network", "problem", noNetwork
	}
	return v
}

// ago says when something was, in the words that the iPhone app uses.
func ago(then, now time.Time) string {
	age := now.Round(0).Sub(then.Round(0)) // by the clock on the wall, so that sleep counts
	some := func(n time.Duration, unit string) string {
		if n == 1 {
			return "1 " + unit + " ago"
		}
		return fmt.Sprintf("%d %ss ago", n, unit)
	}
	const day = 24 * time.Hour
	switch {
	case age < time.Minute:
		return "just now"
	case age < time.Hour:
		return some(age/time.Minute, "minute")
	case age < day:
		return some(age/time.Hour, "hour")
	case age < 2*day:
		return "yesterday"
	case age < 7*day:
		return some(age/day, "day")
	}
	return then.Format("Jan 2, 2006")
}

// nearby gives those of the phones that answer, also at a new address. The 950 doesn't say where it is,
// so this looks through the whole network when that is another one than before, and every ten minutes.
func (s *screen) nearby(phones []linked) []*phone {
	there, missing := lastKnown(phones, 10*time.Second)
	if len(missing) == 0 {
		return there
	}
	s.scanning.Lock()
	defer s.scanning.Unlock()
	hosts, network := announced(), strings.Join(neighbors(), " ")
	if network != s.scanned || time.Since(s.scannedAt) >= 10*time.Minute {
		s.scanned, s.scannedAt = network, time.Now()
		hosts = append(hosts, neighborsOf(missing)...)
	}
	for _, p := range scan(hosts, defaultPort, keys(missing), 2*time.Second) {
		if p.known {
			there = append(there, p)
		}
	}
	return there
}

// sync copies what is new on these phones and waits. When the person asked for it, it also says
// which phones weren't there. It returns whether the person asks for the next sync.
func (s *screen) sync(there []*phone, asked bool) (again bool) {
	s.looking, s.there = nil, nil // what that finds is out of date after this
	phones := s.cfg.phones()
	s.keepAwake(there)
	several := len(phones) > 1
	var problems []string
	partly := true // whatever went wrong was only about some of the photos
	var total int
	var copied tally
	synced := map[string]bool{}
	for _, p := range there {
		s.cfg.remember(p) // it may have a new address
		s.offer(p)
		i := slices.IndexFunc(phones, func(l linked) bool { return l.Key == p.key })
		if i < 0 {
			continue
		}
		l := phones[i]
		synced[l.Key] = true
		t, c, err := s.copyFrom(p, l, several)
		// one that still hears its bell is awake, or soon is, so this goes on where it stopped
		for tries := 0; tries < 3 && phoneLeft(err) && closing.Err() == nil && s.bells.hears(l.Key); tries++ {
			back := s.reach([]linked{l}, []string{l.Key})
			if len(back) == 0 {
				break
			}
			var more tally
			if t, more, err = s.copyFrom(back[0], l, several); more != (tally{}) {
				c.join(more)
				tries = -1
			}
		}
		total += t
		copied.join(c)
		if c != (tally{}) || err == nil && l.Copied.IsZero() {
			s.cfg.copiedFrom(l.Key)
		}
		s.due[l.Key] = onTheWall().Add(syncAgain)
		var out *leftOut
		if errors.As(err, &out) {
			s.synced = time.Now()
		} else if err != nil {
			partly = false
		}
		switch {
		case err == nil:
			s.synced = time.Now()
		case phoneLeft(err) && s.cfg.watching():
			s.due[l.Key] = onTheWall().Add(goOn)
			s.rung[l.Key] = onTheWall().Add(ringAgain - ringEvery)
			delete(synced, l.Key)
			s.result = view{}
		case several:
			problems = append(problems, l.name()+": "+sentence(err))
		default:
			problems = append(problems, sentence(err))
		}
	}
	s.ring(nil)
	if asked {
		s.unsaid = tally{} // it is on the screen
	} else if s.unsaid.join(copied); s.unsaid != (tally{}) && len(synced) > 0 {
		s.note, s.unsaid = s.unsaid.String()+" synced", tally{}
	}
	if len(synced) == 0 {
		return s.rest()
	}
	v := view{Title: "Up to date", State: "done", Button: "Sync again"}
	switch {
	case len(problems) > 0:
		v.Title, v.State, v.Button = "Sync stopped", "problem", "Try again"
		if partly {
			v.Title = "Not everything was copied"
		}
		if copied != (tally{}) {
			v.Detail = copied.String() + " copied. "
		}
		v.Detail += strings.Join(problems, " ")
	case total == 0:
		v.Title = "Nothing to copy yet"
	case copied != (tally{}):
		v.Detail = copied.String() + " copied."
	}
	if asked {
		for _, l := range phones {
			if !slices.ContainsFunc(there, func(p *phone) bool { return p.key == l.Key }) {
				v.Detail += " " + l.name() + " not found."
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
	return s.wait(v, syncAgain)
}

// copyFrom copies what is new on one phone. It returns how many photos the phone has, how many
// were copied.
func (s *screen) copyFrom(p *phone, l linked, several bool) (total int, copied tally, err error) {
	title, from := "Checking for new items", ""
	if several {
		title, from = "Checking "+l.name(), " from "+l.name()
	}
	s.put(view{Title: title, Busy: true, Progress: -1})
	photos, err := p.list()
	if err != nil {
		return 0, copied, err
	}
	folder := s.cfg.folder(l)
	if !filepath.IsAbs(l.Folder) && l.Folder != "" {
		os.Mkdir(folder, 0o755) // the app's own idea, so it makes it
	}
	// a folder on a drive that isn't there must not be made anew somewhere else
	if i, err := os.Stat(folder); err != nil || !i.IsDir() {
		return 0, copied, errors.New("photo folder not found. Connect its drive or choose another in Settings")
	}
	var faster func(time.Duration) bool
	if p.direct && runtime.GOOS == "darwin" { // only the Mac app makes direct links
		defer s.stopDirect()
		faster = func(wait time.Duration) bool {
			if !s.direct {
				s.direct = true
				s.again()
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
		detail := at.name
		if at.waiting {
			detail = "Waiting for iCloud"
		}
		s.put(view{
			Title:    fmt.Sprintf("Copying %d of %d", at.index, at.count) + from,
			Detail:   detail + ", " + size(max(at.total-at.done, 0)) + " left",
			Progress: float64(at.done) / float64(max(at.total, 1)),
		})
	})
	return len(photos), copied, err
}

// stopDirect has the window end its direct links and stop looking, which takes battery.
func (s *screen) stopDirect() {
	if s.direct {
		s.direct = false
		s.links.forget()
		s.again()
	}
}

func sentence(err error) string {
	s := err.Error()
	if s == "" {
		return ""
	}
	return strings.ToUpper(s[:1]) + s[1:] + "."
}

const nowhere = "Open Rawzy on your phone, on the same Wi-Fi."

const noNetwork = "Connect this computer to the same Wi-Fi as your phone."

func localNetworkHint() string {
	if runtime.GOOS != "darwin" {
		return ""
	}
	return " Also check System Settings, Privacy & Security, Local Network."
}

// connect finds the linked phones, or links the first one. None when it gave up waiting, to sync in
// the background.
func (s *screen) connect() []*phone {
	phones := s.cfg.phones()
	if len(phones) == 0 {
		return []*phone{s.keep(s.link(false))}
	}
	for {
		phones = s.cfg.now(phones)
		s.put(view{Title: "Finding your phone", Busy: true, Progress: -1})
		if waking := s.ring(phones); len(waking) > 0 {
			if there := s.reach(phones, waking); len(there) > 0 {
				return there
			}
		}
		there, stranger := find(phones)
		if len(there) > 0 {
			return there
		}
		v := unfound(phones, stranger)
		s.missed = true
		again := s.wait(v, lookAgain)
		s.missed = false
		if !again {
			return nil
		}
		if p := s.caller; p != nil {
			s.caller = nil
			return []*phone{p}
		}
	}
}

// unfound says why the linked phones can't be reached, as far as this computer can tell. It doesn't
// show the QR code: the phone may only be away, and what is there can be someone else's.
func unfound(phones []linked, stranger bool) view {
	v := view{Title: "Phone not found", State: "phone", Button: "Look again",
		Detail: nowhere + localNetworkHint()}
	if len(phones) > 1 {
		v.Title = "No phones found"
	}
	switch {
	case stranger:
		v.State, v.Detail = "problem", "Rawzy is on a phone here that isn't linked to this computer. If it's yours, unlink it in Settings and link it again."
	case offline():
		v.Title, v.State, v.Detail = "No network", "problem", noNetwork
	}
	return v
}

// keep remembers the phone and, when it is new, asks for its name and folder. When it can't be
// kept, the phone has to be linked again next time.
func (s *screen) keep(p *phone) *phone {
	s.cfg.remember(p)
	for _, l := range s.cfg.phones() {
		if l.Key == p.key && l.New {
			s.confirm(l.mark())
		}
	}
	for _, l := range s.cfg.phones() {
		if l.Key == p.key {
			p.wake = l.Wake // it can have been turned on meanwhile
		}
	}
	return p
}

// confirm lets the person name a new phone and see or change where its photos go, before any is
// copied there.
func (s *screen) confirm(mark string) {
	v := view{Title: "Phone linked", State: "done", Ask: "Name", Hint: "Phone", Button: "Start syncing"}
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	called, turned := s.calls(ctx, slices.DeleteFunc(s.cfg.phones(), func(l linked) bool { return l.mark() != mark }))
	for show := true; ; {
		phones := s.cfg.phones()
		i := slices.IndexFunc(phones, func(l linked) bool { return l.mark() == mark })
		if i < 0 {
			return
		}
		v.Answer, v.Place = phones[i].Name, s.cfg.folder(phones[i])
		if phones[i].Called != "" {
			v.Answer = phones[i].Called
		}
		if show {
			s.put(v)
		}
		show = false
		select {
		case <-called: // it syncs once this is answered
		case p := <-turned:
			s.cfg.remember(p)
			s.again()
			s.offer(p)
		case folder := <-s.places:
			v.Error, show = "", true
			if user := s.cfg.setFolder(mark, folder); user != "" {
				v.Error = user + " already uses that folder."
			}
		case name := <-s.answers:
			s.cfg.confirm(mark, strings.TrimSpace(name))
			return
		}
	}
}

// linkAnother links one more phone, unless the person cancels. It returns true, to sync now.
func (s *screen) linkAnother() bool {
	if p := s.link(len(s.cfg.phones()) > 0); p != nil {
		s.keep(p)
	}
	return true
}

// how often to look for the phone while the QR code shows
var lookEvery = 3 * time.Second

// link shows a QR code with a new key and waits until a phone knows that key, because it scanned the
// code. Without a network no phone could, so it says that instead for as long. When the person can cancel, which is not for the very first phone, it returns nil then.
func (s *screen) link(cancel bool) *phone {
	k := make([]byte, keySize)
	rand.Read(k)
	key := hex.EncodeToString(k)
	v := view{Title: "Scan with Rawzy on your phone"}
	none := view{Title: "No network", State: "problem", Detail: noNetwork}
	if cancel {
		v.Button, none.Button = "Cancel", "Cancel"
	}
	if c, err := qr.Encode("rawzy:link?key="+key+"&name="+url.PathEscape(deviceName()), qr.M); err == nil {
		v.QR = c.PNG()
	}
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	seen, pause := make(chan []*phone), lookEvery
	go func() {
		for {
			l := scan(places(nil), defaultPort, []string{key}, 2*time.Second)
			select {
			case seen <- l:
			case <-ctx.Done():
				return
			}
			select {
			case <-time.After(pause):
			case <-ctx.Done():
				return
			}
		}
	}()
	off := offline()
	if off {
		s.put(none)
	} else {
		s.put(v)
	}
	var near *phone
	again := time.NewTicker(pause)
	defer again.Stop()
	for {
		select {
		case l := <-seen:
			for _, p := range l {
				if p.known {
					return p
				}
			}
			// a phone that was near stays, because it can miss a knock
			if near == nil && len(l) == 1 {
				near = l[0]
			}
		case <-again.C:
			if now := offline(); now != off {
				off = now
				if s.last = v; off {
					s.last = none
				}
				s.again() // a Cancel that was just pressed still counts
			}
			if near == nil {
				continue
			}
			c, done := context.WithTimeout(ctx, 5*time.Second)
			p, err := hello(c, near.base, key)
			done()
			if err == nil && p.known {
				return p
			}
		case <-s.answers:
			if cancel {
				return nil
			}
		}
	}
}

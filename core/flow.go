// This Source Code Form is subject to the terms of the Mozilla Public License, v. 2.0.
// If a copy of the MPL was not distributed with this file, You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"errors"
	"fmt"
	"runtime"
	"strings"
)

// run syncs once and waits for the person to ask for the next time.
func (s *screen) run() {
	cfg := loadConfig()
	p := s.connect(cfg)
	s.put(view{Title: "Looking for new photos", Busy: true, Progress: -1})
	photos, err := p.list()
	var copied int
	if err == nil {
		copied, err = syncTo(s.folder, p, photos, func(at progress) {
			s.put(view{
				Title:    fmt.Sprintf("Copying %d of %d", at.index, at.count),
				Detail:   at.name + ", " + size(at.total-at.done) + " left",
				Progress: float64(at.done) / float64(max(at.total, 1)),
			})
		})
	}
	v := view{Button: "Sync again"}
	switch {
	case err != nil:
		v.Title, v.Detail, v.Problem, v.Button = "Sync stopped", sentence(err), true, "Try again"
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
	s.ask(v)
}

func sentence(err error) string {
	s := err.Error()
	return strings.ToUpper(s[:1]) + s[1:] + "."
}

// connect finds the paired phone, or pairs with one, and remembers it for next time.
func (s *screen) connect(cfg *config) *phone {
	for typed := ""; ; {
		s.put(view{Title: "Looking for the phone", Busy: true, Progress: -1})
		p, err := find(typed, cfg)
		if err == nil && p != nil {
			if !p.known {
				err = s.pairWith(p)
			}
			if err == nil {
				cfg.Address, cfg.Token = strings.TrimPrefix(p.base, "http://"), p.token
				cfg.save() // when it can't, the phone asks for the code again next time
				return p
			}
		}
		v := view{Title: "The phone wasn't found", Button: "Look again", Ask: "Phone address, if looking doesn't help", Problem: true,
			Detail: "Open Raw Photos on the phone and turn on Web access. The phone and this computer must be on the same Wi-Fi."}
		if runtime.GOOS == "darwin" {
			v.Detail += " Also check that Raw Photos Sync is allowed in System Settings, Privacy & Security, Local Network."
		}
		if err != nil && !errors.Is(err, errUnreachable) {
			v.Title, v.Detail = "Couldn't connect to the phone", sentence(err)
		}
		typed = s.ask(v)
	}
}

func (s *screen) pairWith(p *phone) error {
	v := view{Title: "Connect to your phone", Ask: "Code", Digits: true, Button: "Connect",
		Detail: "Type the code from Raw Photos on the phone, under Web access. The phone is at " + strings.TrimPrefix(p.base, "http://") + "."}
	for {
		code := s.ask(v)
		err := p.pair(code)
		if err == nil || errors.Is(err, errUnreachable) {
			return err
		}
		v.Problem, v.Detail = true, sentence(err)
	}
}

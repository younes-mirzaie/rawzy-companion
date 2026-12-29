// This Source Code Form is subject to the terms of the Mozilla Public License, v. 2.0.
// If a copy of the MPL was not distributed with this file, You can obtain one at https://mozilla.org/MPL/2.0/.

// The part of Rawzy that Windows and Mac share: finding the phone, linking, copying and
// updating. The window of each system (../windows, ../mac) starts it and talks to it in lines of
// JSON: a view to show on standard output, what the person did on standard input. It ends when the
// window closes its input.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"os"
	"sync"
	"time"
)

// version is set by the build from ../VERSION.
var version = "0.0.0"

// view is everything a window shows.
type view struct {
	Title      string     `json:"title"`
	Detail     string     `json:"detail"`
	State      string     `json:"state"`      // the picture: "done", "problem", "phone" or empty
	Busy       bool       `json:"busy"`       // working, with no known end
	Progress   float64    `json:"progress"`   // 0 to 1 while copying, otherwise -1
	Ask        string     `json:"ask"`        // label of a text box to show, or empty
	Hint       string     `json:"hint"`       // example of what to type
	Answer     string     `json:"answer"`     // what the text box has at first
	Error      string     `json:"error"`      // what was wrong with the last answer
	QR         []byte     `json:"qr"`         // PNG of a QR code to show
	Button     string     `json:"button"`     // or empty
	Pick       bool       `json:"pick"`       // the button lets the person choose the folder
	Place      string     `json:"place"`      // a new phone's folder, to confirm or change
	Restart    bool       `json:"restart"`    // updated: start the program again and close this one
	Folder     string     `json:"folder"`     // of the phone that photos last came from; empty when there are several and none did
	Phones     []phoneRow `json:"phones"`     // the linked ones
	Updates    bool       `json:"updates"`    // it updates itself
	Background bool       `json:"background"` // it keeps running and syncs by itself
	Startup    bool       `json:"startup"`    // the window has the system open it at login
	Notify     bool       `json:"notify"`     // it says what was copied in the background
	Note       string     `json:"note"`       // a notification to show, once
	Direct     bool       `json:"direct"`     // the window should look for direct links to phones
	Bells      []string   `json:"bells"`      // Bluetooth services to offer (bell.go)
	Ring       []string   `json:"ring"`       // those of them to ring now
	Version    string     `json:"version"`
}

// screen shows views and waits for the button.
type screen struct {
	cfg              *config
	refused, refusal string // the phone whose folder could not be changed, and why
	note             string // for the next view: what a sync in the background copied
	unsaid           tally  // copied in the background, before the phone went away in the middle
	notice           string // something to say once the photos are copied
	show             func(view)
	answers          chan string   // holds one, so that nothing else has to wait until it is taken
	caller           *phone        // its sync button ended the last wait
	missed           bool          // the person asked for a sync, but no phone was there yet
	places           chan string   // a folder chosen for a new phone
	changed          chan struct{} // holds one when a setting changed that a wait should end for

	direct bool // looking for direct links or using one
	links  directLinks

	bells   bells
	ringing []string             // the bells that ring
	rung    map[string]time.Time // when each phone's bell rang last, by key
	looking chan []*phone        // gives the phones that are there, while it looks for them in the background
	there   []*phone             // what that gave

	// for syncing in the background
	last      view                 // what is shown
	due       map[string]time.Time // when to look for each phone again, by key
	synced    time.Time            // when everything on a phone was copied
	result    view                 // of the last sync
	resultAt  time.Time
	checked   time.Time // when it looked for an update, by the clock on the wall so that sleep counts
	scannedAt time.Time // when it looked for phones on the whole network
	scanning  sync.Mutex
	scanned   string // and which network that was
}

func (s *screen) put(v view) {
	select {
	case <-s.answers: // for the view before this one
	default:
	}
	s.last = v
	s.again()
}

// again shows what is shown, with what changed beside it. A button that was pressed still counts.
func (s *screen) again() {
	v := s.last
	v.Version, v.Direct, v.Bells, v.Ring = version, s.direct, s.cfg.bells(), s.ringing
	v.Phones, v.Updates, v.Background, v.Startup, v.Notify = s.cfg.shown()
	if v.Notify {
		v.Note = s.note
	}
	s.note = ""
	switch len(v.Phones) {
	case 0:
		v.Folder = s.cfg.base
	case 1:
		if v.Place == "" { // otherwise it shows already
			v.Folder = v.Phones[0].Folder
		}
	default:
		if v.Place == "" {
			v.Folder = s.cfg.recent()
		}
	}
	for i := range v.Phones {
		if s.refusal != "" && v.Phones[i].ID == s.refused {
			v.Phones[i].Error = s.refusal
		}
	}
	if !v.Busy && v.Progress == 0 {
		v.Progress = -1
	}
	s.show(v)
}

// wait shows a view until the button is pressed. The sync button on a phone counts too, and makes it the caller. In the background it waits no
// longer than d. It also ends when the setting for that changes.
func (s *screen) wait(v view, d time.Duration) (pressed bool) {
	if l := s.last; l.Title != v.Title || l.Detail != v.Detail || l.Button != v.Button || l.Busy {
		s.put(v)
	}
	var later <-chan time.Time
	if s.cfg.watching() {
		later = time.After(d)
	}
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	called, turned := s.calls(ctx, s.cfg.phones())
	for {
		select {
		case s.caller = <-called:
			return true
		case p := <-turned:
			s.cfg.remember(p)
			s.again()
			s.offer(p)
		case <-s.answers:
			s.last = view{} // the window took the button away
			return true
		case s.there = <-s.looking:
			s.looking = nil
			return false
		case <-s.bells.came:
			pushed := s.bells.take()
			if later == nil && !pushed.called && !s.missed {
				continue // it came near, but syncs only when someone asks
			}
			fresh := false
			for _, key := range pushed.keys {
				// a phone at the edge of Bluetooth's reach comes and goes all the time
				if pushed.called || time.Since(s.rung[key]) > syncAgain {
					delete(s.due, key)
					delete(s.rung, key)
					fresh = true
				}
			}
			if !fresh {
				continue
			}
			s.looking = nil // it began before the phone was there
			return false
		case <-later:
			return false
		case <-s.changed:
			return false
		}
	}
}

// how often to look for an update while it stays open, before a sync
const lookForUpdate = 24 * time.Hour

func main() {
	app := flag.String("app", "", "the program or .app bundle this belongs to")
	chosen := flag.String("folder", "", "the folder the person chose for the photos, kept from now on")
	phone := flag.String("phone", "", "the id of the phone that -folder is for")
	unlink := flag.String("unlink", "", "forget the linked phone with this id")
	link := flag.Bool("link", false, "link another phone first")
	updated := flag.Bool("updated", false, "started right after an update")
	flag.Parse()
	if *app == "" {
		os.Exit(2)
	}
	out := json.NewEncoder(os.Stdout)
	cfg := loadConfig()
	cfg.base = photoFolder(*app, cfg)
	refusal := ""
	if *chosen != "" && *phone != "" {
		if user := cfg.setFolder(*phone, *chosen); user != "" {
			refusal = user + " already uses that folder."
		}
	} else if *chosen != "" {
		cfg.change(func() { cfg.Folder = *chosen }) // when it can't be kept, it asks again next time
		cfg.base = *chosen
	}
	if *unlink != "" {
		cfg.forget(*unlink)
	}
	s := &screen{cfg: cfg, refused: *phone, refusal: refusal, show: func(v view) { out.Encode(v) }, answers: make(chan string, 1), places: make(chan string, 1), changed: make(chan struct{}, 1), links: directLinks{came: make(chan struct{}, 1)}, checked: time.Now().Round(0), due: map[string]time.Time{}, rung: map[string]time.Time{}, bells: bells{came: make(chan struct{}, 1)}}
	go func() {
		in := bufio.NewScanner(os.Stdin)
		for in.Scan() {
			var m struct {
				Text       string
				Place      string // the folder chosen for a new phone
				Direct     string // the address of a direct link
				Bell, Says string // a Bluetooth service, and what there is to say about it (bell.go)
				// a setting that was changed
				Updates, Background, Startup, Notify *bool
			}
			if json.Unmarshal(in.Bytes(), &m) != nil {
				continue
			}
			if m.Direct != "" {
				s.links.add(m.Direct)
			} else if m.Bell != "" {
				s.hear(m.Says, m.Bell)
			} else if m.Place != "" {
				select {
				case s.places <- m.Place:
				default:
				}
			} else if m.Updates != nil {
				cfg.change(func() { cfg.NoUpdates = !*m.Updates })
			} else if m.Startup != nil {
				cfg.change(func() { cfg.NoStartup = !*m.Startup })
			} else if m.Notify != nil {
				cfg.change(func() { cfg.NoNotes = !*m.Notify })
			} else if m.Background != nil {
				cfg.change(func() { cfg.Background = *m.Background })
				select {
				case s.changed <- struct{}{}:
				default:
				}
			} else {
				select {
				case s.answers <- m.Text:
				default: // the button was pressed already
				}
			}
		}
		// the window is gone; a drive that hangs doesn't keep this running
		time.AfterFunc(5*time.Second, func() { os.Exit(0) })
		stopCopying()
		copying.Lock()
		removeUnfinished()
		os.Exit(0)
	}()
	s.put(view{Title: "Starting", Busy: true, Progress: -1})
	cleanUp(*app)
	if !*updated {
		s.update(*app)
	}
	if cfg.base == "" {
		s.put(view{Title: "Choose a photo folder", Button: "Choose folder", Pick: true})
		select {} // the window starts this again with the folder
	}
	for _, l := range cfg.phones() {
		if l.New { // it was closed before that was answered
			s.confirm(l.mark())
		}
	}
	for asked := *link && s.linkAnother(); ; {
		// the new version syncs when it starts; a phone that called wants its list asked for right away
		if s.caller == nil && time.Since(s.checked) > lookForUpdate {
			s.checked = time.Now().Round(0)
			s.update(*app)
		}
		if cfg.watching() && !asked {
			asked = s.watch()
		} else {
			asked = s.run()
		}
	}
}

// update doesn't return when there was an update: the window starts the new version.
func (s *screen) update(app string) {
	if _, on, _, _, _ := s.cfg.shown(); on && update(app, s) {
		s.put(view{Title: "Updated", Busy: true, Progress: -1, Restart: true})
		select {}
	}
}

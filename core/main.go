// This Source Code Form is subject to the terms of the Mozilla Public License, v. 2.0.
// If a copy of the MPL was not distributed with this file, You can obtain one at https://mozilla.org/MPL/2.0/.

// The part of Raw Photos Sync that Windows and Mac share: finding the phone, pairing, copying and
// updating. The window of each system (../windows, ../mac) starts it and talks to it in lines of
// JSON: a view to show on standard output, what the person did on standard input. It ends when the
// window closes its input.
package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"os"
	"strings"
	"time"
)

// version is set by the build from ../VERSION.
var version = "0.0.0"

// view is everything a window shows.
type view struct {
	Title    string  `json:"title"`
	Detail   string  `json:"detail"`
	Busy     bool    `json:"busy"`     // working, with no known end
	Progress float64 `json:"progress"` // 0 to 1 while copying, otherwise -1
	Ask      string  `json:"ask"`      // label of a text box to show, or empty
	Hint     string  `json:"hint"`     // example of what to type
	Error    string  `json:"error"`    // what was wrong with the last answer
	QR       []byte  `json:"qr"`       // PNG of a QR code to show
	Digits   bool    `json:"digits"`   // the text box takes the six digit code
	Button   string  `json:"button"`   // or empty
	Pick     bool    `json:"pick"`     // the button lets the person choose the folder
	Restart  bool    `json:"restart"`  // updated: start the program again and close this one
	Folder   string  `json:"folder"`
	Phone    string  `json:"phone"`   // where the linked phone was last, or empty
	Updates  bool    `json:"updates"` // it updates itself
	Version  string  `json:"version"`
}

// screen shows views and waits for the button.
type screen struct {
	cfg     *config
	folder  string // empty until it is chosen
	notice  string // something to say once the photos are copied
	show    func(view)
	answers chan string
}

func (s *screen) put(v view) {
	v.Folder, v.Version = s.folder, version
	v.Phone, v.Updates = s.cfg.shown()
	if !v.Busy && v.Progress == 0 {
		v.Progress = -1
	}
	s.show(v)
}

// ask shows a view and waits for the button; the answer is what was typed, if there was a text box.
func (s *screen) ask(v view) string {
	s.put(v)
	return strings.TrimSpace(<-s.answers)
}

func main() {
	app := flag.String("app", "", "the program or .app bundle this belongs to")
	chosen := flag.String("folder", "", "the folder the person chose for the photos, kept from now on")
	unlink := flag.Bool("unlink", false, "forget the linked phone")
	updated := flag.Bool("updated", false, "started right after an update")
	flag.Parse()
	if *app == "" {
		os.Exit(2)
	}
	out := json.NewEncoder(os.Stdout)
	cfg := loadConfig()
	if *chosen != "" {
		cfg.change(func() { cfg.Folder = *chosen }) // when it can't be kept, it asks again next time
	}
	if *unlink {
		cfg.change(func() { cfg.Address, cfg.Token = "", "" })
	}
	s := &screen{cfg: cfg, folder: photoFolder(*app, cfg), show: func(v view) { out.Encode(v) }, answers: make(chan string)}
	go func() {
		in := bufio.NewScanner(os.Stdin)
		for in.Scan() {
			var m struct {
				Text    string
				Updates *bool // the setting, when it was changed
			}
			if json.Unmarshal(in.Bytes(), &m) != nil {
				continue
			}
			if m.Updates != nil {
				cfg.change(func() { cfg.NoUpdates = !*m.Updates })
			} else {
				s.answers <- m.Text
			}
		}
		// the window is gone; a drive that hangs doesn't keep this running
		time.AfterFunc(5*time.Second, func() { os.Exit(0) })
		stopCopying()
		copying.Lock()
		os.Exit(0)
	}()
	s.put(view{Title: "Starting", Busy: true, Progress: -1})
	cleanUp(*app)
	_, updates := cfg.shown()
	if !*updated && updates && update(*app, s) {
		s.put(view{Title: "Updated", Busy: true, Progress: -1, Restart: true})
		select {}
	}
	if s.folder == "" {
		s.put(view{Title: "Choose a folder for your photos", Detail: "New raw photos from your phone are copied there.", Button: "Choose folder", Pick: true})
		select {} // the window starts this again with the folder
	}
	for {
		s.run()
	}
}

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
	"path/filepath"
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
	Digits   bool    `json:"digits"`   // the text box takes the six digit code
	Button   string  `json:"button"`   // or empty
	Restart  bool    `json:"restart"`  // updated: start the program again and close this one
	Folder   string  `json:"folder"`
	Version  string  `json:"version"`
}

// screen shows views and waits for the button.
type screen struct {
	folder  string
	show    func(view)
	answers chan string
}

func (s *screen) put(v view) {
	v.Folder, v.Version = s.folder, version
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
	app := flag.String("app", "", "the program or .app bundle this belongs to; photos go in the folder it is in")
	updated := flag.Bool("updated", false, "started right after an update")
	flag.Parse()
	if *app == "" {
		os.Exit(2)
	}
	out := json.NewEncoder(os.Stdout)
	s := &screen{folder: filepath.Dir(*app), show: func(v view) { out.Encode(v) }, answers: make(chan string)}
	go func() {
		in := bufio.NewScanner(os.Stdin)
		for in.Scan() {
			var m struct{ Text string }
			if json.Unmarshal(in.Bytes(), &m) == nil {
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
	if !*updated && update(*app, s) {
		s.put(view{Title: "Updated", Busy: true, Progress: -1, Restart: true})
		select {}
	}
	for {
		s.run()
	}
}

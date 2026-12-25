// This Source Code Form is subject to the terms of the Mozilla Public License, v. 2.0.
// If a copy of the MPL was not distributed with this file, You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

func count(n int, videos bool) string {
	if videos {
		if n == 1 {
			return "1 file"
		}
		return fmt.Sprintf("%d photos and videos", n)
	}
	if n == 1 {
		return "1 raw photo"
	}
	return fmt.Sprintf("%d raw photos", n)
}

func size(b int64) string {
	if b >= 1e9 {
		return fmt.Sprintf("%.1f GB", float64(b)/1e9)
	}
	return fmt.Sprintf("%.0f MB", float64(b)/1e6)
}

// safeName refuses names that would land outside the folder.
func safeName(s string) bool {
	return s != "" && s != "." && s != ".." && !strings.ContainsAny(s, "/\\:\x00")
}

type progress struct {
	done, total  int64
	index, count int
	name         string
	checking     bool // comparing copies made earlier, for a phone that clears copied photos
}

// differs has the photos whose file here isn't the same any more, usually because it was edited.
var differs = map[string]bool{}

// syncTo copies every photo whose name isn't in the folder yet and returns how many it copied. A
// file that is there stays as it is whatever its size, because photo editors write their changes
// into DNG files. A phone that clears copied photos is then told which ones are here exactly. When there
// is much to copy, faster, if there is one, may move the phone to a direct link.
func syncTo(folder string, p *phone, photos []photo, faster func(wait time.Duration) bool, show func(progress)) (int, error) {
	var todo, unproven []photo
	at := progress{}
	for _, ph := range photos {
		if !safeName(ph.Name) {
			continue
		}
		if i, err := os.Lstat(filepath.Join(folder, ph.Name)); err == nil {
			if ph.Copied != nil && !*ph.Copied && i.Mode().IsRegular() && i.Size() == ph.Size && !differs[ph.ID] {
				unproven = append(unproven, ph)
			}
			continue
		} else if !os.IsNotExist(err) {
			return 0, errors.New("this folder can't be read. Move Rawzy Companion to another folder and open it there")
		}
		todo = append(todo, ph)
		at.total += ph.Size
	}
	at.count = len(todo)
	last, tried := time.Time{}, time.Time{}
	for i, ph := range todo {
		if faster != nil && p.wifi == "" && at.total-at.done > worthDirect && time.Since(tried) > time.Minute {
			faster(10 * time.Second)
			tried = time.Now()
		}
		at.index, at.name = i+1, ph.Name
		before := at.done
		err := p.orWifi(func() error {
			at.done = before
			return copyOne(folder, p, ph, func(n int) {
				at.done += int64(n)
				if time.Since(last) > 200*time.Millisecond {
					last = time.Now()
					show(at)
				}
			})
		})
		if err == nil && ph.Copied != nil {
			to := filepath.Join(folder, ph.Name)
			if err = p.orWifi(func() error { return p.prove(ph, to) }); errors.Is(err, errDiffers) {
				os.Remove(to) // made a moment ago and damaged; the next sync copies it again
			}
		}
		if err != nil {
			return i, err
		}
	}
	for i, ph := range unproven {
		show(progress{index: i + 1, count: len(unproven), name: ph.Name, checking: true})
		err := p.orWifi(func() error { return p.prove(ph, filepath.Join(folder, ph.Name)) })
		if errors.Is(err, errDiffers) {
			differs[ph.ID] = true
		} else if phoneLeft(err) || errors.Is(err, errPair) {
			return len(todo), err
		} // anything else is about this photo alone, which then stays on the phone
	}
	return len(todo), nil
}

// closing ends when the window closes; copying is held while a .part file is being written, so that
// closing can wait to remove it.
var (
	closing, stopCopying = context.WithCancel(context.Background())
	copying              sync.Mutex
	// the .part files that can be gone on with when the phone is back, and the tag of what they are of
	unfinished = map[string]string{}
)

// removeUnfinished is for the end, with copying held.
func removeUnfinished() {
	for part := range unfinished {
		os.Remove(part)
	}
}

// copyOne writes to a .part file first, so a photo is only ever there whole.
func copyOne(folder string, p *phone, ph photo, step func(int)) error {
	cantWrite := func(err error) error {
		if os.IsPermission(err) {
			return errors.New("this folder can't be written to. Move Rawzy Companion to another folder, or allow it to save here, then try again")
		}
		return errors.New("couldn't save " + ph.Name + ". Check that the drive has enough free space")
	}
	copying.Lock()
	defer copying.Unlock()
	to := filepath.Join(folder, ph.Name)
	part := to + ".part"
	tag := unfinished[part]
	delete(unfinished, part)
	how := os.O_WRONLY | os.O_CREATE
	if tag == "" {
		how |= os.O_TRUNC
	}
	f, err := os.OpenFile(part, how, 0o666)
	if err != nil {
		return cantWrite(err)
	}
	tag, err = p.copyTo(f, ph, tag, step)
	if err == nil {
		err = f.Sync() // on the drive, before the phone hears of it
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err == nil {
		when := time.UnixMilli(ph.Date)
		os.Chtimes(part, when, when) // the date is a nicety: the copy is good without it
		err = os.Rename(part, to)
	}
	if phoneLeft(err) && tag != "" {
		unfinished[part] = tag
		return err
	}
	if err != nil {
		os.Remove(part)
		var path *os.PathError
		var link *os.LinkError
		if errors.As(err, &path) || errors.As(err, &link) {
			return cantWrite(err)
		}
		return err
	}
	return nil
}

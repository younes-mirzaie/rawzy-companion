// This Source Code Form is subject to the terms of the Mozilla Public License, v. 2.0.
// If a copy of the MPL was not distributed with this file, You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

func count(n int) string {
	if n == 1 {
		return "1 item"
	}
	return fmt.Sprintf("%d items", n)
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
	waiting      bool // for photos that the phone gets from iCloud
	checking     bool // comparing copies made earlier, for a phone that clears copied photos
}

// differs has the photos whose file here isn't the same any more, usually because it was edited.
var differs = map[string]bool{}

// leftOut says that some photos couldn't be copied although the others were.
type leftOut struct {
	n   int
	why error // for the first of them
}

func (l *leftOut) Error() string {
	return count(l.n) + " couldn't be copied: " + l.why.Error()
}

// driveError is about the folder here, so no other photo can be saved either.
type driveError struct{ error }

// stops is whether err stops a sync. Otherwise it is about one photo alone.
func stops(err error) bool {
	var drive driveError
	return phoneLeft(err) || errors.Is(err, errPair) || errors.Is(err, errOther) || errors.As(err, &drive)
}

// tally counts photos and videos apart.
type tally struct{ photos, videos int }

func (t *tally) add(name string, n int) {
	if ext := filepath.Ext(name); strings.EqualFold(ext, ".mov") || strings.EqualFold(ext, ".mp4") {
		t.videos += n
	} else {
		t.photos += n
	}
}

func (t *tally) join(o tally) { t.photos, t.videos = t.photos+o.photos, t.videos+o.videos }

// String is like 2 photos and 1 video, and empty for none.
func (t tally) String() string {
	var parts []string
	for _, p := range []struct {
		n    int
		what string
	}{{t.photos, "photo"}, {t.videos, "video"}} {
		if p.n > 1 {
			p.what += "s"
		}
		if p.n > 0 {
			parts = append(parts, fmt.Sprint(p.n, " ", p.what))
		}
	}
	return strings.Join(parts, " and ")
}

// syncTo copies every photo whose name isn't in the folder yet and returns what it copied. One
// that can't be copied doesn't hold up the others; the error is a leftOut then. A
// file that is there stays as it is whatever its size, because photo editors write their changes
// into DNG files. A phone that clears copied photos is then told which ones are here exactly. When there
// is much to copy, faster, if there is one, may move the phone to a direct link.
func syncTo(folder string, p *phone, photos []photo, faster func(wait time.Duration) bool, show func(progress)) (tally, error) {
	var todo, unproven []photo
	out := &leftOut{}
	leave := func(why error) {
		if out.n++; out.why == nil {
			out.why = why
		}
	}
	names := map[string]bool{}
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
			return tally{}, errors.New("can't read the photo folder. Choose another in Settings")
		}
		// a second one would replace the first, which the phone may have cleared by then
		if name := strings.ToLower(ph.Name); names[name] {
			leave(errors.New("two are called " + ph.Name))
			continue
		} else {
			names[name] = true
		}
		todo = append(todo, ph)
		at.total += ph.Size
	}
	at.count = len(todo)
	var copied tally
	last, tried := time.Time{}, time.Time{}
	for len(todo) > 0 {
		if faster != nil && p.wifi == "" && at.total-at.done > worthDirect && time.Since(tried) > time.Minute {
			faster(10 * time.Second)
			tried = time.Now()
		}
		at.index++
		next, waited := -1, time.Now()
		for {
			err := p.orWifi(func() (err error) {
				next, err = p.pick(todo)
				return err
			})
			if err == nil && next < 0 && time.Since(waited) > cloudWait {
				err = errStopped
			}
			if err != nil {
				return copied, err
			}
			if at.waiting = next < 0; !at.waiting {
				break
			}
			show(at)
		}
		ph := todo[next]
		todo = slices.Delete(todo, next, next+1)
		at.name = ph.Name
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
		if err == nil {
			copied.add(ph.Name, 1)
			if ph.Copied != nil {
				to := filepath.Join(folder, ph.Name)
				if err = p.orWifi(func() error { return p.prove(ph, to) }); errors.Is(err, errDiffers) {
					os.Remove(to) // made a moment ago and damaged; the next sync copies it again
					copied.add(ph.Name, -1)
				} else if err != nil && !stops(err) {
					err = nil // the copy is good, and the photo stays on the phone
				}
			}
		}
		if err != nil {
			if stops(err) {
				return copied, err
			}
			at.done = before
			at.total -= ph.Size
			if !errors.Is(err, errGone) { // deleted since the phone made its list
				leave(err)
			}
		}
	}
	for i, ph := range unproven {
		show(progress{index: i + 1, count: len(unproven), name: ph.Name, checking: true})
		err := p.orWifi(func() error { return p.prove(ph, filepath.Join(folder, ph.Name)) })
		if errors.Is(err, errDiffers) {
			differs[ph.ID] = true
		} else if err != nil && stops(err) {
			return copied, err
		} // anything else is about this photo alone, which then stays on the phone
	}
	if out.n > 0 {
		return copied, out
	}
	return copied, nil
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
			return driveError{errors.New("can't save to the photo folder. Choose another in Settings")}
		}
		return driveError{errors.New("couldn't save " + ph.Name + ". The drive may be full")}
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
		if i, e := os.Stat(folder); e == nil && i.IsDir() && !os.IsPermission(err) {
			return errors.New("this computer can't save the name " + ph.Name)
		}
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

// This Source Code Form is subject to the terms of the Mozilla Public License, v. 2.0.
// If a copy of the MPL was not distributed with this file, You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func count(n int) string {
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

// syncTo copies every photo whose name isn't in the folder yet. A file that is there stays as it is
// whatever its size, because photo editors write their changes into DNG files.
func syncTo(folder string, p *phone, photos []photo) error {
	var todo []photo
	var total int64
	for _, ph := range photos {
		if !safeName(ph.Name) {
			continue
		}
		if _, err := os.Lstat(filepath.Join(folder, ph.Name)); err == nil {
			continue
		} else if !os.IsNotExist(err) {
			return errors.New("this folder can't be read. Move this program to another folder and run it from there")
		}
		todo = append(todo, ph)
		total += ph.Size
	}
	fmt.Println()
	if len(photos) == 0 {
		fmt.Println("No raw photos on the phone yet.")
		return nil
	}
	if len(todo) == 0 {
		fmt.Printf("Up to date: %s.\n", count(len(photos)))
		return nil
	}
	fmt.Printf("%s to copy, %s\n", count(len(todo)), size(total))
	var done int64
	last := time.Time{}
	for i, ph := range todo {
		show := func(n int) {
			done += int64(n)
			if time.Since(last) > 200*time.Millisecond || done == total {
				last = time.Now()
				fmt.Printf("\r%3d%%  %d of %d  %s   ", done*100/max(total, 1), i+1, len(todo), ph.Name)
			}
		}
		if err := copyOne(folder, p, ph, show); err != nil {
			fmt.Println()
			if i > 0 {
				fmt.Printf("%s copied.\n", count(i))
			}
			return err
		}
	}
	fmt.Println()
	fmt.Printf("Done: %s copied.\n", count(len(todo)))
	return nil
}

// copyOne writes to a .part file first, so a photo is only ever there whole.
func copyOne(folder string, p *phone, ph photo, step func(int)) error {
	cantWrite := func(err error) error {
		if os.IsPermission(err) {
			return errors.New("this folder can't be written to. Move this program to another folder, or allow it to save here, and run it again")
		}
		return errors.New("couldn't save " + ph.Name + ". Check that the drive has enough free space")
	}
	to := filepath.Join(folder, ph.Name)
	part := to + ".part"
	f, err := os.Create(part)
	if err != nil {
		return cantWrite(err)
	}
	err = p.copyTo(f, ph, step)
	if e := f.Close(); err == nil {
		err = e
	}
	if err == nil {
		when := time.UnixMilli(ph.Date)
		os.Chtimes(part, when, when) // the date is a nicety: the copy is good without it
		err = os.Rename(part, to)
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

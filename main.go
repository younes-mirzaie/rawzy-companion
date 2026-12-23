// This Source Code Form is subject to the terms of the Mozilla Public License, v. 2.0.
// If a copy of the MPL was not distributed with this file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Raw Photos Sync copies the raw photos from the phone's Raw Photos app into the folder this
// program is in. It only adds files the folder doesn't have: it never replaces or deletes one,
// here or on the phone.
package main

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func main() {
	fmt.Println("Raw Photos Sync")
	fmt.Println()
	in := bufio.NewReader(os.Stdin)
	err := run(in)
	if err != nil {
		fmt.Println()
		fmt.Println(sentence(err))
	}
	// started with a double-click, the window would close before anyone could read it
	if s, e := os.Stdin.Stat(); e == nil && s.Mode()&os.ModeCharDevice != 0 {
		fmt.Println()
		fmt.Print("Press Enter to close. ")
		in.ReadString('\n')
	}
	if err != nil {
		os.Exit(1)
	}
}

func sentence(err error) string {
	s := err.Error()
	return strings.ToUpper(s[:1]) + s[1:] + "."
}

func run(in *bufio.Reader) error {
	exe, err := os.Executable()
	if err != nil {
		return errors.New("couldn't tell which folder this program is in")
	}
	if real, e := filepath.EvalSymlinks(exe); e == nil {
		exe = real
	}
	folder := filepath.Dir(exe)
	fmt.Println("Folder: " + folder)

	cfg := loadConfig()
	if len(os.Args) > 1 {
		cfg.Address = os.Args[1]
	}
	asked := false
	for {
		if cfg.Address == "" {
			a, err := prompt(in, "Phone address (in Raw Photos, under Web access): ")
			if err != nil {
				return err
			}
			cfg.Address = a
			asked = true
		}
		base, err := baseURL(cfg.Address)
		if err != nil {
			fmt.Println(sentence(err))
			cfg.Address = ""
			if len(os.Args) > 1 {
				return err
			}
			continue
		}
		p := &phone{base: base, token: cfg.Token}
		fmt.Println("Phone:  " + strings.TrimPrefix(base, "http://"))
		photos, err := p.list()
		for errors.Is(err, errPair) {
			code, e := prompt(in, "Code shown on the phone: ")
			if e != nil {
				return e
			}
			if e = p.pair(code); e != nil {
				if errors.Is(e, errUnreachable) {
					return e
				}
				fmt.Println(sentence(e))
				continue
			}
			photos, err = p.list()
		}
		if errors.Is(err, errUnreachable) && !asked && len(os.Args) == 1 {
			// the phone may have a new address since last time
			fmt.Println(sentence(err))
			a, e := prompt(in, "Press Enter to try again, or type the phone's new address: ")
			if e != nil {
				return e
			}
			if a != "" {
				cfg.Address = a
			}
			continue
		}
		if err != nil {
			return err
		}
		cfg.Address, cfg.Token = strings.TrimPrefix(base, "http://"), p.token
		if err := cfg.save(); err != nil {
			fmt.Println("Couldn't remember the phone's address for next time.")
		}
		return syncTo(folder, p, photos)
	}
}

func prompt(in *bufio.Reader, text string) (string, error) {
	fmt.Print(text)
	s, err := in.ReadString('\n')
	s = strings.TrimSpace(s)
	if err != nil && s == "" {
		return "", errors.New("nothing was typed")
	}
	return s, nil
}

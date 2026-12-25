// This Source Code Form is subject to the terms of the Mozilla Public License, v. 2.0.
// If a copy of the MPL was not distributed with this file, You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
)

// linked is one phone whose photos come here.
type linked struct {
	Address string `json:"address"` // where it was last
	Token   string `json:"token"`
	Name    string `json:"name,omitempty"`   // what it calls itself; empty when it doesn't say
	Folder  string `json:"folder,omitempty"` // inside the photo folder; empty for the photo folder itself
}

func (l linked) name() string {
	if l.Name == "" {
		return "Phone"
	}
	return l.Name
}

// mark names a phone to the window without giving its token away.
func (l linked) mark() string { return who(l.Token) }

// config is kept in the user's own settings folder, not next to the photos, because the tokens
// open the phones' photos to whoever has them.
type config struct {
	mu         sync.Mutex // the settings can change while a sync runs
	Phones     []linked   `json:"phones,omitempty"`
	Folder     string     `json:"folder,omitempty"`     // where the photos go; empty for the folder the app is in
	NoUpdates  bool       `json:"noUpdates,omitempty"`  // the person turned automatic updates off
	Background bool       `json:"background,omitempty"` // keep running and sync whenever a phone is there
}

// change makes a change and keeps it.
func (c *config) change(f func()) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	f()
	return c.save()
}

// remember adds a phone, or updates the one with the same token. The first gets the photo folder
// itself and the others a folder in it, because two phones can give different photos the same name.
func (c *config) remember(p *phone) {
	c.mu.Lock()
	defer c.mu.Unlock()
	address := strings.TrimPrefix(p.base, "http://")
	taken := map[string]bool{}
	for i := range c.Phones {
		l := &c.Phones[i]
		// the same phone linked once more has a new token
		if l.Token == p.token || l.Address == address && l.Name == p.name {
			if l.Token != p.token || l.Address != address || p.name != "" && l.Name != p.name {
				l.Address, l.Token = address, p.token
				if p.name != "" {
					l.Name = p.name
				}
				c.save()
			}
			return
		}
		taken[strings.ToLower(l.Folder)] = true
	}
	l := linked{Address: address, Token: p.token, Name: p.name}
	if taken[""] {
		name := folderName(l.name())
		l.Folder = name
		for n := 2; taken[strings.ToLower(l.Folder)]; n++ {
			l.Folder = fmt.Sprintf("%s %d", name, n)
		}
	}
	c.Phones = append(c.Phones, l)
	c.save()
}

func (c *config) forget(mark string) {
	c.change(func() { c.Phones = slices.DeleteFunc(c.Phones, func(l linked) bool { return l.mark() == mark }) })
}

func (c *config) phones() []linked {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.Phones)
}

// folderName makes a phone's name fit for a folder on every system.
func folderName(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < 32 || strings.ContainsRune(`/\:*?"<>|`, r) {
			return -1
		}
		return r
	}, s)
	if s = strings.Trim(s, ". "); s == "" {
		return "Phone"
	}
	return s
}

// phoneRow is a linked phone as the settings show it.
type phoneRow struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Detail string `json:"detail"`
}

// shown is what the settings show: the linked phones, whether the app updates itself, and whether it
// syncs in the background.
func (c *config) shown() (phones []phoneRow, updates, background bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	phones = []phoneRow{}
	for _, l := range c.Phones {
		at := l.Address
		if u, err := url.Parse("http://" + l.Address); err == nil && u.Hostname() != "" {
			at = u.Hostname()
		}
		r := phoneRow{l.mark(), l.name(), "Last found at " + at}
		if l.Folder != "" {
			r.Detail += ". Photos go to the folder " + l.Folder + "."
		}
		phones = append(phones, r)
	}
	return phones, !c.NoUpdates, c.Background
}

// watching is whether to sync without being asked. Without a phone, the QR code shows instead.
func (c *config) watching() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.Background && len(c.Phones) > 0
}

func configPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	// the app's first name, so that updated copies keep their phone
	return filepath.Join(dir, "Raw Photos Sync", "settings.json"), nil
}

func loadConfig() *config {
	c := &config{}
	if path, err := configPath(); err == nil {
		if b, err := os.ReadFile(path); err == nil && json.Unmarshal(b, c) != nil {
			c = &config{}
		} else if old := (linked{}); len(c.Phones) == 0 && json.Unmarshal(b, &old) == nil && old.Token != "" {
			c.Phones = []linked{{Address: old.Address, Token: old.Token}} // before 0.8 there was one phone
		}
	}
	return c
}

func (c *config) save() error {
	path, err := configPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o600)
}

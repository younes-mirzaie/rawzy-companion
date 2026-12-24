// This Source Code Form is subject to the terms of the Mozilla Public License, v. 2.0.
// If a copy of the MPL was not distributed with this file, You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"sync"
)

// config is kept in the user's own settings folder, not next to the photos, because the token
// opens the phone's photos to whoever has it.
type config struct {
	mu        sync.Mutex // the settings can change while a sync runs
	Address   string     `json:"address"`
	Token     string     `json:"token"`
	Folder    string     `json:"folder,omitempty"`    // where the photos go; empty for the folder the app is in
	NoUpdates bool       `json:"noUpdates,omitempty"` // the person turned automatic updates off
}

// change makes a change and keeps it.
func (c *config) change(f func()) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	f()
	return c.save()
}

// shown is what the settings show: where the linked phone was last, empty without one, and
// whether the app updates itself.
func (c *config) shown() (phone string, updates bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.Token != "" {
		phone = c.Address
		if u, err := url.Parse("http://" + c.Address); err == nil && u.Hostname() != "" {
			phone = u.Hostname()
		}
	}
	return phone, !c.NoUpdates
}

func configPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "Raw Photos Sync", "settings.json"), nil
}

func loadConfig() *config {
	c := &config{}
	if path, err := configPath(); err == nil {
		if b, err := os.ReadFile(path); err == nil && json.Unmarshal(b, c) != nil {
			c = &config{}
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

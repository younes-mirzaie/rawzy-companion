// This Source Code Form is subject to the terms of the Mozilla Public License, v. 2.0.
// If a copy of the MPL was not distributed with this file, You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// config is kept in the user's own settings folder, not next to the photos, because the token
// opens the phone's photos to whoever has it.
type config struct {
	Address string `json:"address"`
	Token   string `json:"token"`
	Folder  string `json:"folder,omitempty"` // where the photos go; empty for the folder the app is in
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

// This Source Code Form is subject to the terms of the Mozilla Public License, v. 2.0.
// If a copy of the MPL was not distributed with this file, You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// photoFolder is the chosen folder, or else the one the app is in, unless that is a place for apps
// or can't be written to, like the disk image. Then it is empty: the person has to choose.
func photoFolder(app string, cfg *config) string {
	if cfg.Folder != "" {
		return cfg.Folder
	}
	dir := filepath.Dir(app)
	for _, place := range appPlaces() {
		if place == "" {
			continue
		}
		if in, err := filepath.Rel(place, dir); err == nil && in != ".." && !strings.HasPrefix(in, ".."+string(filepath.Separator)) {
			return ""
		}
	}
	f, err := os.CreateTemp(dir, ".rawzy-*")
	if err != nil {
		return ""
	}
	f.Close()
	os.Remove(f.Name())
	return dir
}

func appPlaces() []string {
	if runtime.GOOS == "windows" {
		places := []string{os.Getenv("ProgramFiles"), os.Getenv("ProgramFiles(x86)")}
		if local := os.Getenv("LocalAppData"); local != "" {
			places = append(places, filepath.Join(local, "Programs"))
		}
		return places
	}
	places := []string{"/Applications"}
	if home, err := os.UserHomeDir(); err == nil {
		places = append(places, filepath.Join(home, "Applications"))
	}
	return places
}

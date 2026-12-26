// This Source Code Form is subject to the terms of the Mozilla Public License, v. 2.0.
// If a copy of the MPL was not distributed with this file, You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestSettingsAreKept(t *testing.T) {
	home := t.TempDir()
	for _, v := range []string{"XDG_CONFIG_HOME", "AppData", "HOME"} {
		t.Setenv(v, home)
	}
	c := loadConfig()
	if phones, updates, _, _ := c.shown(); len(phones) != 0 || !updates {
		t.Fatalf("new settings show %v, %v", phones, updates)
	}
	if err := c.change(func() {
		c.Phones, c.NoUpdates = []linked{{Address: "192.168.1.20:8096", Key: "secret", Name: "Lumia"}}, true
	}); err != nil {
		t.Fatal(err)
	}
	if phones, updates, _, _ := loadConfig().shown(); len(phones) != 1 || phones[0].Name != "Lumia" || updates {
		t.Fatalf("kept settings show %v, %v", phones, updates)
	}
	c.forget(linked{Key: "secret"}.mark())
	if phones, updates, _, _ := loadConfig().shown(); len(phones) != 0 || updates {
		t.Fatalf("after unlinking, the settings show %v, %v", phones, updates)
	}
}

func TestSeveralPhones(t *testing.T) {
	home := t.TempDir()
	for _, v := range []string{"XDG_CONFIG_HOME", "AppData", "HOME"} {
		t.Setenv(v, home)
	}
	path, _ := configPath()
	os.MkdirAll(filepath.Dir(path), 0o700)
	os.WriteFile(path, []byte(`{"phones":[{"address":"192.168.1.20:8096","key":"old"}],"background":true}`), 0o600)
	c := loadConfig()
	if p := c.phones(); len(p) != 1 || p[0].Key != "old" || p[0].Address != "192.168.1.20:8096" || !c.Background {
		t.Fatal("lost the phone", p)
	}
	c.remember(&phone{base: "http://192.168.1.30:8096", key: "b", name: "My: iPhone."})
	c.remember(&phone{base: "http://192.168.1.31:8096", key: "c", name: "my iphone"})
	c.remember(&phone{base: "http://192.168.1.21:8096", key: "old", name: "Lumia 950"})
	p := loadConfig().phones()
	if len(p) != 3 || p[0].Folder != "" || p[0].Name != "Lumia 950" || p[0].Address != "192.168.1.21:8096" || p[1].Folder != "My iPhone" || p[2].Folder != "my iphone 2" {
		t.Fatal(p)
	}
	c.remember(&phone{base: "http://192.168.1.31:8096", key: "c2", name: "my iphone"})
	if p := c.phones(); len(p) != 3 || p[2].Key != "c2" {
		t.Fatal("linking a phone again made a second one", p)
	}
	c.forget(linked{Key: "old"}.mark())
	c.remember(&phone{base: "http://192.168.1.21:8096", key: "new", name: "../x"})
	if p := loadConfig().phones(); len(p) != 3 || p[2].Folder != "x" {
		t.Fatal(p)
	}
	mine, theirs := t.TempDir(), t.TempDir()
	if user := c.setFolder(linked{Key: "b"}.mark(), mine); user != "" || c.folder(c.phones()[0]) != mine {
		t.Fatal("the chosen folder", user, c.phones())
	}
	if user := c.setFolder(linked{Key: "new"}.mark(), mine); user != "My: iPhone." || c.phones()[2].Folder != "x" {
		t.Fatal("two phones in one folder", user, c.phones())
	}
	if user := c.setFolder(linked{Key: "new"}.mark(), theirs); user != "" || loadConfig().phones()[2].Folder != theirs {
		t.Fatal(user, c.phones())
	}
	c.confirm(linked{Key: "c2"}.mark(), "Work")
	c.confirm(linked{Key: "b"}.mark(), "My: iPhone.")
	c.remember(&phone{base: "http://192.168.1.31:8096", key: "c2", name: "renamed"})
	c.remember(&phone{base: "http://192.168.1.30:8096", key: "b", name: "Renamed"})
	if p := loadConfig().phones(); p[1].name() != "Work" || p[1].New || p[0].name() != "Renamed" || !p[2].New {
		t.Fatal("names", p)
	}
	c.remember(&phone{base: "http://192.168.1.31:8096", key: "c3", name: "renamed 13"})
	if p := c.phones(); len(p) != 3 || p[1].Key != "c3" || p[1].name() != "Work" || !p[1].New {
		t.Fatal("linked again after an update", p)
	}
	if folderName("../x") != "x" || folderName(" . ") != "Phone" {
		t.Fatal(folderName("../x"))
	}
}

// Phones that were linked before syncing was encrypted don't sync, but keep their name and folder when
// they are linked again, also at another address.
func TestLinkedBeforeEncryption(t *testing.T) {
	home := t.TempDir()
	for _, v := range []string{"XDG_CONFIG_HOME", "AppData", "HOME"} {
		t.Setenv(v, home)
	}
	path, _ := configPath()
	os.MkdirAll(filepath.Dir(path), 0o700)
	os.WriteFile(path, []byte(`{"phones":[{"address":"192.168.1.20:8096","token":"a","name":"Lumia"},
		{"address":"192.168.1.30:8096","token":"b","name":"iPhone 13","called":"Mine","folder":"iPhone"}],"background":true}`), 0o600)
	c := loadConfig()
	rows, _, _, _ := c.shown()
	if len(c.phones()) != 0 || c.watching() || !c.outdated() || len(rows) != 2 || rows[0].ID == rows[1].ID {
		t.Fatal(c.phones(), rows)
	}
	c.remember(&phone{base: "http://192.168.1.99:8096", key: "new", name: "iPhone 13"})
	if p := c.phones(); len(p) != 1 || p[0].name() != "Mine" || p[0].Folder != "iPhone" || p[0].Key != "new" || p[0].New || !c.outdated() {
		t.Fatal(p)
	}
	c.remember(&phone{base: "http://192.168.1.20:8096", key: "new2", name: "Lumia 950"})
	if p := loadConfig().phones(); len(p) != 2 || p[0].Name != "Lumia 950" || p[0].Folder != "" || c.outdated() {
		t.Fatal(p)
	}
	if b, _ := os.ReadFile(path); strings.Contains(string(b), "token") {
		t.Fatal("kept an old key")
	}
}

// A crash while the settings are written leaves the ones before, and nothing else.
func TestSettingsInOneStep(t *testing.T) {
	home := t.TempDir()
	for _, v := range []string{"XDG_CONFIG_HOME", "AppData", "HOME"} {
		t.Setenv(v, home)
	}
	c := &config{Phones: []linked{{Address: "192.168.1.20:8096", Key: mine, Name: "Lumia"}}}
	for range 2 { // the second replaces the first
		if err := c.save(); err != nil {
			t.Fatal(err)
		}
	}
	path, _ := configPath()
	if n := names(t, filepath.Dir(path)); len(n) != 1 {
		t.Fatal(n)
	}
	b, _ := os.ReadFile(path)
	if open := strings.Contains(string(b), mine); open != (runtime.GOOS != "windows") {
		t.Fatal("the key in the file is readable:", open)
	}
	if p := loadConfig().phones(); len(p) != 1 || p[0].Key != mine {
		t.Fatal(p)
	}
}

// With several phones, the first screen offers the folder of the one that photos last came from.
func TestRecentFolder(t *testing.T) {
	home, base := t.TempDir(), t.TempDir()
	for _, v := range []string{"XDG_CONFIG_HOME", "AppData", "HOME"} {
		t.Setenv(v, home)
	}
	c := &config{Phones: []linked{{Key: "a", Name: "Lumia"}, {Key: "b", Name: "iPhone", Folder: "iPhone"}}, base: base}
	if f := c.recent(); f != "" {
		t.Fatal(f)
	}
	c.copiedFrom("a")
	if f := c.recent(); f != base {
		t.Fatal(f)
	}
	time.Sleep(20 * time.Millisecond) // the clock of Windows is coarse
	c.copiedFrom("b")
	c = loadConfig() // it is kept
	c.base = base
	if f := c.recent(); f != filepath.Join(base, "iPhone") {
		t.Fatal(f)
	}
}

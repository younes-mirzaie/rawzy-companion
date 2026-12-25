// This Source Code Form is subject to the terms of the Mozilla Public License, v. 2.0.
// If a copy of the MPL was not distributed with this file, You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSettingsAreKept(t *testing.T) {
	home := t.TempDir()
	for _, v := range []string{"XDG_CONFIG_HOME", "AppData", "HOME"} {
		t.Setenv(v, home)
	}
	c := loadConfig()
	if phones, updates, _ := c.shown(); len(phones) != 0 || !updates {
		t.Fatalf("new settings show %v, %v", phones, updates)
	}
	if err := c.change(func() { c.Phones, c.NoUpdates = []linked{{Address: "192.168.1.20:8096", Token: "secret"}}, true }); err != nil {
		t.Fatal(err)
	}
	if phones, updates, _ := loadConfig().shown(); len(phones) != 1 || phones[0].Detail != "Last found at 192.168.1.20" || updates {
		t.Fatalf("kept settings show %v, %v", phones, updates)
	}
	c.forget(who("secret"))
	if phones, updates, _ := loadConfig().shown(); len(phones) != 0 || updates {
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
	os.WriteFile(path, []byte(`{"address":"192.168.1.20:8096","token":"old","background":true}`), 0o600)
	c := loadConfig()
	if p := c.phones(); len(p) != 1 || p[0].Token != "old" || p[0].Address != "192.168.1.20:8096" || !c.Background {
		t.Fatal("lost the phone of an older version", p)
	}
	c.remember(&phone{base: "http://192.168.1.30:8096", token: "b", name: "My: iPhone."})
	c.remember(&phone{base: "http://192.168.1.31:8096", token: "c", name: "my iphone"})
	c.remember(&phone{base: "http://192.168.1.21:8096", token: "old", name: "Lumia 950"})
	p := loadConfig().phones()
	if len(p) != 3 || p[0].Folder != "" || p[0].Name != "Lumia 950" || p[0].Address != "192.168.1.21:8096" || p[1].Folder != "My iPhone" || p[2].Folder != "my iphone 2" {
		t.Fatal(p)
	}
	c.remember(&phone{base: "http://192.168.1.31:8096", token: "c2", name: "my iphone"})
	if p := c.phones(); len(p) != 3 || p[2].Token != "c2" {
		t.Fatal("linking a phone again made a second one", p)
	}
	c.forget(who("old"))
	c.remember(&phone{base: "http://192.168.1.21:8096", token: "new", name: "../x"})
	if p := loadConfig().phones(); len(p) != 3 || p[2].Folder != "x" {
		t.Fatal(p)
	}
	mine, theirs := t.TempDir(), t.TempDir()
	if user := c.setFolder(who("b"), mine); user != "" || c.folder(c.phones()[0]) != mine {
		t.Fatal("the chosen folder", user, c.phones())
	}
	if user := c.setFolder(who("new"), mine); user != "My: iPhone." || c.phones()[2].Folder != "x" {
		t.Fatal("two phones in one folder", user, c.phones())
	}
	if user := c.setFolder(who("new"), theirs); user != "" || loadConfig().phones()[2].Folder != theirs {
		t.Fatal(user, c.phones())
	}
	c.confirm(who("c2"), "Work")
	c.confirm(who("b"), "My: iPhone.")
	c.remember(&phone{base: "http://192.168.1.31:8096", token: "c2", name: "renamed"})
	c.remember(&phone{base: "http://192.168.1.30:8096", token: "b", name: "Renamed"})
	if p := loadConfig().phones(); p[1].name() != "Work" || p[1].New || p[0].name() != "Renamed" || !p[2].New {
		t.Fatal("names", p)
	}
	c.remember(&phone{base: "http://192.168.1.31:8096", token: "c3", name: "renamed 13"})
	if p := c.phones(); len(p) != 3 || p[1].Token != "c3" || p[1].name() != "Work" || p[1].New {
		t.Fatal("linked again after an update", p)
	}
	if folderName("../x") != "x" || folderName(" . ") != "Phone" {
		t.Fatal(folderName("../x"))
	}
}

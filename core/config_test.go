// This Source Code Form is subject to the terms of the Mozilla Public License, v. 2.0.
// If a copy of the MPL was not distributed with this file, You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import "testing"

func TestSettingsAreKept(t *testing.T) {
	home := t.TempDir()
	for _, v := range []string{"XDG_CONFIG_HOME", "AppData", "HOME"} {
		t.Setenv(v, home)
	}
	c := loadConfig()
	if phone, updates, _ := c.shown(); phone != "" || !updates {
		t.Fatalf("new settings show %q, %v", phone, updates)
	}
	if err := c.change(func() { c.Address, c.Token, c.NoUpdates = "192.168.1.20:8096", "secret", true }); err != nil {
		t.Fatal(err)
	}
	if phone, updates, _ := loadConfig().shown(); phone != "192.168.1.20" || updates {
		t.Fatalf("kept settings show %q, %v", phone, updates)
	}
	c.change(func() { c.Address, c.Token = "", "" })
	if phone, updates, _ := loadConfig().shown(); phone != "" || updates {
		t.Fatalf("after unlinking, the settings show %q, %v", phone, updates)
	}
}

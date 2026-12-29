// This Source Code Form is subject to the terms of the Mozilla Public License, v. 2.0.
// If a copy of the MPL was not distributed with this file, You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"os"
	"testing"
)

// The tests never see the settings of whoever runs them: a test that saves its own would unlink their phone.
func TestMain(m *testing.M) {
	home, err := os.MkdirTemp("", "rawzy-test")
	if err != nil {
		panic(err)
	}
	for _, v := range []string{"HOME", "XDG_CONFIG_HOME", "AppData", "LocalAppData", "USERPROFILE"} {
		os.Setenv(v, home)
	}
	code := m.Run()
	os.RemoveAll(home)
	os.Exit(code)
}

// This Source Code Form is subject to the terms of the Mozilla Public License, v. 2.0.
// If a copy of the MPL was not distributed with this file, You can obtain one at https://mozilla.org/MPL/2.0/.

//go:build !windows

package main

// On a Mac the keys stay as they are, in a file that only this user can read. The Keychain would ask
// again after each update, because the app isn't signed with a developer's name.
func seal(key string) string    { return key }
func unseal(kept string) string { return kept }

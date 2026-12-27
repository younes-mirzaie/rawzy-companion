// This Source Code Form is subject to the terms of the Mozilla Public License, v. 2.0.
// If a copy of the MPL was not distributed with this file, You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"encoding/base64"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

const sealed = "windows:" // before a key that Windows encrypted for this user

// seal has Windows encrypt a key, so that another user or a copy of the file can't open it.
func seal(key string) string {
	if key == "" {
		return ""
	}
	b := []byte(key)
	in, out := windows.DataBlob{Size: uint32(len(b)), Data: &b[0]}, windows.DataBlob{}
	if windows.CryptProtectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out) != nil {
		return key // better than losing the link
	}
	return sealed + base64.StdEncoding.EncodeToString(taken(out))
}

// unseal gives the key back, or nothing when Windows can't open it. A key that Windows couldn't encrypt is as it was.
func unseal(kept string) string {
	text, ok := strings.CutPrefix(kept, sealed)
	if !ok {
		return kept
	}
	b, err := base64.StdEncoding.DecodeString(text)
	if err != nil || len(b) == 0 {
		return ""
	}
	in, out := windows.DataBlob{Size: uint32(len(b)), Data: &b[0]}, windows.DataBlob{}
	if windows.CryptUnprotectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out) != nil {
		return ""
	}
	return string(taken(out))
}

// taken copies what Windows made and gives its memory back.
func taken(d windows.DataBlob) []byte {
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(d.Data)))
	return append([]byte(nil), unsafe.Slice(d.Data, d.Size)...)
}

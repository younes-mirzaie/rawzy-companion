// This Source Code Form is subject to the terms of the Mozilla Public License, v. 2.0.
// If a copy of the MPL was not distributed with this file, You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func zipOf(t *testing.T, files ...string) []byte {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for _, n := range files {
		h := &zip.FileHeader{Name: n}
		h.SetMode(0o755)
		w, err := z.CreateHeader(h)
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprint(w, "new")
	}
	z.Close()
	return b.Bytes()
}

func serveRelease(t *testing.T, tag string, zipped []byte, digest string) {
	mux := http.NewServeMux()
	s := httptest.NewServer(mux)
	mux.HandleFunc("/releases", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `[{"tag_name":"another-app-v9.0"},{"tag_name":%q,"assets":[{"name":%q,"browser_download_url":%q,"digest":"sha256:%s"}]}]`,
			tag, assetName(), s.URL+"/zip", digest)
	})
	mux.HandleFunc("/zip", func(w http.ResponseWriter, r *http.Request) { w.Write(zipped) })
	was := releasesURL
	releasesURL = s.URL + "/releases"
	t.Cleanup(func() { releasesURL = was; s.Close() })
}

func TestUpdate(t *testing.T) {
	defer func(v string) { version = v }(version)
	version = "0.3.0"
	quiet := &screen{cfg: &config{}, show: func(view) {}}
	file, bundle := zipOf(t, "Raw Photos Sync.exe"), zipOf(t, "Raw Photos Sync.app/Contents/Info.plist", "Raw Photos Sync.app/Contents/MacOS/x")
	sum := func(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }
	for name, c := range map[string]struct {
		tag, digest string
		zipped      []byte
		bundle, ok  bool
	}{
		"file":      {tagPrefix + "0.10.0", sum(file), file, false, true},
		"bundle":    {tagPrefix + "0.3.1", sum(bundle), bundle, true, true},
		"same":      {tagPrefix + "0.3.0", sum(file), file, false, false},
		"older":     {tagPrefix + "0.2.9", sum(file), file, false, false},
		"bad hash":  {tagPrefix + "0.4.0", sum(bundle), file, false, false},
		"outside":   {tagPrefix + "0.4.0", sum(zipOf(t, "../x")), zipOf(t, "../x"), false, false},
		"two files": {tagPrefix + "0.4.0", sum(zipOf(t, "a", "b")), zipOf(t, "a", "b"), false, false},
	} {
		t.Run(name, func(t *testing.T) {
			app := filepath.Join(t.TempDir(), "My renamed sync")
			at := app
			if c.bundle {
				at = filepath.Join(app, "Contents", "Info.plist")
				os.MkdirAll(filepath.Dir(at), 0o755)
			}
			os.WriteFile(at, []byte("old"), 0o755)
			serveRelease(t, c.tag, c.zipped, c.digest)
			if got := update(app, quiet); got != c.ok {
				t.Fatal("updated:", got)
			}
			want := "old"
			if c.ok {
				want = "new"
			}
			if b, _ := os.ReadFile(at); string(b) != want {
				t.Fatalf("%q", b)
			}
			os.RemoveAll(app + oldSuffix)
			if n := names(t, filepath.Dir(app)); strings.Join(n, "|") != "My renamed sync" {
				t.Fatal(n)
			}
		})
	}
}

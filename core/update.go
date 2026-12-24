// This Source Code Form is subject to the terms of the Mozilla Public License, v. 2.0.
// If a copy of the MPL was not distributed with this file, You can obtain one at https://mozilla.org/MPL/2.0/.
//
// Updates from this project's releases on GitHub. The program is replaced where it is, under the
// name it has now, and the old one is put back if anything goes wrong.

package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const (
	tagPrefix = "raw-photos-sync-v"
	maxUpdate = 300 << 20
	oldSuffix = ".old"
	newSuffix = ".new"
)

var releasesURL = "https://api.github.com/repos/younes-mirzaie/homebrews-windows/releases?per_page=50"

type release struct {
	Tag        string `json:"tag_name"`
	Draft      bool   `json:"draft"`
	Prerelease bool   `json:"prerelease"`
	Assets     []struct {
		Name   string `json:"name"`
		URL    string `json:"browser_download_url"`
		Digest string `json:"digest"` // sha256:...
	} `json:"assets"`
}

func assetName() string {
	if runtime.GOOS == "darwin" {
		return "RawPhotosSync-Mac.zip"
	}
	return "RawPhotosSync-Windows.zip"
}

// newer compares versions like 0.3.0.
func newer(a, b string) bool {
	x, y := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < len(x) || i < len(y); i++ {
		var m, n int
		if i < len(x) {
			m, _ = strconv.Atoi(x[i])
		}
		if i < len(y) {
			n, _ = strconv.Atoi(y[i])
		}
		if m != n {
			return m > n
		}
	}
	return false
}

// update installs a newer release if there is one. Without internet, or when the program can't be
// replaced, it says no and the sync goes on with this version.
func update(app string, s *screen) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	b, err := download(ctx, releasesURL, 8<<20)
	if err != nil {
		return false
	}
	var all []release
	if json.Unmarshal(b, &all) != nil {
		return false
	}
	best, url, digest := version, "", ""
	for _, r := range all {
		v := strings.TrimPrefix(r.Tag, tagPrefix)
		if v == r.Tag || r.Draft || r.Prerelease || !newer(v, best) {
			continue
		}
		for _, a := range r.Assets {
			if a.Name == assetName() && strings.HasPrefix(a.Digest, "sha256:") {
				best, url, digest = v, a.URL, strings.TrimPrefix(a.Digest, "sha256:")
			}
		}
	}
	if url == "" {
		return false
	}
	s.put(view{Title: "Updating to " + best, Busy: true, Progress: -1})
	ctx, cancelDownload := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancelDownload()
	if b, err = download(ctx, url, maxUpdate); err != nil {
		return false
	}
	sum := sha256.Sum256(b)
	if hex.EncodeToString(sum[:]) != digest {
		return false
	}
	if replace(app, b) != nil {
		s.notice = "Version " + best + " is out, but this copy couldn't replace itself. Download it from GitHub."
		return false
	}
	return true
}

func download(ctx context.Context, url string, limit int64) ([]byte, error) {
	r, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, err
	}
	r.Header.Set("User-Agent", "raw-photos-sync")
	a, err := http.DefaultClient.Do(r)
	if err != nil {
		return nil, err
	}
	defer a.Body.Close()
	if a.StatusCode != http.StatusOK {
		return nil, errors.New(a.Status)
	}
	b, err := io.ReadAll(io.LimitReader(a.Body, limit+1))
	if int64(len(b)) > limit {
		return nil, errors.New("too large")
	}
	return b, err
}

// replace swaps app, a file or a bundle folder, for the one thing at the top of the zip.
func replace(app string, zipped []byte) error {
	z, err := zip.NewReader(bytes.NewReader(zipped), int64(len(zipped)))
	if err != nil {
		return err
	}
	fresh, old := app+newSuffix, app+oldSuffix
	os.RemoveAll(fresh)
	defer os.RemoveAll(fresh)
	top := ""
	for _, f := range z.File {
		first, rest, _ := strings.Cut(f.Name, "/")
		if top == "" {
			top = first
		}
		if first != top || !filepath.IsLocal(first) || rest != "" && !filepath.IsLocal(rest) {
			return errors.New("unexpected file in the update")
		}
		to := fresh
		if rest != "" {
			to = filepath.Join(fresh, filepath.FromSlash(rest))
		}
		if f.FileInfo().IsDir() {
			err = os.MkdirAll(to, 0o755)
		} else {
			err = unpack(f, to)
		}
		if err != nil {
			return err
		}
	}
	// a running program can be renamed on both systems, but not overwritten on Windows
	os.RemoveAll(old)
	if err := os.Rename(app, old); err != nil {
		return err
	}
	if err := os.Rename(fresh, app); err != nil {
		os.Rename(old, app)
		return err
	}
	return nil
}

func unpack(f *zip.File, to string) error {
	if !f.Mode().IsRegular() {
		return errors.New("unexpected file in the update")
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return err
	}
	in, err := f.Open()
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, f.Mode().Perm()|0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if e := out.Close(); err == nil {
		err = e
	}
	return err
}

// cleanUp removes the version an update left behind, once it has closed.
func cleanUp(app string) {
	if _, err := os.Lstat(app + oldSuffix); err != nil {
		return
	}
	go func() {
		for i := 0; i < 20 && os.RemoveAll(app+oldSuffix) != nil; i++ {
			time.Sleep(500 * time.Millisecond)
		}
	}()
}

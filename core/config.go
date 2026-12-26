// This Source Code Form is subject to the terms of the Mozilla Public License, v. 2.0.
// If a copy of the MPL was not distributed with this file, You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// linked is one phone whose photos come here.
type linked struct {
	Address string    `json:"address"`      // where it was last
	ID      string    `json:"id,omitempty"` // its own number, the same when it is linked again; empty when it doesn't say
	at      string    // where it says it is now, over Bluetooth
	Key     string    `json:"key"`              // from the QR code; empty in a link from before 0.12, which can only be removed
	Name    string    `json:"name,omitempty"`   // what it calls itself; empty when it doesn't say
	Called  string    `json:"called,omitempty"` // the person's own name for it
	Folder  string    `json:"folder,omitempty"` // a whole path when it was chosen; otherwise inside the photo folder, or empty for that itself
	Waits   bool      `json:"waits,omitempty"`  // it has a sync button
	Bell    bool      `json:"bell,omitempty"`   // Bluetooth can wake it (bell.go)
	Wake    bool      `json:"wake,omitempty"`   // and the person wants that, on the phone
	Copied  time.Time `json:"copied,omitzero"`  // when photos last came from it, or when it was first found to have nothing new
	New     bool      `json:"new,omitempty"`    // nothing is copied until the person has confirmed its name and folder
}

func (l linked) name() string {
	switch {
	case l.Called != "":
		return l.Called
	case l.Name != "":
		return l.Name
	}
	return "Phone"
}

// mark names a phone to the window without giving its key away.
func (l linked) mark() string {
	id := l.Key
	if id == "" {
		id = l.Address + " " + l.Name
	}
	h := sha256.Sum256([]byte(id))
	return hex.EncodeToString(h[:8])
}

// config is kept in the user's own settings folder, not next to the photos, because the keys
// open the phones' photos to whoever has them.
type config struct {
	mu         sync.Mutex // the settings can change while a sync runs
	base       string     // the photo folder in use; empty until it is chosen
	Phones     []linked   `json:"phones,omitempty"`
	Folder     string     `json:"folder,omitempty"`     // where the photos go; empty for the folder the app is in
	NoUpdates  bool       `json:"noUpdates,omitempty"`  // the person turned automatic updates off
	Background bool       `json:"background,omitempty"` // keep running and sync whenever a phone is there
	NoStartup  bool       `json:"noStartup,omitempty"`  // and don't open at login for that
	NoNotes    bool       `json:"noNotes,omitempty"`    // and don't say what was copied
}

// change makes a change and keeps it.
func (c *config) change(f func()) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	f()
	return c.save()
}

// folder is where the photos of a phone go.
func (c *config) folder(l linked) string {
	if filepath.IsAbs(l.Folder) {
		return l.Folder
	}
	return filepath.Join(c.base, l.Folder)
}

// setFolder changes where the photos of a phone go. It returns the phone that already uses that
// folder, if there is one: two phones can give different photos the same name.
func (c *config) setFolder(mark, folder string) (user string) {
	c.change(func() {
		for _, l := range c.Phones {
			if l.mark() != mark && sameFolder(c.folder(l), folder) {
				user = l.name()
				return
			}
		}
		for i := range c.Phones {
			if c.Phones[i].mark() == mark {
				c.Phones[i].Folder = folder
			}
		}
	})
	return user
}

func sameFolder(a, b string) bool {
	if strings.EqualFold(filepath.Clean(a), filepath.Clean(b)) {
		return true
	}
	x, err := os.Stat(a)
	y, err2 := os.Stat(b)
	return err == nil && err2 == nil && os.SameFile(x, y)
}

// known finds a phone among those that are kept. Linked once more, the same phone has a new key, and
// since an update it may say its whole name, like iPhone 13 instead of iPhone or nothing. Another phone
// can look the same, when it has the address now that this one had.
func (c *config) known(p *phone, address string) *linked {
	for _, same := range []func(l linked) bool{
		func(l linked) bool { return l.Key == p.key },
		func(l linked) bool { return l.ID != "" && l.ID == p.id },
		func(l linked) bool {
			return l.Address == address && strings.HasPrefix(p.name, l.Name) && (l.ID == "" || p.id == "")
		},
	} {
		if i := slices.IndexFunc(c.Phones, same); i >= 0 {
			return &c.Phones[i]
		}
	}
	return nil
}

// remember adds a phone, or updates it when it is there already. The first gets the photo folder
// itself and the others a folder of their own in it.
func (c *config) remember(p *phone) {
	c.mu.Lock()
	defer c.mu.Unlock()
	address := strings.TrimPrefix(p.base, "http://")
	if l := c.known(p, address); l != nil {
		if l.Key != p.key || l.Address != address || p.name != "" && l.Name != p.name || l.Waits != p.waits || l.Bell != p.bell || l.Wake != p.wake || p.id != "" && l.ID != p.id {
			if l.Key != p.key && (l.ID == "" || l.ID != p.id) {
				l.New = true // the person confirms that this name and folder are for this phone
			}
			l.Address, l.Key, l.Waits, l.Bell, l.Wake = address, p.key, p.waits, p.bell, p.wake
			if p.id != "" {
				l.ID = p.id
			}
			if p.name != "" {
				l.Name = p.name
			}
			c.save()
		}
		return
	}
	l := linked{ID: p.id, Address: address, Key: p.key, Name: p.name, Waits: p.waits, Bell: p.bell, Wake: p.wake, New: true}
	if len(c.Phones) > 0 {
		taken := func(folder string) bool {
			return slices.ContainsFunc(c.Phones, func(o linked) bool { return sameFolder(c.folder(o), c.folder(linked{Folder: folder})) })
		}
		name := folderName(l.name())
		l.Folder = name
		for n := 2; taken(l.Folder); n++ {
			l.Folder = fmt.Sprintf("%s %d", name, n)
		}
	}
	c.Phones = append(c.Phones, l)
	c.save()
}

// copiedFrom notes that photos came from the phone with this key.
func (c *config) copiedFrom(key string) {
	c.change(func() {
		for i := range c.Phones {
			if c.Phones[i].Key == key {
				c.Phones[i].Copied = time.Now().Round(0)
			}
		}
	})
}

// recent is the folder of the phone that photos last came from, or empty when none did yet.
func (c *config) recent() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.Phones) == 0 {
		return ""
	}
	l := slices.MaxFunc(c.Phones, func(a, b linked) int { return a.Copied.Compare(b.Copied) })
	if l.Copied.IsZero() {
		return ""
	}
	return c.folder(l)
}

func (c *config) forget(mark string) {
	c.change(func() { c.Phones = slices.DeleteFunc(c.Phones, func(l linked) bool { return l.mark() == mark }) })
}

// confirm lets the photos of a new phone be copied. Under its own name, it follows a later change
// of that on the phone.
func (c *config) confirm(mark, name string) {
	c.change(func() {
		for i := range c.Phones {
			if l := &c.Phones[i]; l.mark() == mark {
				if name == l.Name {
					name = ""
				}
				l.Called, l.New = name, false
			}
		}
	})
}

// phones are the linked ones.
func (c *config) phones() []linked {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.Phones)
}

// now are the same phones with what is known about them by now.
func (c *config) now(phones []linked) []linked {
	return slices.DeleteFunc(c.phones(), func(l linked) bool {
		return !slices.ContainsFunc(phones, func(o linked) bool { return o.Key == l.Key })
	})
}

// moved notes where a phone says it is now. The address that it had stays until the phone was found.
func (c *config) moved(key, address string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for i := range c.Phones {
		if c.Phones[i].Key == key {
			c.Phones[i].at = address
		}
	}
}

// folderName makes a phone's name fit for a folder on every system.
func folderName(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < 32 || strings.ContainsRune(`/\:*?"<>|`, r) {
			return -1
		}
		return r
	}, s)
	if s = strings.Trim(s, ". "); s == "" {
		return "Phone"
	}
	return s
}

// phoneRow is a linked phone as the settings show it.
type phoneRow struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Folder string `json:"folder"`
	Error  string `json:"error"` // why its folder could not be changed
}

// shown is what the settings show: the linked phones, whether the app updates itself, whether it syncs
// in the background, and whether it opens at login and shows notifications for that.
func (c *config) shown() (phones []phoneRow, updates, background, startup, notify bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	phones = []phoneRow{}
	for _, l := range c.Phones {
		phones = append(phones, phoneRow{ID: l.mark(), Name: l.name(), Folder: c.folder(l)})
	}
	return phones, !c.NoUpdates, c.Background, c.Background && !c.NoStartup, !c.NoNotes
}

// watching is whether to sync without being asked. Without a phone, the QR code shows instead.
func (c *config) watching() bool {
	phones := c.phones()
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.Background && len(phones) > 0
}

func configPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	// the app's first name, so that updated copies keep their phone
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

// MarshalJSON and UnmarshalJSON keep the key the way this system protects it best (key_windows.go).
func (l linked) MarshalJSON() ([]byte, error) {
	type plain linked
	l.Key = seal(l.Key)
	return json.Marshal(plain(l))
}

func (l *linked) UnmarshalJSON(b []byte) error {
	type plain linked
	if err := json.Unmarshal(b, (*plain)(l)); err != nil {
		return err
	}
	l.Key = unseal(l.Key) // empty when it can't be opened: then the phone has to be linked again
	return nil
}

// save replaces the file in one step, so that a crash in the middle leaves the one before.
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
	f, err := os.CreateTemp(filepath.Dir(path), "settings-*.new") // only this user can read it
	if err != nil {
		return err
	}
	defer os.Remove(f.Name()) // there only if something went wrong
	_, err = f.Write(b)
	if err == nil {
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

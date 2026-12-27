// This Source Code Form is subject to the terms of the Mozilla Public License, v. 2.0.
// If a copy of the MPL was not distributed with this file, You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

// No phone answers the tests by Bonjour.
func init() { announceWait = 5 * time.Millisecond }

func TestAddressesInAnAnswer(t *testing.T) {
	mine := []net.Addr{&net.IPNet{IP: net.ParseIP("2001:db8:1:2::5"), Mask: net.CIDRMask(64, 128)}, &net.IPNet{IP: net.IPv6loopback, Mask: net.CIDRMask(128, 128)}}
	answer := func(service string, ips ...string) []byte {
		m := dnsmessage.Message{Header: dnsmessage.Header{Response: true}, Answers: []dnsmessage.Resource{{
			Header: dnsmessage.ResourceHeader{Name: dnsmessage.MustNewName(service), Class: dnsmessage.ClassINET},
			Body:   &dnsmessage.PTRResource{PTR: dnsmessage.MustNewName("iPhone." + service)}}}}
		for _, ip := range ips {
			a := netip.MustParseAddr(ip)
			var body dnsmessage.ResourceBody = &dnsmessage.AAAAResource{AAAA: a.As16()}
			if a.Is4() {
				body = &dnsmessage.AResource{A: a.As4()}
			}
			m.Additionals = append(m.Additionals, dnsmessage.Resource{
				Header: dnsmessage.ResourceHeader{Name: dnsmessage.MustNewName("iPhone.local."), Class: dnsmessage.ClassINET},
				Body:   body})
		}
		b, err := m.Pack()
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	if l := addressesIn(answer(rawzyService, "10.1.2.3", "8.8.8.8", "2001:db8:1:2::9"), mine); !slices.Equal(l, []string{"10.1.2.3"}) {
		t.Error(l)
	}
	// a network with only IPv6, where a phone may also have an IPv4 address of its own making
	if l := addressesIn(answer(rawzyService, "169.254.1.2", "192.0.0.2", "fe80::9", "2001:db8:1:3::9", "::ffff:8.8.8.8", "::1", "2001:db8:1:2::9"), mine); !slices.Equal(l, []string{"2001:db8:1:2::9"}) {
		t.Error(l)
	}
	if l := addressesIn(answer("_ipp._tcp.local.", "10.1.2.3"), mine); l != nil {
		t.Error("another service", l)
	}
	if l := addressesIn([]byte("no answer"), mine); l != nil {
		t.Error(l)
	}
}

// On a network too large to look through, it also looks around where the phone was last.
func TestLooksAroundTheLastAddress(t *testing.T) {
	_, big, _ := net.ParseCIDR("10.0.0.0/8")
	big.IP = net.IPv4(10, 0, 0, 5)
	l := near(big, []linked{{Address: "10.9.8.7:8096"}, {Address: "192.168.1.2:8096"}})
	if len(l) != 253+254 || !slices.Contains(l, "10.0.0.6") || !slices.Contains(l, "10.9.8.200") || slices.Contains(l, "192.168.1.3") {
		t.Error(len(l))
	}
}

// What a phone says about its address over Bluetooth is tried, but only the key makes it the phone.
func TestAddressOverBluetooth(t *testing.T) {
	phone := newPhone(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(`{"bell":true}`)) })
	defer phone.Close()
	l := linked{Address: "127.0.0.1:1", Key: mine, Bell: true}
	s := &screen{cfg: &config{Phones: []linked{l}}, bells: bells{came: make(chan struct{}, 1)}}
	for _, bad := range []string{"8.8.8.8", "127.0.0.1", "example.com", ""} {
		s.hear("at "+bad, l.bell())
		if at := s.cfg.phones()[0].at; at != "" {
			t.Error("took", bad)
		}
	}
	s.hear("at 192.168.1.9", l.bell())
	if at := s.cfg.phones()[0].at; at != "192.168.1.9:8096" {
		t.Error(at)
	}
	s.cfg.Phones[0].at = strings.TrimPrefix(phone.URL, "http://")
	if there, _ := lastKnown(s.cfg.phones(), time.Second); len(there) != 1 || there[0].base != phone.URL {
		t.Error("not found", there)
	}
	s.cfg.Phones[0].Key = theirs
	if there, _ := lastKnown(s.cfg.phones(), time.Second); len(there) != 0 {
		t.Error("another phone passed for it")
	}
}

// The same phone linked again under another address keeps its name and folder, and isn't asked about.
func TestSamePhoneLinkedAgain(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	t.Setenv("AppData", t.TempDir())
	c := &config{Phones: []linked{{ID: "a", Address: "10.0.0.1:8096", Key: mine, Name: "iPhone 13", Called: "Mine", Folder: "x"}}}
	c.remember(&phone{base: "http://10.0.0.2:8096", key: theirs, name: "iPhone 13", id: "a"})
	if l := c.Phones; len(l) != 1 || l[0].Key != theirs || l[0].Called != "Mine" || l[0].Folder != "x" || l[0].New || l[0].Address != "10.0.0.2:8096" {
		t.Error(l)
	}
	c.remember(&phone{base: "http://10.0.0.2:8096", key: mine, name: "iPhone 13", id: "b"})
	if len(c.Phones) != 2 {
		t.Error("took another phone for it", c.Phones)
	}
}

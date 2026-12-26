// This Source Code Form is subject to the terms of the Mozilla Public License, v. 2.0.
// If a copy of the MPL was not distributed with this file, You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"net"
	"net/netip"
	"slices"
	"sync"
	"time"

	"golang.org/x/net/dns/dnsmessage"
	"golang.org/x/net/ipv4"
)

// rawzyService is what Rawzy calls itself on the network.
const rawzyService = "_rawzy._tcp.local."

// how long the answers may take
var announceWait = time.Second

// announced asks the networks this computer is on, by Bonjour, which addresses Rawzy has there. That
// finds a phone on a network of any size, but any device can answer, so hello still has to tell
// whether it is a linked phone.
func announced() (hosts []string) {
	q := dnsmessage.Message{Questions: []dnsmessage.Question{{Name: dnsmessage.MustNewName(rawzyService),
		Type: dnsmessage.TypePTR, Class: dnsmessage.ClassINET}}}
	ask, err := q.Pack()
	if err != nil {
		return nil
	}
	faces, _ := net.Interfaces()
	var lock sync.Mutex
	var all sync.WaitGroup
	for _, f := range faces {
		if f.Flags&net.FlagUp == 0 || f.Flags&net.FlagMulticast == 0 || f.Flags&net.FlagLoopback != 0 {
			continue
		}
		all.Add(1)
		go func() {
			defer all.Done()
			c, err := net.ListenPacket("udp4", ":0") // from this port, the answers come straight back
			if err != nil {
				return
			}
			defer c.Close()
			if ipv4.NewPacketConn(c).SetMulticastInterface(&f) != nil {
				return
			}
			c.SetDeadline(time.Now().Add(announceWait))
			if _, err := c.WriteTo(ask, &net.UDPAddr{IP: net.IPv4(224, 0, 0, 251), Port: 5353}); err != nil {
				return
			}
			buf := make([]byte, 9000)
			for {
				n, _, err := c.ReadFrom(buf)
				if err != nil {
					return
				}
				lock.Lock()
				for _, h := range addressesIn(buf[:n]) {
					if len(hosts) < 64 && !slices.Contains(hosts, h) {
						hosts = append(hosts, h)
					}
				}
				lock.Unlock()
			}
		}()
	}
	all.Wait()
	return hosts
}

// addressesIn takes the addresses out of an answer about Rawzy.
func addressesIn(answer []byte) (hosts []string) {
	var m dnsmessage.Message
	if m.Unpack(answer) != nil || !slices.ContainsFunc(m.Answers, func(r dnsmessage.Resource) bool {
		return r.Header.Name.String() == rawzyService
	}) {
		return nil
	}
	for _, r := range append(m.Answers, m.Additionals...) {
		if a, ok := r.Body.(*dnsmessage.AResource); ok && local(netip.AddrFrom4(a.A)) {
			hosts = append(hosts, netip.AddrFrom4(a.A).String())
		}
	}
	return hosts
}

// local is whether an address that some device gave can be one of a phone on the same network. No
// device gets this computer to knock anywhere else.
func local(a netip.Addr) bool { return a.Is4() && a.IsPrivate() }

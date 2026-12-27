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
	near, _ := net.InterfaceAddrs()
	var lock sync.Mutex
	var all sync.WaitGroup
	for _, f := range faces {
		if f.Flags&net.FlagUp == 0 || f.Flags&net.FlagMulticast == 0 || f.Flags&net.FlagLoopback != 0 {
			continue
		}
		for _, network := range []string{"udp4", "udp6"} { // some networks have only one of them
			all.Add(1)
			go func() {
				defer all.Done()
				c, err := net.ListenPacket(network, ":0") // from this port, the answers come straight back
				if err != nil {
					return
				}
				defer c.Close()
				c.SetDeadline(time.Now().Add(announceWait))
				if !askAll(c, network, &f, ask) {
					return
				}
				buf := make([]byte, 9000)
				for {
					n, _, err := c.ReadFrom(buf)
					if err != nil {
						return
					}
					lock.Lock()
					for _, h := range addressesIn(buf[:n], near) {
						if len(hosts) < 64 && !slices.Contains(hosts, h) {
							hosts = append(hosts, h)
						}
					}
					lock.Unlock()
				}
			}()
		}
	}
	all.Wait()
	return hosts
}

// askAll sends a question to everything that knows Bonjour on one network.
func askAll(c net.PacketConn, network string, f *net.Interface, ask []byte) bool {
	to := &net.UDPAddr{IP: net.ParseIP("ff02::fb"), Port: 5353, Zone: f.Name}
	if network == "udp4" {
		to = &net.UDPAddr{IP: net.IPv4(224, 0, 0, 251), Port: 5353}
		if ipv4.NewPacketConn(c).SetMulticastInterface(f) != nil {
			return false
		}
	}
	_, err := c.WriteTo(ask, to)
	return err == nil
}

// addressesIn takes the addresses out of an answer about Rawzy, for a computer that has the addresses
// mine. The IPv6 ones only count without an IPv4 one, because a phone changes them often.
func addressesIn(answer []byte, mine []net.Addr) (hosts []string) {
	var m dnsmessage.Message
	if m.Unpack(answer) != nil || !slices.ContainsFunc(m.Answers, func(r dnsmessage.Resource) bool {
		return r.Header.Name.String() == rawzyService
	}) {
		return nil
	}
	var six []string
	for _, r := range append(m.Answers, m.Additionals...) {
		switch b := r.Body.(type) {
		case *dnsmessage.AResource:
			if a := netip.AddrFrom4(b.A); local(a, mine) {
				hosts = append(hosts, a.String())
			}
		case *dnsmessage.AAAAResource:
			if a := netip.AddrFrom16(b.AAAA); local(a, mine) {
				six = append(six, a.String())
			}
		}
	}
	if len(hosts) == 0 {
		return six
	}
	return hosts
}

// local is whether an address that some device gave can be one of a phone on the same network as this
// computer, which has the addresses mine. No device gets this computer to knock anywhere else. IPv6 has
// no private addresses to go by in every network, but there the first half is the network.
func local(a netip.Addr, mine []net.Addr) bool {
	if a.Is4() {
		return a.IsPrivate()
	}
	return a.Is6() && !a.Is4In6() && slices.ContainsFunc(mine, func(m net.Addr) bool {
		n, ok := m.(*net.IPNet)
		if !ok || n.IP.To4() != nil || !n.IP.IsGlobalUnicast() {
			return false
		}
		ip, _ := netip.AddrFromSlice(n.IP)
		return netip.PrefixFrom(ip, 64).Contains(a)
	})
}

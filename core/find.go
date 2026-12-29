// This Source Code Form is subject to the terms of the Mozilla Public License, v. 2.0.
// If a copy of the MPL was not distributed with this file, You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net"
	"slices"
	"strings"
	"sync"
	"time"
)

var errOther = errors.New("no Rawzy there")

// hello asks whether Rawzy answers at base and whether it is the linked phone. Only a phone that
// knows the key can answer, and the key itself isn't sent.
func hello(ctx context.Context, base, key string) (*phone, error) {
	p := &phone{base: base, key: key}
	a, err := p.do(ctx, "GET", "/api/hello", "")
	if errors.Is(err, errPair) {
		return &phone{base: base}, nil
	}
	if err != nil {
		return nil, err
	}
	defer a.Body.Close()
	var answer struct {
		ID, Name     string
		Direct, Wait bool
		Bell, Wake   bool
		Next         bool
	}
	if json.NewDecoder(io.LimitReader(a.Body, 4096)).Decode(&answer) != nil {
		return nil, errOther
	}
	p.id, p.name, p.known, p.direct, p.waits, p.bell, p.wake, p.picks = answer.ID, answer.Name, true, answer.Direct, answer.Wait, answer.Bell, answer.Wake, answer.Next
	return p, nil
}

// lastKnown asks all the phones at once at their last addresses, and where they say they are now. It returns those that answer, in
// order, and the others.
func lastKnown(phones []linked, wait time.Duration) (there []*phone, missing []linked) {
	ctx, cancel := context.WithTimeout(context.Background(), wait)
	defer cancel()
	found := make([]*phone, len(phones))
	var all sync.WaitGroup
	var lock sync.Mutex
	for i, l := range phones {
		addresses := []string{l.Address}
		if l.at != "" && l.at != l.Address {
			addresses = append(addresses, l.at)
		}
		// as soon as it answers at one, the other is only a wait
		one, enough := context.WithCancel(ctx)
		defer enough()
		for _, address := range addresses {
			all.Add(1)
			go func() {
				defer all.Done()
				if p, err := hello(one, "http://"+address, l.Key); err == nil && p.known {
					lock.Lock()
					found[i] = p
					lock.Unlock()
					enough()
				}
			}()
		}
	}
	all.Wait()
	for i, p := range found {
		if p != nil {
			there = append(there, p)
		} else {
			missing = append(missing, phones[i])
		}
	}
	return there, missing
}

// find looks for the linked phones, at their last addresses and then on the local network. When none is
// there, it says whether a phone was that isn't linked.
func find(phones []linked) (there []*phone, stranger bool) {
	there, missing := lastKnown(phones, 5*time.Second)
	if len(missing) == 0 {
		return there, false
	}
	hosts := places(missing)
	// a phone saving power can miss the first knock
	for _, wait := range []time.Duration{time.Second, 2 * time.Second} {
		for _, p := range scan(hosts, defaultPort, keys(missing), wait) {
			if p.known {
				there = append(there, p)
			} else {
				stranger = true
			}
		}
		if len(there) > 0 || stranger {
			break
		}
	}
	return there, stranger && len(there) == 0
}

func keys(phones []linked) (l []string) {
	for _, p := range phones {
		l = append(l, p.Key)
	}
	return l
}

// helloAny is hello for whichever of the keys the phone knows.
func helloAny(ctx context.Context, base string, keys []string) (p *phone, err error) {
	for _, t := range keys {
		if p, err = hello(ctx, base, t); err != nil || p.known {
			break
		}
	}
	return p, err
}

// scan says hello to every host at once and stops early when a phone for each key answered.
func scan(hosts []string, port string, keys []string, wait time.Duration) (found []*phone) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	next := make(chan string)
	known := map[string]bool{} // a phone can answer at two addresses
	var lock sync.Mutex
	var all sync.WaitGroup
	for i := 0; i < 512; i++ {
		all.Add(1)
		go func() {
			defer all.Done()
			for host := range next {
				at := net.JoinHostPort(host, port)
				c, err := (&net.Dialer{Timeout: wait}).DialContext(ctx, "tcp", at)
				if err != nil {
					continue
				}
				c.Close()
				ask, done := context.WithTimeout(ctx, 5*time.Second)
				p, err := helloAny(ask, "http://"+at, keys)
				done()
				if err != nil {
					continue
				}
				lock.Lock()
				if !p.known || !known[p.key] {
					found = append(found, p)
				}
				if p.known {
					if known[p.key] = true; len(known) == len(keys) {
						cancel()
					}
				}
				lock.Unlock()
			}
		}()
	}
feed:
	for _, h := range hosts {
		select {
		case next <- h:
		case <-ctx.Done():
			break feed
		}
	}
	close(next)
	all.Wait()
	return found
}

// offline is whether this computer has no address on a local network. A test can say otherwise.
var offline = func() bool {
	faces, err := net.Interfaces()
	if err != nil {
		return false
	}
	return !slices.ContainsFunc(faces, func(f net.Interface) bool {
		if !isLocal(f.Name, f.Flags) {
			return false
		}
		addrs, err := f.Addrs()
		return err != nil || slices.ContainsFunc(addrs, func(a net.Addr) bool {
			n, ok := a.(*net.IPNet)
			return ok && n.IP.IsGlobalUnicast() // not one it made up
		})
	})
}

// isLocal is whether a phone can be at the other side: not in a VPN, nor in the networks that Windows
// makes for its own virtual machines.
func isLocal(name string, flags net.Flags) bool {
	return flags&net.FlagUp != 0 && flags&(net.FlagLoopback|net.FlagPointToPoint) == 0 &&
		!strings.HasPrefix(name, "vEthernet (WSL") && !strings.HasPrefix(name, "vEthernet (Default Switch")
}

// neighbors lists the other addresses on the networks this computer is on.
func neighbors() []string { return neighborsOf(nil) }

// places are where the missing phones can be: where Rawzy answers to its name, and then all around.
func places(missing []linked) (hosts []string) {
	hosts = announced()
	for _, h := range neighborsOf(missing) {
		if !slices.Contains(hosts, h) {
			hosts = append(hosts, h)
		}
	}
	return hosts
}

func neighborsOf(phones []linked) (hosts []string) {
	faces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	seen := map[string]bool{}
	for _, f := range faces {
		if f.Flags&net.FlagUp == 0 || f.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := f.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			n, ok := a.(*net.IPNet)
			if !ok || n.IP.To4() == nil || !n.IP.IsPrivate() {
				continue
			}
			for _, h := range near(n, phones) {
				if !seen[h] {
					seen[h] = true
					hosts = append(hosts, h)
				}
			}
		}
	}
	return hosts
}

// near is around this computer, and in a large network also around where the phones were last.
func near(n *net.IPNet, phones []linked) []string {
	hosts := around(n)
	if ones, _ := n.Mask.Size(); ones >= 22 {
		return hosts
	}
	for _, l := range phones {
		host, _, _ := net.SplitHostPort(l.Address)
		if ip := net.ParseIP(host).To4(); ip != nil && n.Contains(ip) {
			hosts = append(append(hosts, ip.String()), around(&net.IPNet{IP: ip, Mask: net.CIDRMask(24, 32)})...)
		}
	}
	return hosts
}

// around lists a network's hosts except the computer itself. Of a network larger than 1022 hosts it
// takes the 254 nearest: knocking on all of a big one would take long and look like an attack.
func around(n *net.IPNet) (hosts []string) {
	ones, _ := n.Mask.Size()
	if ones < 22 {
		ones = 24
	}
	me := binary.BigEndian.Uint32(n.IP.To4())
	mask := ^uint32(0) << (32 - ones)
	for h := me&mask + 1; h < me|^mask; h++ {
		if h != me {
			b := make(net.IP, 4)
			binary.BigEndian.PutUint32(b, h)
			hosts = append(hosts, b.String())
		}
	}
	return hosts
}

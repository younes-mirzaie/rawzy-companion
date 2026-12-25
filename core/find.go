// This Source Code Form is subject to the terms of the Mozilla Public License, v. 2.0.
// If a copy of the MPL was not distributed with this file, You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"sync"
	"time"
)

var (
	errOther = errors.New("no Rawzy there")
	errMany  = errors.New("there is more than one phone with Rawzy on this network")
)

// hello asks whether Rawzy answers at base and whether it is the paired phone. The token itself
// isn't sent: the phone proves that it knows it, so another device at the old address learns nothing.
func hello(ctx context.Context, base, token string) (*phone, error) {
	key := sha256.Sum256([]byte(token))
	who := sha256.Sum256(key[:])
	n := make([]byte, 16)
	if _, err := rand.Read(n); err != nil {
		return nil, err
	}
	nonce := hex.EncodeToString(n)
	r, err := http.NewRequestWithContext(ctx, "GET", base+"/api/hello?who="+hex.EncodeToString(who[:8])+"&nonce="+nonce, nil)
	if err != nil {
		return nil, err
	}
	a, err := client.Do(r)
	if err != nil {
		return nil, errUnreachable
	}
	defer a.Body.Close()
	var answer struct {
		App, Proof string
		Code       *bool // false on a phone without a typed code; older ones don't say
	}
	if a.StatusCode == http.StatusUnauthorized {
		return nil, errors.New("that phone needs a newer Rawzy. Update it in Unesbrews")
	}
	// the phone app's first name stays its name here, for older versions of either side
	if a.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(a.Body, 4096)).Decode(&answer) != nil || answer.App != "Raw Photos" {
		return nil, errOther
	}
	noCode := answer.Code != nil && !*answer.Code
	mac := hmac.New(sha256.New, key[:])
	mac.Write([]byte(nonce))
	proof, _ := hex.DecodeString(answer.Proof)
	if token == "" || !hmac.Equal(proof, mac.Sum(nil)) {
		return &phone{base: base, noCode: noCode}, nil
	}
	return &phone{base: base, token: token, known: true, noCode: noCode}, nil
}

// lastKnown is the linked phone if it still answers at its last address.
func lastKnown(cfg *config, wait time.Duration) *phone {
	if cfg.Token == "" || cfg.Address == "" {
		return nil
	}
	base, err := baseURL(cfg.Address)
	if err != nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), wait)
	defer cancel()
	if p, err := hello(ctx, base, cfg.Token); err == nil && p.known {
		return p
	}
	return nil
}

// find returns the phone at a typed address; without one, the paired phone wherever it is on the
// local network; without that, the only unpaired one. Nil when there is none.
func find(typed string, cfg *config) (*phone, error) {
	if typed != "" {
		base, err := baseURL(typed)
		if err != nil {
			return nil, err
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		p, err := hello(ctx, base, cfg.Token)
		if errors.Is(err, errOther) {
			err = errors.New("the answer didn't come from Rawzy. Check the address")
		}
		return p, err
	}
	if p := lastKnown(cfg, 5*time.Second); p != nil {
		return p, nil
	}
	hosts := neighbors()
	// a phone saving power can miss the first knock
	for _, wait := range []time.Duration{time.Second, 2 * time.Second} {
		strangers := map[string]*phone{}
		for _, p := range scan(hosts, defaultPort, cfg.Token, wait) {
			if p.known {
				return p, nil
			}
			strangers[p.base] = p
		}
		if len(strangers) > 1 {
			return nil, errMany
		}
		for _, p := range strangers {
			return p, nil
		}
	}
	return nil, nil
}

// scan says hello to every host at once and stops early when the paired phone answers.
func scan(hosts []string, port, token string, wait time.Duration) (found []*phone) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	next := make(chan string)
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
				p, err := hello(ask, "http://"+at, token)
				done()
				if err != nil {
					continue
				}
				lock.Lock()
				found = append(found, p)
				lock.Unlock()
				if p.known {
					cancel()
				}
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

// neighbors lists the other addresses on the networks this computer is on.
func neighbors() (hosts []string) {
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
			for _, h := range around(n) {
				if !seen[h] {
					seen[h] = true
					hosts = append(hosts, h)
				}
			}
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

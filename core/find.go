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
	"slices"
	"sync"
	"time"
)

var (
	errOther = errors.New("no Rawzy there")
	errMany  = errors.New("there is more than one phone with Rawzy on this network")
)

// who is a short mark of a token's hash. Phones find the token by it, and it doesn't tell the token.
func who(token string) string {
	key := sha256.Sum256([]byte(token))
	h := sha256.Sum256(key[:])
	return hex.EncodeToString(h[:8])
}

// hello asks whether Rawzy answers at base and whether it is the paired phone. The token itself
// isn't sent: the phone proves that it knows it, so another device at the old address learns nothing.
func hello(ctx context.Context, base, token string) (*phone, error) {
	n := make([]byte, 16)
	if _, err := rand.Read(n); err != nil {
		return nil, err
	}
	nonce := hex.EncodeToString(n)
	r, err := http.NewRequestWithContext(ctx, "GET", base+"/api/hello?who="+who(token)+"&nonce="+nonce, nil)
	if err != nil {
		return nil, err
	}
	a, err := client.Do(r)
	if err != nil {
		return nil, errUnreachable
	}
	defer a.Body.Close()
	var answer struct {
		App, Proof, Name string
		Code             *bool // false on a phone without a typed code; older ones don't say
		Direct, Wait     bool
	}
	if a.StatusCode == http.StatusUnauthorized {
		return nil, errors.New("that phone needs a newer Rawzy. Update it in Unesbrews")
	}
	// the phone app's first name stays its name here, for older versions of either side
	if a.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(a.Body, 4096)).Decode(&answer) != nil || answer.App != "Raw Photos" {
		return nil, errOther
	}
	noCode := answer.Code != nil && !*answer.Code
	key := sha256.Sum256([]byte(token))
	mac := hmac.New(sha256.New, key[:])
	mac.Write([]byte(nonce))
	proof, _ := hex.DecodeString(answer.Proof)
	if token == "" || !hmac.Equal(proof, mac.Sum(nil)) {
		return &phone{base: base, noCode: noCode}, nil
	}
	return &phone{base: base, token: token, name: answer.Name, known: true, noCode: noCode, direct: answer.Direct, waits: answer.Wait}, nil
}

// lastKnown asks all the phones at once at their last addresses. It returns those that answer, in
// order, and the others.
func lastKnown(phones []linked, wait time.Duration) (there []*phone, missing []linked) {
	ctx, cancel := context.WithTimeout(context.Background(), wait)
	defer cancel()
	found := make([]*phone, len(phones))
	var all sync.WaitGroup
	for i, l := range phones {
		all.Add(1)
		go func() {
			defer all.Done()
			if base, err := baseURL(l.Address); err == nil {
				if p, err := hello(ctx, base, l.Token); err == nil && p.known {
					found[i] = p
				}
			}
		}()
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

// find looks for the linked phones, at a typed address too when there is one, and otherwise on the
// whole local network. When none is there it returns the only unlinked phone, if that is all it saw.
func find(typed string, phones []linked) (there []*phone, stranger *phone, err error) {
	if typed != "" {
		base, err := baseURL(typed)
		if err != nil {
			return nil, nil, err
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		p, err := helloAny(ctx, base, tokens(phones))
		if errors.Is(err, errOther) {
			err = errors.New("the answer didn't come from Rawzy. Check the address")
		}
		if err != nil {
			return nil, nil, err
		}
		if !p.known {
			return nil, p, nil
		}
		there, _ = lastKnown(slices.DeleteFunc(slices.Clone(phones), func(l linked) bool { return l.Token == p.token }), 5*time.Second)
		return append(there, p), nil, nil
	}
	there, missing := lastKnown(phones, 5*time.Second)
	if len(missing) == 0 {
		return there, nil, nil
	}
	hosts := neighbors()
	strangers := map[string]*phone{}
	// a phone saving power can miss the first knock
	for _, wait := range []time.Duration{time.Second, 2 * time.Second} {
		for _, p := range scan(hosts, defaultPort, tokens(missing), wait) {
			if p.known {
				there = append(there, p)
			} else {
				strangers[p.base] = p
			}
		}
		if len(there) > 0 {
			return there, nil, nil
		}
		if len(strangers) > 1 {
			return nil, nil, errMany
		}
		for _, p := range strangers {
			return nil, p, nil
		}
	}
	return nil, nil, nil
}

func tokens(phones []linked) (l []string) {
	for _, p := range phones {
		l = append(l, p.Token)
	}
	return l
}

// helloAny is hello for whichever of the tokens the phone knows.
func helloAny(ctx context.Context, base string, tokens []string) (p *phone, err error) {
	for _, t := range tokens {
		if p, err = hello(ctx, base, t); err != nil || p.known {
			break
		}
	}
	return p, err
}

// scan says hello to every host at once and stops early when a phone for each token answered.
func scan(hosts []string, port string, tokens []string, wait time.Duration) (found []*phone) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	next := make(chan string)
	left := len(tokens)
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
				p, err := helloAny(ask, "http://"+at, tokens)
				done()
				if err != nil {
					continue
				}
				lock.Lock()
				found = append(found, p)
				if p.known {
					if left--; left == 0 {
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

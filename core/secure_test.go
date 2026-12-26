// This Source Code Form is subject to the terms of the Mozilla Public License, v. 2.0.
// If a copy of the MPL was not distributed with this file, You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/flynn/noise"
)

var mine, theirs = strings.Repeat("01", keySize), strings.Repeat("02", keySize)

// phoneDoor is a phone's side of the encryption: it takes connections from computers with its key.
type phoneDoor struct {
	net.Listener
	key  string
	open chan net.Conn
	quit chan struct{}
	once sync.Once
}

func newDoor(l net.Listener, key string) *phoneDoor {
	d := &phoneDoor{Listener: l, key: key, open: make(chan net.Conn), quit: make(chan struct{})}
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				s, err := d.greet(c)
				if err != nil {
					c.Write([]byte{0, 0})
					c.Close()
					return
				}
				select {
				case d.open <- s:
				case <-d.quit:
					c.Close()
				}
			}()
		}
	}()
	return d
}

func (d *phoneDoor) greet(c net.Conn) (net.Conn, error) {
	psk, _ := hex.DecodeString(d.key)
	h, err := noise.NewHandshakeState(noise.Config{CipherSuite: suite, Pattern: noise.HandshakeNN,
		Prologue: []byte(protocol), PresharedKey: psk, PresharedKeyPlacement: 0})
	if err != nil {
		return nil, err
	}
	s := &secureConn{Conn: c}
	hi, err := s.message()
	if err != nil {
		return nil, err
	}
	if _, _, _, err := h.ReadMessage(nil, hi); err != nil {
		return nil, err
	}
	answer, in, out, err := h.WriteMessage(make([]byte, 2), nil)
	if err != nil {
		return nil, err
	}
	s.receive, s.send = in, out
	binary.BigEndian.PutUint16(answer, uint16(len(answer)-2))
	_, err = c.Write(answer)
	return s, err
}

func (d *phoneDoor) Accept() (net.Conn, error) {
	select {
	case c := <-d.open:
		return c, nil
	case <-d.quit:
		return nil, net.ErrClosed
	}
}

func (d *phoneDoor) Close() error {
	d.once.Do(func() { close(d.quit) })
	return d.Listener.Close()
}

// newPhone answers like a phone that is linked with the key "mine".
func newPhone(f http.HandlerFunc) *httptest.Server {
	s := httptest.NewUnstartedServer(f)
	s.Listener = newDoor(s.Listener, mine)
	s.Start()
	return s
}

func TestEncrypted(t *testing.T) {
	content := bytes.Repeat([]byte("secret photo "), 20000)
	s := newPhone(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		w.Write(append(b, content...))
	})
	defer s.Close()
	// someone on the same network, who sees and can change what goes by
	var lock sync.Mutex
	var seen bytes.Buffer
	change := false
	middle, _ := net.Listen("tcp", "127.0.0.1:0")
	defer middle.Close()
	go func() {
		for {
			c, err := middle.Accept()
			if err != nil {
				return
			}
			p, err := net.Dial("tcp", strings.TrimPrefix(s.URL, "http://"))
			if err != nil {
				return
			}
			pass := func(to, from net.Conn, answers bool) {
				defer to.Close()
				defer from.Close()
				b := make([]byte, 1<<16)
				for total := 0; ; {
					n, err := from.Read(b)
					if err != nil {
						return
					}
					lock.Lock()
					seen.Write(b[:n])
					if total += n; change && answers && total > 1000 {
						b[n-1] ^= 1
					}
					lock.Unlock()
					to.Write(b[:n])
				}
			}
			go pass(p, c, false)
			go pass(c, p, true)
		}
	}()
	p := &phone{base: "http://" + middle.Addr().String(), key: mine}
	ask := func() ([]byte, error) {
		a, err := p.do(context.Background(), "POST", "/raw/1", "hello there")
		if err != nil {
			return nil, err
		}
		defer a.Body.Close()
		return io.ReadAll(a.Body)
	}
	if b, err := ask(); err != nil || !bytes.Equal(b, append([]byte("hello there"), content...)) {
		t.Fatal(len(b), err)
	}
	lock.Lock()
	// long enough not to turn up by chance in what is encrypted
	for _, word := range []string{"secret photo", "HTTP/1.1", "/raw/1", "hello there", "X-Device", mine} {
		if bytes.Contains(seen.Bytes(), []byte(word)) {
			t.Error("readable on the network:", word)
		}
	}
	change = true
	lock.Unlock()
	if _, err := ask(); err == nil {
		t.Fatal("took a changed answer")
	}
}

func TestOnlyWithTheKey(t *testing.T) {
	asked := false
	s := newPhone(func(http.ResponseWriter, *http.Request) { asked = true })
	defer s.Close()
	if p, err := hello(context.Background(), s.URL, theirs); err != nil || p.known {
		t.Fatal(p, err)
	}
	for _, key := range []string{theirs, "", "mine", mine[2:]} {
		if _, err := (&phone{base: s.URL, key: key}).list(); !errors.Is(err, errPair) || asked {
			t.Fatal(key, err)
		}
	}
	// something without encryption, such as an older Rawzy, gets nothing and isn't believed
	var got []byte
	old, _ := net.Listen("tcp", "127.0.0.1:0")
	defer old.Close()
	go func() {
		c, _ := old.Accept()
		got = make([]byte, 50)
		io.ReadFull(c, got)
		fmt.Fprint(c, "HTTP/1.1 200 OK\r\nContent-Length: 2\r\n\r\n[]"+strings.Repeat(" ", 20000))
		c.Close()
	}()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if p, err := hello(ctx, "http://"+old.Addr().String(), mine); !errors.Is(err, errOther) || bytes.Contains(got, []byte("HTTP")) {
		t.Fatal(p, err, string(got))
	}
}

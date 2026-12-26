// This Source Code Form is subject to the terms of the Mozilla Public License, v. 2.0.
// If a copy of the MPL was not distributed with this file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Everything between this computer and a phone is encrypted. The QR code gives both a secret key, new
// for each phone, and each connection starts with a handshake of the Noise protocol
// (https://noiseprotocol.org, Noise_NNpsk0_25519_AESGCM_SHA256) that works only when both know it.
// It makes new keys every time, so a link key that leaks later doesn't open what was copied before.
// Plain HTTP goes through the connection after that. There is no unencrypted way, for any phone.
//
// On the wire, each message has its length in front, in two bytes. A phone that doesn't know the key
// answers with the length zero and closes.

package main

import (
	"context"
	"encoding/binary"
	"encoding/hex"
	"io"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/flynn/noise"
)

const (
	keySize = 32
	// both sides mix this into the handshake, so that a later version can't be mistaken for this one
	protocol   = "Rawzy 1"
	maxMessage = 65535
	tagSize    = 16
)

var suite = noise.NewCipherSuite(noise.DH25519, noise.CipherAESGCM, noise.HashSHA256)

// clients has one for each key, because each keeps connections open that only that key's phone gets.
var clients sync.Map

// clientFor gives the way to talk to the phone with this key. No proxies: the phone is on the same
// network. Each request brings its own time limit.
func clientFor(key string) *http.Client {
	if c, ok := clients.Load(key); ok {
		return c.(*http.Client)
	}
	c, _ := clients.LoadOrStore(key, &http.Client{Transport: &http.Transport{
		IdleConnTimeout: 90 * time.Second,
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			c, err := (&net.Dialer{Timeout: 6 * time.Second}).DialContext(ctx, network, address)
			if err != nil {
				return nil, err
			}
			stop := context.AfterFunc(ctx, func() { c.Close() })
			defer stop()
			s, err := secure(c, key)
			if err != nil {
				c.Close()
				return nil, err
			}
			return s, nil
		},
	}})
	return c.(*http.Client)
}

// secureConn encrypts what is written and decrypts what is read.
type secureConn struct {
	net.Conn
	send, receive *noise.CipherState
	in, out       []byte // the last message, encrypted
	left          []byte // what wasn't read of it yet
}

// secure does the handshake.
func secure(c net.Conn, key string) (net.Conn, error) {
	psk, err := hex.DecodeString(key)
	if err != nil || len(psk) != keySize {
		return nil, errPair
	}
	h, err := noise.NewHandshakeState(noise.Config{CipherSuite: suite, Pattern: noise.HandshakeNN, Initiator: true,
		Prologue: []byte(protocol), PresharedKey: psk, PresharedKeyPlacement: 0})
	if err != nil {
		return nil, err
	}
	hi, _, _, err := h.WriteMessage(make([]byte, 2), nil)
	if err != nil {
		return nil, err
	}
	binary.BigEndian.PutUint16(hi, uint16(len(hi)-2))
	c.SetDeadline(time.Now().Add(6 * time.Second))
	if _, err := c.Write(hi); err != nil {
		return nil, err
	}
	s := &secureConn{Conn: c}
	answer, err := s.message()
	if err != nil {
		return nil, err
	}
	if len(answer) == 0 {
		return nil, errPair
	}
	if _, s.send, s.receive, err = h.ReadMessage(nil, answer); err != nil {
		return nil, errOther
	}
	return s, c.SetDeadline(time.Time{})
}

// message reads the next one as it came.
func (s *secureConn) message() ([]byte, error) {
	var head [2]byte
	if _, err := io.ReadFull(s.Conn, head[:]); err != nil {
		return nil, err
	}
	if s.in == nil {
		s.in = make([]byte, maxMessage)
	}
	m := s.in[:binary.BigEndian.Uint16(head[:])]
	if _, err := io.ReadFull(s.Conn, m); err != nil {
		return nil, io.ErrUnexpectedEOF
	}
	return m, nil
}

func (s *secureConn) Read(b []byte) (int, error) {
	for len(s.left) == 0 {
		m, err := s.message()
		if err != nil {
			return 0, err
		}
		if s.left, err = s.receive.Decrypt(m[:0], nil, m); err != nil {
			s.Close() // someone changed it on the way
			return 0, err
		}
	}
	n := copy(b, s.left)
	s.left = s.left[n:]
	return n, nil
}

func (s *secureConn) Write(b []byte) (n int, err error) {
	for len(b) > 0 {
		part := b[:min(len(b), maxMessage-tagSize)]
		if s.out, err = s.send.Encrypt(append(s.out[:0], 0, 0), nil, part); err != nil {
			return n, err
		}
		binary.BigEndian.PutUint16(s.out, uint16(len(s.out)-2))
		if _, err = s.Conn.Write(s.out); err != nil {
			return n, err
		}
		n += len(part)
		b = b[len(part):]
	}
	return n, nil
}

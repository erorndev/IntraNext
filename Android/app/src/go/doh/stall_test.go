// Copyright 2026 Jigsaw Operations LLC
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     https://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package doh

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/http"
	"testing"
	"time"
)

type echoResolver struct{ Resolver }

func (echoResolver) Query(_ context.Context, q []byte) ([]byte, error) { return q, nil }

func TestAcceptHandlesPartialReads(t *testing.T) {
	client, server := net.Pipe()
	defer client.Close()
	go Accept(echoResolver{}, server)
	client.SetDeadline(time.Now().Add(time.Second))
	for _, part := range [][]byte{{0}, {4}, {1, 2}, {3, 4}} {
		if _, err := client.Write(part); err != nil {
			t.Fatal(err)
		}
	}
	resp := make([]byte, 6)
	if _, err := io.ReadFull(client, resp); err != nil {
		t.Fatal(err)
	}
	if binary.BigEndian.Uint32(resp[2:]) != 0x01020304 {
		t.Errorf("unexpected response %v", resp)
	}
}

type roundTripper func(*http.Request) (*http.Response, error)

func (f roundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type fakeBody struct {
	read   func() error
	closed bool
}

func (b *fakeBody) Read([]byte) (int, error) { return 0, b.read() }
func (b *fakeBody) Close() error             { b.closed = true; return nil }

func queryWithBody(t *testing.T, body func(*http.Request) *fakeBody) *fakeBody {
	r, err := NewResolver("https://dns.example/dns-query", []string{"192.0.2.1"}, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	res := r.(*resolver)
	if res.client.Timeout == 0 {
		t.Error("client has no overall timeout")
	}
	res.client.Timeout = 100 * time.Millisecond
	var b *fakeBody
	res.client.Transport = roundTripper(func(req *http.Request) (*http.Response, error) {
		b = body(req)
		return &http.Response{StatusCode: http.StatusOK, Body: b, Request: req}, nil
	})
	done := make(chan struct{})
	go func() {
		defer close(done)
		r.Query(context.Background(), make([]byte, 12))
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("query hung while reading the body")
	}
	return b
}

func TestStalledBodyTimesOut(t *testing.T) {
	queryWithBody(t, func(req *http.Request) *fakeBody {
		return &fakeBody{read: func() error { <-req.Context().Done(); return req.Context().Err() }}
	})
}

func TestBodyClosedOnReadError(t *testing.T) {
	b := queryWithBody(t, func(*http.Request) *fakeBody {
		return &fakeBody{read: func() error { return errors.New("broken") }}
	})
	if !b.closed {
		t.Error("body not closed")
	}
}

type countingListener struct{ calls int }

func (l *countingListener) OnQuery(string) Token       { l.calls++; return nil }
func (l *countingListener) OnResponse(Token, *Summary) { l.calls++ }

func TestWarmupSendsQueryWithoutReporting(t *testing.T) {
	listener := &countingListener{}
	r, err := NewResolver("https://dns.example/dns-query", []string{"192.0.2.1"}, nil, nil, listener)
	if err != nil {
		t.Fatal(err)
	}
	sent := 0
	r.(*resolver).client.Transport = roundTripper(func(req *http.Request) (*http.Response, error) {
		sent++
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(make([]byte, 12))), Request: req}, nil
	})
	if err := Warmup(context.Background(), r, make([]byte, 12)); err != nil {
		t.Fatal(err)
	}
	if sent != 1 || listener.calls != 0 {
		t.Errorf("sent %d, reported %d", sent, listener.calls)
	}
}

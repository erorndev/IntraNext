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
	"errors"
	"io"
	"net/http"
	"testing"

	"golang.org/x/net/dns/dnsmessage"
)

func testResolver(t *testing.T, transport roundTripper) Resolver {
	r, err := NewResolver("https://dns.example/dns-query", []string{"192.0.2.1"}, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	r.(*resolver).client.Transport = transport
	return r
}

func answering(sent *int) roundTripper {
	return func(req *http.Request) (*http.Response, error) {
		*sent++
		var msg dnsmessage.Message
		body, _ := io.ReadAll(req.Body)
		if err := msg.Unpack(body); err != nil {
			return nil, err
		}
		msg.Response = true
		msg.Additionals = nil
		msg.Answers = []dnsmessage.Resource{{
			Header: dnsmessage.ResourceHeader{Name: msg.Questions[0].Name, Class: dnsmessage.ClassINET, TTL: 60},
			Body:   &dnsmessage.AResource{A: [4]byte{192, 0, 2, 7}},
		}}
		packed, err := msg.Pack()
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(packed)), Request: req}, err
	}
}

func testQuery(t *testing.T, id uint16) []byte {
	msg := dnsmessage.Message{
		Header:    dnsmessage.Header{ID: id},
		Questions: []dnsmessage.Question{{Name: dnsmessage.MustNewName("example.com."), Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET}},
	}
	q, err := msg.Pack()
	if err != nil {
		t.Fatal(err)
	}
	return q
}

func TestRepeatQueryIsCached(t *testing.T) {
	sent := 0
	r := testResolver(t, answering(&sent))
	for _, id := range []uint16{1, 2} {
		resp, err := r.Query(context.Background(), testQuery(t, id))
		var msg dnsmessage.Message
		if err != nil || msg.Unpack(resp) != nil || msg.ID != id || len(msg.Answers) != 1 {
			t.Fatalf("query %d: %v %v", id, err, msg)
		}
	}
	if sent != 1 {
		t.Errorf("sent %d requests", sent)
	}
}

func TestFallbackUsedWhenPrimaryFails(t *testing.T) {
	sent := 0
	primary := testResolver(t, func(*http.Request) (*http.Response, error) { return nil, errors.New("down") })
	r := WithFallback(primary, testResolver(t, answering(&sent)))
	if _, err := r.Query(context.Background(), testQuery(t, 1)); err != nil || sent != 1 {
		t.Errorf("err %v, sent %d", err, sent)
	}
}

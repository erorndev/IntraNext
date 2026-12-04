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

package intra

import (
	"context"
	"net"
	"net/netip"
	"sync/atomic"
	"testing"
	"time"

	"localhost/Intra/Android/app/src/go/doh"

	"golang.getoutline.org/sdk/network"
)

type gatedResolver struct {
	doh.Resolver
	gate chan struct{}
}

func (r gatedResolver) Query(_ context.Context, q []byte) ([]byte, error) {
	<-r.gate
	return []byte{q[0]}, nil
}

type chanReceiver struct {
	network.PacketResponseReceiver
	got    chan byte
	closed atomic.Int32
}

func (r *chanReceiver) WriteFrom(p []byte, _ net.Addr) (int, error) {
	r.got <- p[0]
	return len(p), nil
}

func (r *chanReceiver) Close() error { r.closed.Add(1); return nil }

type nopSender struct{ network.PacketRequestSender }

func (nopSender) Close() error { return nil }

func TestDNSQueryDoesNotBlockSender(t *testing.T) {
	fake := netip.MustParseAddrPort("10.111.222.3:53")
	gate := make(chan struct{})
	var resolver doh.Resolver = gatedResolver{gate: gate}
	proxy := &intraPacketProxy{fakeDNSAddr: fake, ctx: context.Background()}
	proxy.dns.Store(&resolver)
	receiver := &chanReceiver{got: make(chan byte, 2)}
	resp := &dohPacketRespReceiver{PacketResponseReceiver: receiver, stats: makeTracker()}
	req := &dohPacketReqSender{PacketRequestSender: nopSender{}, proxy: proxy, response: resp, stats: resp.stats}

	sent := make(chan struct{})
	go func() {
		defer close(sent)
		p := []byte{7}
		req.WriteTo(p, fake)
		p[0] = 8
		req.WriteTo(p, fake)
		p[0] = 0
	}()
	select {
	case <-sent:
	case <-time.After(time.Second):
		close(gate)
		t.Fatal("WriteTo blocked on the DoH query")
	}
	close(gate)
	sum := 0
	for range 2 {
		select {
		case b := <-receiver.got:
			sum += int(b)
		case <-time.After(time.Second):
			t.Fatal("missing response")
		}
	}
	if sum != 15 {
		t.Errorf("unexpected responses, sum %d", sum)
	}
}

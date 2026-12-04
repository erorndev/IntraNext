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
	"encoding/binary"
	"sync"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

const (
	maxCacheTTL     = 5 * time.Minute
	maxCacheEntries = 500
)

type cacheEntry struct {
	response []byte
	server   string
	stored   time.Time
	expires  time.Time
}

type cache struct {
	mu      sync.Mutex
	entries map[string]cacheEntry
}

func (c *cache) get(q []byte) ([]byte, string) {
	if len(q) < 2 {
		return nil, ""
	}
	c.mu.Lock()
	e, ok := c.entries[string(q[2:])]
	c.mu.Unlock()
	if !ok || !time.Now().Before(e.expires) {
		return nil, ""
	}
	var msg dnsmessage.Message
	if err := msg.Unpack(e.response); err != nil {
		return nil, ""
	}
	msg.ID = binary.BigEndian.Uint16(q)
	age := uint32(time.Since(e.stored).Seconds())
	for _, section := range [][]dnsmessage.Resource{msg.Answers, msg.Authorities, msg.Additionals} {
		for i := range section {
			if h := &section[i].Header; h.Type != dnsmessage.TypeOPT {
				h.TTL -= min(h.TTL, age)
			}
		}
	}
	response, err := msg.Pack()
	if err != nil {
		return nil, ""
	}
	return response, e.server
}

func (c *cache) put(q, response []byte, server string) {
	var msg dnsmessage.Message
	if len(q) < 2 || msg.Unpack(response) != nil ||
		msg.RCode != dnsmessage.RCodeSuccess || msg.Truncated || len(msg.Answers) == 0 {
		return
	}
	ttl := maxCacheTTL
	for _, a := range msg.Answers {
		ttl = min(ttl, time.Duration(a.Header.TTL)*time.Second)
	}
	if ttl <= 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil || len(c.entries) >= maxCacheEntries {
		c.entries = make(map[string]cacheEntry)
	}
	now := time.Now()
	c.entries[string(q[2:])] = cacheEntry{append([]byte(nil), response...), server, now, now.Add(ttl)}
}

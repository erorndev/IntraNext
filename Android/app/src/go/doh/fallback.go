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
	"context"
	"time"
)

const primaryTimeout = 4 * time.Second

type fallback struct {
	Resolver
	backup Resolver
}

func WithFallback(primary, backup Resolver) Resolver {
	return &fallback{primary, backup}
}

func (f *fallback) Query(ctx context.Context, q []byte) ([]byte, error) {
	primaryCtx, cancel := context.WithTimeout(ctx, primaryTimeout)
	defer cancel()
	response, err := f.Resolver.Query(primaryCtx, q)
	if err == nil || ctx.Err() != nil {
		return response, err
	}
	return f.backup.Query(ctx, q)
}

func CloseIdle(r Resolver) {
	switch r := r.(type) {
	case *resolver:
		r.client.CloseIdleConnections()
	case *fallback:
		CloseIdle(r.Resolver)
		CloseIdle(r.backup)
	}
}

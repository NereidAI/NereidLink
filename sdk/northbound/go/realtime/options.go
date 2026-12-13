// Copyright (C) 2026 YIQISOFT
// SPDX-License-Identifier: Apache-2.0

package realtime

import (
	"context"
	"net/http"
	"time"
)

// SlowConsumerPolicy decides what happens when a subscription channel is
// full and a new frame arrives.
type SlowConsumerPolicy int

const (
	// DropNewest discards the incoming frame and increments the
	// subscription's dropped counter. This is the default and keeps the
	// shared reader loop (and every other subscription) unblocked.
	DropNewest SlowConsumerPolicy = iota
	// Block applies backpressure by waiting until the channel has room
	// or the run context ends. Because one reader loop serves every
	// subscription, a blocked channel stalls delivery to all
	// subscriptions; choose it only when dropping data is unacceptable
	// and consumers are known to keep up.
	Block
	// Disconnect closes the connection so the run loop reconnects and
	// the caller can REST-reconcile, mirroring the server's own
	// slow-peer eviction behavior.
	Disconnect
)

// Options customizes a realtime Client.
type Options struct {
	// HTTPClient is used for the WebSocket upgrade dial (TLS, proxy).
	HTTPClient *http.Client
	// BufferSize is the per-subscription channel capacity. Default 64.
	BufferSize int
	// SlowPolicy selects overflow behavior. Default DropNewest.
	SlowPolicy SlowConsumerPolicy
	// InitialBackoff and MaxBackoff bound the reconnect backoff.
	InitialBackoff time.Duration
	MaxBackoff     time.Duration
	// DialTimeout bounds each connection attempt. Default 10s.
	DialTimeout time.Duration
	// ReadLimit is the maximum accepted frame size in bytes. The zero
	// value keeps the coder/websocket default.
	ReadLimit int64
	// OnError receives server error frames. It must return quickly; it
	// is called from the reader loop. Error frames never close the
	// connection by themselves.
	OnError func(Frame)
	// OnConnect runs after every successful dial and subscription
	// replay, including the first connection. Use it as the REST
	// gap-fill hook because GA servers do not replay missed frames:
	// snapshot the resources you care about each time this fires.
	OnConnect func(ctx context.Context)
}

func (o *Options) defaults() {
	if o.BufferSize <= 0 {
		o.BufferSize = 64
	}
	if o.InitialBackoff <= 0 {
		o.InitialBackoff = 500 * time.Millisecond
	}
	if o.MaxBackoff <= 0 {
		o.MaxBackoff = 15 * time.Second
	}
	if o.DialTimeout <= 0 {
		o.DialTimeout = 10 * time.Second
	}
	if o.OnError == nil {
		o.OnError = func(Frame) {}
	}
	if o.OnConnect == nil {
		o.OnConnect = func(context.Context) {}
	}
}

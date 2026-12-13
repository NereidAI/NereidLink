// Copyright (C) 2026 YIQISOFT
// SPDX-License-Identifier: Apache-2.0

package realtime

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"net/http"
	"net/url"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
)

// TokenProvider supplies the bearer token used for the /ws upgrade.
// ServiceAccountCredential and BearerCredential in the parent package
// satisfy it; an API-key credential deliberately does not because GA
// servers accept only bearer tokens on the WebSocket handshake.
type TokenProvider interface {
	Token(ctx context.Context) (string, error)
	ExpiresAt() time.Time
}

// subscription is one registered stream and its bounded delivery channel.
type subscription struct {
	id      string
	res     Resource
	ch      chan Frame
	dropped atomic.Uint64
	lastSeq atomic.Uint64
}

// Client is one multiplexed WebSocket connection. Its zero value is not
// usable; construct it with NewClient and drive it with Run.
type Client struct {
	wsURL string
	creds TokenProvider
	opts  Options

	mu      sync.Mutex
	subs    map[string]*subscription
	conn    *websocket.Conn
	closed  bool
	backoff time.Duration
	writeMu sync.Mutex

	cancel context.CancelFunc
	done   chan struct{}
}

// NewClient validates baseURL (the platform's http(s) root) and builds a
// realtime client. Call Run to connect and reconnect.
func NewClient(baseURL string, creds TokenProvider, opts ...func(*Options)) (*Client, error) {
	if creds == nil {
		return nil, fmt.Errorf("nereidlink/realtime: a token provider is required")
	}
	parsed, err := url.Parse(baseURL)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return nil, fmt.Errorf("nereidlink/realtime: invalid baseURL %q", baseURL)
	}
	switch parsed.Scheme {
	case "https":
		parsed.Scheme = "wss"
	case "http":
		parsed.Scheme = "ws"
	case "ws", "wss":
		// already a WebSocket root
	default:
		return nil, fmt.Errorf("nereidlink/realtime: unsupported scheme %q", parsed.Scheme)
	}
	parsed.Path = "/ws"
	parsed.RawQuery = ""

	options := Options{}
	for _, opt := range opts {
		opt(&options)
	}
	options.defaults()

	return &Client{
		wsURL:   parsed.String(),
		creds:   creds,
		opts:    options,
		subs:    make(map[string]*subscription),
		backoff: options.InitialBackoff,
		done:    make(chan struct{}),
	}, nil
}

// Run connects, serves frames and reconnects with capped jittered
// backoff until ctx ends or Close is called. It is meant to run in its
// own goroutine; the returned error is always nil on a clean Close,
// otherwise it is the context cancellation cause.
func (c *Client) Run(ctx context.Context) error {
	runCtx, cancel := context.WithCancel(ctx)
	c.mu.Lock()
	c.cancel = cancel
	c.mu.Unlock()
	defer close(c.done)

	for {
		if runCtx.Err() != nil || c.isClosed() {
			return nil
		}

		conn, err := c.dial(runCtx)
		if err != nil {
			if waitErr := c.waitBackoff(runCtx); waitErr != nil {
				return nil
			}
			continue
		}

		c.mu.Lock()
		c.conn = conn
		c.backoff = c.opts.InitialBackoff
		c.mu.Unlock()

		connCtx, connCancel := context.WithCancel(runCtx)
		c.armTokenRenewal(connCtx, conn)
		c.replay(runCtx, conn)
		c.opts.OnConnect(runCtx)

		serveErr := c.serve(connCtx, conn)
		connCancel()
		_ = conn.CloseNow()

		c.mu.Lock()
		if c.conn == conn {
			c.conn = nil
		}
		c.mu.Unlock()

		if runCtx.Err() != nil || c.isClosed() {
			return nil
		}
		_ = serveErr
		if err := c.waitBackoff(runCtx); err != nil {
			return nil
		}
	}
}

// dial performs one authenticated WebSocket upgrade.
func (c *Client) dial(ctx context.Context) (*websocket.Conn, error) {
	dialCtx, cancel := context.WithTimeout(ctx, c.opts.DialTimeout)
	defer cancel()

	token, err := c.creds.Token(dialCtx)
	if err != nil {
		return nil, fmt.Errorf("nereidlink/realtime: obtain token: %w", err)
	}
	wsURL := c.wsURL + "?access_token=" + url.QueryEscape(token)

	dialOpts := &websocket.DialOptions{}
	if c.opts.HTTPClient != nil {
		dialOpts.HTTPClient = c.opts.HTTPClient
	}
	conn, _, err := websocket.Dial(dialCtx, wsURL, dialOpts)
	if err != nil {
		return nil, fmt.Errorf("nereidlink/realtime: dial: %w", err)
	}
	if c.opts.ReadLimit > 0 {
		conn.SetReadLimit(c.opts.ReadLimit)
	}
	return conn, nil
}

// armTokenRenewal closes the current connection at 80% of the token's
// remaining lifetime so Run redials with a fresh token. GA servers do
// not process the reauth frame, so proactive reconnection is the only
// renewal mechanism.
func (c *Client) armTokenRenewal(ctx context.Context, conn *websocket.Conn) {
	expiry := c.creds.ExpiresAt()
	if expiry.IsZero() {
		return
	}
	renewIn := time.Until(expiry) * 4 / 5
	if renewIn <= 0 {
		_ = conn.Close(websocket.StatusNormalClosure, "token expired")
		return
	}
	go func() {
		timer := time.NewTimer(renewIn)
		defer timer.Stop()
		select {
		case <-timer.C:
			_ = conn.Close(websocket.StatusNormalClosure, "token renewal")
		case <-ctx.Done():
		}
	}()
}

// serve is the blocking reader loop for one connection.
func (c *Client) serve(ctx context.Context, conn *websocket.Conn) error {
	for {
		_, raw, err := conn.Read(ctx)
		if err != nil {
			return err
		}
		var wire struct {
			Type    string          `json:"type"`
			ID      string          `json:"id"`
			Seq     uint64          `json:"seq"`
			Data    json.RawMessage `json:"data"`
			Code    string          `json:"code"`
			Message string          `json:"message"`
		}
		if err := json.Unmarshal(raw, &wire); err != nil {
			c.opts.OnError(Frame{Type: "error", Code: CodeInvalidFrame,
				Message: "malformed server frame"})
			continue
		}
		frame := Frame{
			Type:           wire.Type,
			SubscriptionID: wire.ID,
			Seq:            wire.Seq,
			Data:           wire.Data,
			Code:           wire.Code,
			Message:        wire.Message,
		}
		// Server error frames carry the code/message pair inside data
		// (client.sendError): {"type":"error","data":{"code":...}}.
		if frame.IsError() && frame.Code == "" {
			var detail struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			}
			if err := json.Unmarshal(wire.Data, &detail); err == nil {
				frame.Code = detail.Code
				frame.Message = detail.Message
			}
		}
		c.route(frame)
	}
}

// route dispatches one frame to its subscription channel or the error
// hook, applying the configured slow-consumer policy.
func (c *Client) route(f Frame) {
	if f.IsError() {
		c.opts.OnError(f)
		return
	}
	c.mu.Lock()
	sub := c.subs[f.SubscriptionID]
	c.mu.Unlock()
	if sub == nil {
		return
	}
	if f.Seq > 0 {
		sub.lastSeq.Store(f.Seq)
	}

	switch c.opts.SlowPolicy {
	case Block:
		select {
		case sub.ch <- f:
		case <-c.done:
		}
	case Disconnect:
		select {
		case sub.ch <- f:
		default:
			sub.dropped.Add(1)
			c.mu.Lock()
			conn := c.conn
			c.mu.Unlock()
			if conn != nil {
				_ = conn.Close(websocket.StatusPolicyViolation, "slow consumer")
			}
		}
	default: // DropNewest
		select {
		case sub.ch <- f:
		default:
			sub.dropped.Add(1)
		}
	}
}

// Subscribe registers a subscription and, when connected, sends the
// subscribe frame immediately; otherwise it is replayed on the next
// dial. The returned channel is closed by Unsubscribe or Close.
func (c *Client) Subscribe(id string, res Resource) (<-chan Frame, error) {
	if id == "" {
		return nil, fmt.Errorf("nereidlink/realtime: subscription id is required")
	}
	if res.Type == "" {
		return nil, fmt.Errorf("nereidlink/realtime: resource type is required")
	}
	sub := &subscription{
		id:  id,
		res: res,
		ch:  make(chan Frame, c.opts.BufferSize),
	}

	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil, fmt.Errorf("nereidlink/realtime: client is closed")
	}
	if _, exists := c.subs[id]; exists {
		c.mu.Unlock()
		return nil, fmt.Errorf("nereidlink/realtime: duplicate subscription id %q", id)
	}
	c.subs[id] = sub
	conn := c.conn
	c.mu.Unlock()

	if conn != nil {
		if err := c.writeControl(conn, controlFrame{Op: OpSubscribe, ID: id, Resource: &res}); err != nil {
			return nil, err
		}
	}
	return sub.ch, nil
}

// Unsubscribe removes the local subscription and closes its channel. It
// also sends the unsubscribe frame for forward compatibility; GA servers
// answer it with WS_UNSUPPORTED_SUBSCRIPTION without changing state, so
// the server keeps pushing frames for it until the connection closes.
func (c *Client) Unsubscribe(id string) error {
	c.mu.Lock()
	sub, ok := c.subs[id]
	conn := c.conn
	delete(c.subs, id)
	c.mu.Unlock()
	if !ok {
		return nil
	}
	close(sub.ch)
	if conn != nil {
		// A rejected frame surfaces through OnError, not as a hard error:
		// local cleanup has already happened.
		_ = c.writeControl(conn, controlFrame{Op: OpUnsubscribe, ID: id})
	}
	return nil
}

// LastSeq returns the last sequence number observed for a subscription.
// It is ready for the post-GA resume protocol; GA servers restart the
// sequence at 1 on every connection.
func (c *Client) LastSeq(id string) (uint64, bool) {
	c.mu.Lock()
	sub, ok := c.subs[id]
	c.mu.Unlock()
	if !ok {
		return 0, false
	}
	return sub.lastSeq.Load(), true
}

// Dropped returns the number of frames discarded (or force-disconnected
// for) a subscription under the slow-consumer policy. It returns
// (0, false) when the subscription does not exist.
func (c *Client) Dropped(id string) (uint64, bool) {
	c.mu.Lock()
	sub, ok := c.subs[id]
	c.mu.Unlock()
	if !ok {
		return 0, false
	}
	return sub.dropped.Load(), true
}

// Connected reports whether a connection is currently open.
func (c *Client) Connected() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.conn != nil
}

// Close stops Run, closes the connection and every subscription channel.
func (c *Client) Close() error {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil
	}
	c.closed = true
	conn := c.conn
	cancel := c.cancel
	subs := c.subs
	c.subs = make(map[string]*subscription)
	c.mu.Unlock()

	for _, sub := range subs {
		close(sub.ch)
	}
	if conn != nil {
		_ = conn.Close(websocket.StatusNormalClosure, "client closing")
	}
	if cancel != nil {
		cancel()
	}
	<-c.done
	return nil
}

// replay re-sends every subscription after a dial.
func (c *Client) replay(ctx context.Context, conn *websocket.Conn) {
	c.mu.Lock()
	subs := make([]*subscription, 0, len(c.subs))
	for _, sub := range c.subs {
		subs = append(subs, sub)
	}
	c.mu.Unlock()

	for _, sub := range subs {
		res := sub.res
		if err := c.writeControl(conn, controlFrame{
			Op: OpSubscribe, ID: sub.id, Resource: &res,
		}); err != nil {
			// A failed replay aborts this connection; Run reconnects
			// and retries the whole set.
			return
		}
	}
	_ = ctx
}

// writeControl serializes and writes one control frame under the write
// lock. coder/websocket permits one concurrent writer.
func (c *Client) writeControl(conn *websocket.Conn, frame controlFrame) error {
	payload, err := json.Marshal(frame)
	if err != nil {
		return fmt.Errorf("nereidlink/realtime: encode control frame: %w", err)
	}
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	if err := conn.Write(context.Background(), websocket.MessageText, payload); err != nil {
		return fmt.Errorf("nereidlink/realtime: write control frame: %w", err)
	}
	return nil
}

// waitBackoff sleeps for the current capped, jittered backoff and then
// doubles it. A canceled context ends Run.
func (c *Client) waitBackoff(ctx context.Context) error {
	c.mu.Lock()
	wait := c.backoff
	c.backoff *= 2
	if c.backoff > c.opts.MaxBackoff || c.backoff <= 0 {
		c.backoff = c.opts.MaxBackoff
	}
	c.mu.Unlock()

	half := wait / 2
	//nolint:gosec // G404: reconnect jitter does not need a cryptographic source.
	jitter := time.Duration(rand.Int64N(int64(half + 1)))
	timer := time.NewTimer(half + jitter)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (c *Client) isClosed() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.closed
}

// WithHTTPClient sets the upgrade HTTP client.
func WithHTTPClient(h *http.Client) func(*Options) {
	return func(o *Options) { o.HTTPClient = h }
}

// WithBufferSize sets the per-subscription channel capacity.
func WithBufferSize(n int) func(*Options) {
	return func(o *Options) { o.BufferSize = n }
}

// WithSlowConsumerPolicy sets the overflow policy.
func WithSlowConsumerPolicy(p SlowConsumerPolicy) func(*Options) {
	return func(o *Options) { o.SlowPolicy = p }
}

// WithBackoff overrides the reconnect backoff bounds.
func WithBackoff(initial, max time.Duration) func(*Options) {
	return func(o *Options) {
		o.InitialBackoff = initial
		o.MaxBackoff = max
	}
}

// WithOnError installs the error-frame hook.
func WithOnError(f func(Frame)) func(*Options) {
	return func(o *Options) { o.OnError = f }
}

// WithOnConnect installs the post-replay connect hook (gap-fill point).
func WithOnConnect(f func(ctx context.Context)) func(*Options) {
	return func(o *Options) { o.OnConnect = f }
}

// WithReadLimit sets the maximum accepted frame size.
func WithReadLimit(n int64) func(*Options) {
	return func(o *Options) { o.ReadLimit = n }
}

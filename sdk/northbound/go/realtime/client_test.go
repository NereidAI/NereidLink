// Copyright (C) 2026 YIQISOFT
// SPDX-License-Identifier: Apache-2.0

package realtime

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// testCreds is a controllable TokenProvider with an optional expiry.
type testCreds struct {
	token  string
	expiry time.Time
	calls  atomic.Int32
}

func (c *testCreds) Token(context.Context) (string, error) {
	c.calls.Add(1)
	return c.token, nil
}

func (c *testCreds) ExpiresAt() time.Time { return c.expiry }

// waitFor blocks until cond is true or the deadline passes.
func waitFor(t *testing.T, cond func() bool, msg string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("timed out waiting for: " + msg)
}

// newTestServer accepts one or many WS connections, records the control
// frames it receives and pushes frames handed over sendCh to every
// accepted connection.
type testServer struct {
	httpSrv *httptest.Server
	mu      sync.Mutex
	conns   []*websocket.Conn
	frames  []controlFrame
	sendCh  chan []byte
	closed  atomic.Int32
}

func newTestServer(t *testing.T) *testServer {
	t.Helper()
	s := &testServer{sendCh: make(chan []byte, 16)}
	s.httpSrv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("access_token") != "tok" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		s.mu.Lock()
		s.conns = append(s.conns, conn)
		s.mu.Unlock()

		go func() {
			for {
				_, raw, err := conn.Read(r.Context())
				if err != nil {
					s.closed.Add(1)
					return
				}
				var frame controlFrame
				if json.Unmarshal(raw, &frame) == nil {
					s.mu.Lock()
					s.frames = append(s.frames, frame)
					s.mu.Unlock()
				}
			}
		}()
		for payload := range s.sendCh {
			s.mu.Lock()
			conns := append([]*websocket.Conn(nil), s.conns...)
			s.mu.Unlock()
			for _, c := range conns {
				_ = c.Write(context.Background(), websocket.MessageText, payload)
			}
		}
	}))
	t.Cleanup(s.httpSrv.Close)
	return s
}

func (s *testServer) frameCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.frames)
}

func (s *testServer) ops() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	ops := make([]string, 0, len(s.frames))
	for _, f := range s.frames {
		ops = append(ops, f.Op)
	}
	return ops
}

func runClient(t *testing.T, client *Client) (context.Context, context.CancelFunc) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	go func() { _ = client.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		_ = client.Close()
	})
	return ctx, cancel
}

func TestDialAuthSubscribeAndRoute(t *testing.T) {
	srv := newTestServer(t)
	client, err := NewClient(strings.Replace(srv.httpSrv.URL, "http://", "http://", 1),
		&testCreds{token: "tok"}, WithBufferSize(4),
		WithBackoff(20*time.Millisecond, 100*time.Millisecond))
	if err != nil {
		t.Fatal(err)
	}
	runClient(t, client)
	waitFor(t, client.Connected, "first connection")

	ch, err := client.Subscribe("sub-1", Resource{Type: ResourceTelemetry, Tenant: "t-1"})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return srv.frameCount() >= 1 }, "subscribe frame")

	payload := []byte(`{"type":"telemetry","id":"sub-1","seq":1,"data":{
		"time":"2026-12-12T00:00:00Z","device_id":"d-1","measurement_key":"temperature",
		"v_double":21.5,"quality":"GOOD"}}`)
	srv.sendCh <- payload

	select {
	case frame := <-ch:
		if frame.Type != "telemetry" || frame.Seq != 1 {
			t.Fatalf("unexpected frame: %+v", frame)
		}
		var point TelemetryPoint
		if err := frame.Decode(&point); err != nil {
			t.Fatal(err)
		}
		if point.MeasurementKey != "temperature" || point.VDouble != 21.5 {
			t.Fatalf("decoded point mismatch: %+v", point)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("telemetry frame not delivered")
	}

	if got, ok := client.LastSeq("sub-1"); !ok || got != 1 {
		t.Fatalf("last seq = %d %v", got, ok)
	}
}

func TestErrorFrameGoesToHook(t *testing.T) {
	srv := newTestServer(t)
	var got Frame
	var hookMu sync.Mutex
	client, err := NewClient(srv.httpSrv.URL, &testCreds{token: "tok"},
		WithOnError(func(f Frame) {
			hookMu.Lock()
			got = f
			hookMu.Unlock()
		}))
	if err != nil {
		t.Fatal(err)
	}
	runClient(t, client)
	waitFor(t, client.Connected, "connection")

	srv.sendCh <- []byte(`{"type":"error","data":{"code":"WS_UNSUPPORTED_SUBSCRIPTION","message":"nope"}}`)
	waitFor(t, func() bool {
		hookMu.Lock()
		defer hookMu.Unlock()
		return got.Code == CodeUnsupportedSubscription
	}, "error hook")
}

func TestReconnectReplaysSubscriptions(t *testing.T) {
	srv := newTestServer(t)
	creds := &testCreds{token: "tok"}
	client, err := NewClient(srv.httpSrv.URL, creds,
		WithBackoff(10*time.Millisecond, 50*time.Millisecond))
	if err != nil {
		t.Fatal(err)
	}
	runClient(t, client)
	waitFor(t, client.Connected, "first connection")

	if _, err := client.Subscribe("sub-1", Resource{Type: ResourceAlarm, Tenant: "t-1"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return srv.frameCount() == 1 }, "first subscribe")

	// Drop the server side of the first connection; Run must redial and
	// replay the subscription.
	srv.mu.Lock()
	first := srv.conns[0]
	srv.mu.Unlock()
	_ = first.Close(websocket.StatusNormalClosure, "test")

	waitFor(t, func() bool {
		ops := srv.ops()
		count := 0
		for _, op := range ops {
			if op == OpSubscribe {
				count++
			}
		}
		return count >= 2
	}, "subscribe replay after reconnect")

	if creds.calls.Load() < 2 {
		t.Fatalf("token fetched %d times, want a fresh token on redial", creds.calls.Load())
	}
}

func TestDropNewestPolicyCountsDrops(t *testing.T) {
	srv := newTestServer(t)
	client, err := NewClient(srv.httpSrv.URL, &testCreds{token: "tok"},
		WithBufferSize(1), WithSlowConsumerPolicy(DropNewest))
	if err != nil {
		t.Fatal(err)
	}
	runClient(t, client)
	waitFor(t, client.Connected, "connection")

	ch, err := client.Subscribe("sub-1", Resource{Type: ResourcePresence, Tenant: "t-1"})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return srv.frameCount() >= 1 }, "subscribe")

	for i := 1; i <= 5; i++ {
		srv.sendCh <- []byte(`{"type":"presence","id":"sub-1","seq":` +
			itoa(i) + `,"data":{"device_id":"d-1","state":"ONLINE"}}`)
	}
	waitFor(t, func() bool {
		dropped, ok := client.Dropped("sub-1")
		return ok && dropped >= 4
	}, "drop counter")
	// Channel holds exactly one frame; the reader keeps working.
	<-ch
	dropped, ok := client.Dropped("sub-1")
	if !ok || dropped < 4 {
		t.Fatalf("dropped = %d %v, want >= 4", dropped, ok)
	}
}

func TestDisconnectPolicyReconnects(t *testing.T) {
	srv := newTestServer(t)
	client, err := NewClient(srv.httpSrv.URL, &testCreds{token: "tok"},
		WithBufferSize(1), WithSlowConsumerPolicy(Disconnect),
		WithBackoff(10*time.Millisecond, 50*time.Millisecond))
	if err != nil {
		t.Fatal(err)
	}
	runClient(t, client)
	waitFor(t, client.Connected, "connection")

	if _, err := client.Subscribe("sub-1", Resource{Type: ResourceShadow, Tenant: "t-1"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return srv.frameCount() >= 1 }, "subscribe")

	// Fill the single slot, then overflow to trigger a policy disconnect.
	srv.sendCh <- []byte(`{"type":"shadow","id":"sub-1","seq":1,"data":{}}`)
	waitFor(t, func() bool {
		srv.mu.Lock()
		defer srv.mu.Unlock()
		return len(srv.conns) >= 1
	}, "first conn registered")
	srv.sendCh <- []byte(`{"type":"shadow","id":"sub-1","seq":2,"data":{}}`)
	srv.sendCh <- []byte(`{"type":"shadow","id":"sub-1","seq":3,"data":{}}`)

	waitFor(t, func() bool {
		srv.mu.Lock()
		defer srv.mu.Unlock()
		return len(srv.conns) >= 2
	}, "reconnect after slow-consumer disconnect")
}

func TestTokenExpiryForcesReconnect(t *testing.T) {
	srv := newTestServer(t)
	creds := &testCreds{token: "tok", expiry: time.Now().Add(120 * time.Millisecond)}
	client, err := NewClient(srv.httpSrv.URL, creds,
		WithBackoff(10*time.Millisecond, 50*time.Millisecond))
	if err != nil {
		t.Fatal(err)
	}
	runClient(t, client)
	waitFor(t, client.Connected, "first connection")

	waitFor(t, func() bool { return creds.calls.Load() >= 2 }, "redial with renewed token")
	// The second Token call happens during dial, before the new conn is
	// registered, so wait for the connected state itself.
	waitFor(t, client.Connected, "reconnected after token renewal")
}

func TestUnsubscribeClosesChannel(t *testing.T) {
	srv := newTestServer(t)
	client, err := NewClient(srv.httpSrv.URL, &testCreds{token: "tok"})
	if err != nil {
		t.Fatal(err)
	}
	runClient(t, client)
	waitFor(t, client.Connected, "connection")

	ch, err := client.Subscribe("sub-1", Resource{Type: ResourceNotification, Tenant: "t-1"})
	if err != nil {
		t.Fatal(err)
	}
	if err := client.Unsubscribe("sub-1"); err != nil {
		t.Fatal(err)
	}
	if _, ok := <-ch; ok {
		t.Fatal("channel must be closed after unsubscribe")
	}
	if _, ok := client.LastSeq("sub-1"); ok {
		t.Fatal("subscription must be removed from the registry")
	}
}

func TestNewClientRejectsBadInputs(t *testing.T) {
	if _, err := NewClient("not-a-url", &testCreds{token: "t"}); err == nil {
		t.Fatal("bad base URL must fail")
	}
	if _, err := NewClient("http://example.com", nil); err == nil {
		t.Fatal("nil credential must fail")
	}
	if _, err := NewClient("ftp://example.com", &testCreds{token: "t"}); err == nil {
		t.Fatal("unsupported scheme must fail")
	}
}

// itoa is a tiny allocation-free int-to-string for the test payloads.
func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [8]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}

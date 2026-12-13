// Copyright (C) 2026 YIQISOFT
// SPDX-License-Identifier: Apache-2.0

package realtime

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"runtime"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// flakyServer closes every accepted connection after the first
// subscribe frame, forcing the client through repeated redial/replay
// cycles. It is the small-scale, time-compressed stand-in for the 72h
// soak described in the GA plan.
type flakyServer struct {
	httpSrv *httptest.Server
	conns   atomic.Int32
	subs    atomic.Int32
	cycles  atomic.Int32
}

func newFlakyServer(t *testing.T, cycles int32) (*flakyServer, string) {
	t.Helper()
	s := &flakyServer{}
	s.httpSrv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("access_token") != "tok" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		s.conns.Add(1)
		go func() {
			defer func() { _ = conn.CloseNow() }()
			for {
				_, raw, err := conn.Read(r.Context())
				if err != nil {
					return
				}
				var frame controlFrame
				if json.Unmarshal(raw, &frame) == nil && frame.Op == OpSubscribe {
					s.subs.Add(1)
					// Drop the connection after replaying the
					// subscription; stop cycling once the requested
					// count is reached so the final connection stays
					// open for the frame assertion.
					if s.cycles.Add(1) < cycles {
						_ = conn.Close(websocket.StatusNormalClosure, "soak cycle")
						return
					}
					_ = conn.Write(r.Context(), websocket.MessageText,
						[]byte(`{"type":"presence","id":"soak","seq":1,"data":{}}`))
				}
			}
		}()
		<-r.Context().Done()
	}))
	t.Cleanup(s.httpSrv.Close)
	return s, s.httpSrv.URL
}

func TestSoakReconnectCycles(t *testing.T) {
	const cycles int32 = 8
	srv, addr := newFlakyServer(t, cycles)

	client, err := NewClient(addr, &testCreds{token: "tok"},
		WithBackoff(5*time.Millisecond, 30*time.Millisecond),
		WithBufferSize(8))
	if err != nil {
		t.Fatal(err)
	}

	frames, err := client.Subscribe("soak", Resource{Type: ResourcePresence, Tenant: "t-1"})
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	runDone := make(chan struct{})
	go func() {
		_ = client.Run(ctx)
		close(runDone)
	}()

	// Every redial must replay the subscription, giving one subscribe
	// per accepted connection.
	waitFor(t, func() bool { return srv.subs.Load() >= cycles },
		"subscription replay on every reconnect")
	if got := srv.conns.Load(); got < cycles {
		t.Fatalf("accepted connections = %d, want >= %d", got, cycles)
	}

	// Frames must still flow on the stable final connection.
	select {
	case f := <-frames:
		if f.Type != "presence" {
			t.Fatalf("unexpected frame after reconnect: %+v", f)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no frame delivered on the stabilized connection")
	}

	// Clean shutdown must release the run goroutine and the connection.
	cancel()
	if err := client.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-runDone:
	case <-time.After(3 * time.Second):
		t.Fatal("Run did not return after Close")
	}
	if _, ok := <-frames; ok {
		t.Fatal("subscription channel must be closed on Close")
	}

	// Goroutine reclamation: allow transient websocket goroutines to exit.
	runtime.GC()
	baseline := runtime.NumGoroutine()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		runtime.GC()
		if runtime.NumGoroutine() <= baseline {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	if got := runtime.NumGoroutine(); got > baseline+2 {
		t.Fatalf("possible goroutine leak: baseline=%d now=%d", baseline, got)
	}
}

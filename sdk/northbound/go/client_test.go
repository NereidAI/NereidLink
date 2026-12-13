// Copyright (C) 2026 YIQISOFT
// SPDX-License-Identifier: Apache-2.0

package nlk

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestNewClientRejectsBadURL(t *testing.T) {
	if _, err := NewClient(""); err == nil {
		t.Fatal("empty baseURL must fail")
	}
	if _, err := NewClient("not-a-url"); err == nil {
		t.Fatal("relative baseURL must fail")
	}
	c, err := NewClient("https://platform.example/")
	if err != nil {
		t.Fatal(err)
	}
	if got := c.URL("/v1/health"); got != "https://platform.example/v1/health" {
		t.Fatalf("trailing slash not normalized: %q", got)
	}
}

func TestTenantPath(t *testing.T) {
	c, _ := NewClient("https://platform.example", WithTenant("t-1"))
	got := c.TenantPath("devices")
	if got != "/v1/tenants/t-1/devices" {
		t.Fatalf("tenant path = %q", got)
	}
	got = c.TenantPath("/devices")
	if got != "/v1/tenants/t-1/devices" {
		t.Fatalf("tenant path with slash = %q", got)
	}
}

func TestDoSuccessAndAuth(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Api-Key") != "nlk_123" {
			t.Errorf("missing api key header: %q", r.Header.Get("X-Api-Key"))
		}
		if r.Header.Get("User-Agent") != defaultUserAgentPrefix+Version {
			t.Errorf("user agent = %q", r.Header.Get("User-Agent"))
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"id": "d-1"})
	}))
	defer srv.Close()

	c, _ := NewClient(srv.URL, WithCredentials(APIKeyCredential{Key: "nlk_123"}))
	var out struct {
		ID string `json:"id"`
	}
	if err := c.Get(context.Background(), "/v1/tenants/t/devices", &out); err != nil {
		t.Fatal(err)
	}
	if out.ID != "d-1" {
		t.Fatalf("decoded id = %q", out.ID)
	}
}

func TestDoAPIError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"error":{"code":"DEVICE_NOT_FOUND","message":"gone","trace_id":"tr-7"}}`))
	}))
	defer srv.Close()

	c, _ := NewClient(srv.URL, WithCredentials(BearerCredential{AccessToken: "t"}))
	err := c.Get(context.Background(), "/v1/x", nil)
	if !IsCode(err, "DEVICE_NOT_FOUND") {
		t.Fatalf("want DEVICE_NOT_FOUND, got %v", err)
	}
}

func TestPostGetsIdempotencyKey(t *testing.T) {
	var seen string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = r.Header.Get(IdempotencyHeader)
		w.WriteHeader(http.StatusCreated)
	}))
	defer srv.Close()

	c, _ := NewClient(srv.URL)
	if err := c.Post(context.Background(), "/v1/x", map[string]string{"k": "v"}, nil); err != nil {
		t.Fatal(err)
	}
	if seen == "" {
		t.Fatal("write requests must carry an auto-generated idempotency key")
	}

	var pinned string
	srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		pinned = r.Header.Get(IdempotencyHeader)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv2.Close()
	c2, _ := NewClient(srv2.URL)
	if err := c2.Post(context.Background(), "/v1/x", nil, nil,
		WithIdempotencyKey("fixed-key")); err != nil {
		t.Fatal(err)
	}
	if pinned != "fixed-key" {
		t.Fatalf("pinned key = %q", pinned)
	}
}

func TestRetrySafeRequestOnly(t *testing.T) {
	var gets, posts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			if gets.Add(1) < 3 {
				w.Header().Set("Retry-After", "0")
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			w.WriteHeader(http.StatusOK)
		case http.MethodPost:
			posts.Add(1)
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	}))
	defer srv.Close()

	c, _ := NewClient(srv.URL, WithMaxRetries(4),
		WithLogger(func(string, ...any) {}))
	if err := c.Get(context.Background(), "/v1/x", nil); err != nil {
		t.Fatalf("GET should retry through 503: %v", err)
	}
	if gets.Load() != 3 {
		t.Fatalf("GET attempts = %d, want 3", gets.Load())
	}

	err := c.Post(context.Background(), "/v1/x", map[string]int{"a": 1}, nil)
	if !IsCode(err, "HTTP_503") {
		t.Fatalf("POST must not be retried, got %v", err)
	}
	if posts.Load() != 1 {
		t.Fatalf("POST attempts = %d, want 1", posts.Load())
	}
}

func TestRetryContextCancel(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Retry-After", "5")
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer srv.Close()

	c, _ := NewClient(srv.URL)
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	err := c.Get(ctx, "/v1/x", nil)
	if err == nil {
		t.Fatal("expected context deadline error")
	}
}

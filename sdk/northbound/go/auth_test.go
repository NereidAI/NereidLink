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

func TestBearerAndAPIKeyCredentials(t *testing.T) {
	req, _ := http.NewRequest(http.MethodGet, "http://example/v1/x", nil)
	if err := (BearerCredential{AccessToken: "tok"}).Apply(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	if got := req.Header.Get("Authorization"); got != "Bearer tok" {
		t.Fatalf("authorization header = %q", got)
	}
	if (BearerCredential{AccessToken: "tok"}).ExpiresAt() != (time.Time{}) {
		t.Fatal("static bearer credential should report zero expiry")
	}

	req2, _ := http.NewRequest(http.MethodGet, "http://example/v1/x", nil)
	if err := (APIKeyCredential{Key: "nlk_abc"}).Apply(context.Background(), req2); err != nil {
		t.Fatal(err)
	}
	if got := req2.Header.Get("X-Api-Key"); got != "nlk_abc" {
		t.Fatalf("api key header = %q", got)
	}
	if got := req2.Header.Get("Authorization"); got != "" {
		t.Fatal("api key credential must not set an authorization header")
	}
}

func TestServiceAccountCredentialCachesAndRenews(t *testing.T) {
	var exchanges atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != tokenPath {
			t.Errorf("token request path = %q", r.URL.Path)
		}
		var body map[string]string
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if body["grant_type"] != "client_credentials" || body["client_id"] != "cid" ||
			body["client_secret"] != "secret" {
			t.Fatalf("unexpected token request body: %+v", body)
		}
		exchanges.Add(1)
		// Short TTL so the 80% refresh threshold is reachable in-test.
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token": "machine-tok",
			"token_type":   "Bearer",
			"expires_in":   2,
		})
	}))
	defer srv.Close()

	cred := NewServiceAccountCredential(srv.URL, "cid", "secret")
	ctx := context.Background()

	tok, err := cred.Token(ctx)
	if err != nil || tok != "machine-tok" {
		t.Fatalf("first token: %q %v", tok, err)
	}
	if _, err := cred.Token(ctx); err != nil {
		t.Fatal(err)
	}
	if exchanges.Load() != 1 {
		t.Fatalf("cached token triggered %d exchanges, want 1", exchanges.Load())
	}

	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/v1/x", nil)
	if err := cred.Apply(ctx, req); err != nil {
		t.Fatal(err)
	}
	if got := req.Header.Get("Authorization"); got != "Bearer machine-tok" {
		t.Fatalf("apply header = %q", got)
	}
	if cred.ExpiresAt().IsZero() {
		t.Fatal("ExpiresAt must be populated after exchange")
	}

	// Force the refresh threshold and confirm a second exchange happens.
	cred.mu.Lock()
	cred.refreshAt = time.Now().Add(-time.Second)
	cred.mu.Unlock()
	if _, err := cred.Token(ctx); err != nil {
		t.Fatal(err)
	}
	if exchanges.Load() != 2 {
		t.Fatalf("renewal triggered %d exchanges, want 2", exchanges.Load())
	}
}

func TestServiceAccountCredentialError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"code":"AUTH_BAD_CLIENT","message":"bad secret","trace_id":"tr-9"}}`))
	}))
	defer srv.Close()

	cred := NewServiceAccountCredential(srv.URL, "cid", "wrong")
	_, err := cred.Token(context.Background())
	if !IsCode(err, "AUTH_BAD_CLIENT") {
		t.Fatalf("expected typed APIError, got %v", err)
	}
}

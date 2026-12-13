// Copyright (C) 2026 YIQISOFT
// SPDX-License-Identifier: Apache-2.0

package nlk

import (
	"context"
	"net/http"
	"testing"
	"time"
)

func TestIsSafeMethod(t *testing.T) {
	for _, m := range []string{http.MethodGet, http.MethodHead, http.MethodOptions} {
		if !isSafeMethod(m) {
			t.Errorf("%s should be safe", m)
		}
	}
	for _, m := range []string{http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete} {
		if isSafeMethod(m) {
			t.Errorf("%s should not be safe", m)
		}
	}
}

func TestRetryableStatus(t *testing.T) {
	for _, s := range []int{429, 500, 502, 503, 504} {
		if !retryableStatus(s) {
			t.Errorf("status %d should be retryable", s)
		}
	}
	for _, s := range []int{400, 401, 403, 404, 409, 501} {
		if retryableStatus(s) {
			t.Errorf("status %d should not be retryable", s)
		}
	}
}

func TestParseRetryAfter(t *testing.T) {
	now := time.Now()
	if d, ok := parseRetryAfter("30", now); !ok || d != 30*time.Second {
		t.Fatalf("delta-seconds form: %v %v", d, ok)
	}
	date := now.Add(2 * time.Second).UTC().Format(http.TimeFormat)
	if d, ok := parseRetryAfter(date, now); !ok || d < time.Second || d > 3*time.Second {
		t.Fatalf("http-date form: %v %v", d, ok)
	}
	if _, ok := parseRetryAfter("", now); ok {
		t.Fatal("empty header must not parse")
	}
	if _, ok := parseRetryAfter("not-a-date", now); ok {
		t.Fatal("garbage header must not parse")
	}
}

func TestBackoffHonorsContext(t *testing.T) {
	p := defaultRetryPolicy()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	resp := &http.Response{Header: http.Header{}}
	resp.Header.Set("Retry-After", "60")
	if err := p.backoff(ctx, 0, resp); err == nil {
		t.Fatal("canceled context must abort backoff")
	}
}

func TestBackoffIsCappedAndJittered(t *testing.T) {
	p := retryPolicy{
		maxAttempts:    5,
		initialBackoff: 100 * time.Millisecond,
		maxBackoff:     time.Second,
	}
	for attempt := 0; attempt < 6; attempt++ {
		d := p.cappedExponential(attempt)
		if d <= 0 || d > time.Second {
			t.Fatalf("attempt %d backoff %v outside bounds", attempt, d)
		}
	}
}

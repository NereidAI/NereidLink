// Copyright (C) 2026 YIQISOFT
// SPDX-License-Identifier: Apache-2.0

package nlk

import (
	"context"
	"math/rand/v2"
	"net/http"
	"strconv"
	"time"
)

// Default retry tuning. Backoff is capped and jittered so a fleet of
// reconnecting clients cannot synchronize into a thundering herd.
const (
	defaultMaxAttempts    = 3
	defaultInitialBackoff = 500 * time.Millisecond
	defaultMaxBackoff     = 15 * time.Second
)

// retryPolicy decides when and how long to retry a failed safe request.
type retryPolicy struct {
	maxAttempts    int
	initialBackoff time.Duration
	maxBackoff     time.Duration
}

func defaultRetryPolicy() retryPolicy {
	return retryPolicy{
		maxAttempts:    defaultMaxAttempts,
		initialBackoff: defaultInitialBackoff,
		maxBackoff:     defaultMaxBackoff,
	}
}

// isSafeMethod reports whether the HTTP method's semantics permit an
// automatic retry. Non-idempotent writes are never retried by the SDK;
// callers pin an Idempotency-Key and drive their own retries when needed.
func isSafeMethod(method string) bool {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return true
	default:
		return false
	}
}

// retryableStatus mirrors common gateway behavior: rate limiting and
// transient upstream failures. 408 (request timeout) is excluded because
// not every server honors it safely.
func retryableStatus(status int) bool {
	switch status {
	case http.StatusTooManyRequests, http.StatusInternalServerError,
		http.StatusBadGateway, http.StatusServiceUnavailable,
		http.StatusGatewayTimeout:
		return true
	default:
		return false
	}
}

// backoff computes the wait before attempt n (0-based), honoring a
// Retry-After header when present and capping the result at maxBackoff.
func (p retryPolicy) backoff(ctx context.Context, attempt int, resp *http.Response) error {
	wait := p.cappedExponential(attempt)
	if resp != nil {
		if d, ok := parseRetryAfter(resp.Header.Get("Retry-After"), time.Now()); ok {
			wait = d
		}
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// cappedExponential returns base*2^attempt with half-jitter, capped.
func (p retryPolicy) cappedExponential(attempt int) time.Duration {
	d := p.initialBackoff << attempt
	if d <= 0 || d > p.maxBackoff {
		d = p.maxBackoff
	}
	// Half-jitter: at least half the computed delay, up to the full delay.
	// This is non-security backoff randomization, so the standard rand is
	// sufficient.
	half := d / 2
	//nolint:gosec // G404: retry jitter does not require a cryptographic source.
	return half + time.Duration(rand.Int64N(int64(half+1)))
}

// parseRetryAfter accepts both the delta-seconds and HTTP-date forms of
// RFC 9110 Retry-After.
func parseRetryAfter(value string, now time.Time) (time.Duration, bool) {
	if value == "" {
		return 0, false
	}
	if secs, err := strconv.Atoi(value); err == nil && secs >= 0 {
		return time.Duration(secs) * time.Second, true
	}
	if t, err := http.ParseTime(value); err == nil {
		d := t.Sub(now)
		if d < 0 {
			d = 0
		}
		return d, true
	}
	return 0, false
}

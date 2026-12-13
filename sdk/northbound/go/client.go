// Copyright (C) 2026 YIQISOFT
// SPDX-License-Identifier: Apache-2.0

package nlk

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/nereidai/nereidlink/sdk/northbound/go/gen"
)

// Version is the SDK version string. The default is the rolling dev
// channel 0.0.0-dev; release builds override it through ldflags with the
// same git-derived VERSION the platform binary uses
// (Makefile: git tag minus the leading "v", else 0.0.0-dev):
//
//	-X github.com/nereidai/nereidlink/sdk/northbound/go.Version=$(VERSION)
//
// The SDK carries no independent tag and no independent semver line; its
// version is always the repository's VERSION at the chosen commit.
var Version = "0.0.0-dev"

const defaultUserAgentPrefix = "nereidlink-northbound-go/"

// Client is a northbound NereidLink API client. A Client is safe for
// concurrent use; create one per platform endpoint and reuse it so
// connection pooling and service-account token caching are shared.
type Client struct {
	baseURL    string
	tenant     string
	httpClient *http.Client
	creds      CredentialProvider
	userAgent  string
	retry      retryPolicy
	logf       func(format string, args ...any)
	api        *gen.ClientWithResponses
}

// Option customizes a Client at construction.
type Option func(*Client)

// WithTenant sets the default tenant id used by TenantPath. Platform-level
// calls that are not tenant-keyed do not need it.
func WithTenant(tenantID string) Option {
	return func(c *Client) { c.tenant = tenantID }
}

// WithHTTPClient injects a custom *http.Client (TLS configuration, proxy,
// timeouts).
func WithHTTPClient(h *http.Client) Option {
	return func(c *Client) { c.httpClient = h }
}

// WithCredentials installs the authentication provider. Without it,
// requests carry no authentication header and the gateway rejects them.
func WithCredentials(p CredentialProvider) Option {
	return func(c *Client) { c.creds = p }
}

// WithUserAgent overrides the default User-Agent header.
func WithUserAgent(ua string) Option {
	return func(c *Client) { c.userAgent = ua }
}

// WithMaxRetries sets the maximum attempts for safe (GET/HEAD/OPTIONS)
// requests. Zero disables retries; negative values are ignored.
func WithMaxRetries(attempts int) Option {
	return func(c *Client) {
		if attempts >= 0 {
			c.retry.maxAttempts = attempts
		}
	}
}

// WithLogger installs a printf-style logger for retry and diagnostics
// lines. Credentials and tokens are never logged.
func WithLogger(f func(format string, args ...any)) Option {
	return func(c *Client) { c.logf = f }
}

// NewClient validates baseURL and returns a ready Client.
func NewClient(baseURL string, opts ...Option) (*Client, error) {
	if baseURL == "" {
		return nil, fmt.Errorf("nereidlink: baseURL is required")
	}
	parsed, err := url.Parse(baseURL)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return nil, fmt.Errorf("nereidlink: invalid baseURL %q", baseURL)
	}
	c := &Client{
		baseURL:    strings.TrimRight(baseURL, "/"),
		httpClient: http.DefaultClient,
		userAgent:  defaultUserAgentPrefix + Version,
		retry:      defaultRetryPolicy(),
		logf:       func(string, ...any) {},
	}
	for _, opt := range opts {
		opt(c)
	}
	if err := c.newGeneratedClient(); err != nil {
		return nil, fmt.Errorf("nereidlink: initialize generated client: %w", err)
	}
	return c, nil
}

// Tenant returns the configured default tenant id (may be empty).
func (c *Client) Tenant() string { return c.tenant }

// URL joins the platform base URL with an absolute API path beginning
// with "/v1/".
func (c *Client) URL(path string) string {
	return c.baseURL + path
}

// TenantPath returns the /v1/tenants/{tenant}/... path for suffix, where
// suffix may start with or without a leading slash.
func (c *Client) TenantPath(suffix string) string {
	return fmt.Sprintf("/v1/tenants/%s/%s", c.tenant, strings.TrimPrefix(suffix, "/"))
}

// requestOptions holds per-request overrides.
type requestOptions struct {
	idempotencyKey string
	noIdempotency  bool
	headers        http.Header
}

// RequestOption customizes a single Do call.
type RequestOption func(*requestOptions)

// WithIdempotencyKey pins the Idempotency-Key header, identifying one
// logical write across retries.
func WithIdempotencyKey(key string) RequestOption {
	return func(o *requestOptions) { o.idempotencyKey = key }
}

// WithoutIdempotencyKey disables automatic key generation for a write.
func WithoutIdempotencyKey() RequestOption {
	return func(o *requestOptions) { o.noIdempotency = true }
}

// WithHeader adds an extra header to one request.
func WithHeader(key, value string) RequestOption {
	return func(o *requestOptions) {
		if o.headers == nil {
			o.headers = http.Header{}
		}
		o.headers.Set(key, value)
	}
}

// Do executes a JSON request. When body is non-nil it is marshaled as
// JSON; when out is non-nil a 2xx response body is decoded into it.
// Non-2xx responses return *APIError. Safe methods are retried per the
// retry policy; writes are attempted once.
func (c *Client) Do(ctx context.Context, method, path string, body, out any, opts ...RequestOption) error {
	ro := &requestOptions{}
	for _, opt := range opts {
		opt(ro)
	}

	var payload []byte
	if body != nil {
		var err error
		if payload, err = json.Marshal(body); err != nil {
			return fmt.Errorf("nereidlink: encode request body: %w", err)
		}
	}

	// One key per logical operation, reused across any transport-level
	// replay of a safe request's sibling writes driven by the caller.
	idempotencyKey := ro.idempotencyKey
	if !isSafeMethod(method) && !ro.noIdempotency && idempotencyKey == "" {
		key, err := NewIdempotencyKey()
		if err != nil {
			return err
		}
		idempotencyKey = key
	}

	var lastErr error
	for attempt := 0; attempt < c.retry.maxAttempts; attempt++ {
		if attempt > 0 {
			c.logf("retrying %s %s (attempt %d)", method, path, attempt+1)
		}
		retryAfter, err := c.roundTrip(ctx, method, path, payload, out, idempotencyKey, ro.headers)
		if err == nil {
			return nil
		}
		var apiErr *APIError
		if errors.As(err, &apiErr) {
			if !isSafeMethod(method) || !retryableStatus(apiErr.HTTPStatus) ||
				attempt == c.retry.maxAttempts-1 {
				return err
			}
			lastErr = err
			if waitErr := c.retry.backoff(ctx, attempt, retryAfter); waitErr != nil {
				return waitErr
			}
			continue
		}
		// Transport error: only safe methods are retried.
		if !isSafeMethod(method) || attempt == c.retry.maxAttempts-1 || ctx.Err() != nil {
			return err
		}
		lastErr = err
		if waitErr := c.retry.backoff(ctx, attempt, nil); waitErr != nil {
			return waitErr
		}
	}
	if lastErr != nil {
		return lastErr
	}
	return fmt.Errorf("nereidlink: request %s %s failed without a response", method, path)
}

// roundTrip performs one HTTP exchange, returning the originating
// response (when available) alongside the error so the retry loop can
// honor Retry-After.
func (c *Client) roundTrip(ctx context.Context, method, path string, payload []byte, out any, idempotencyKey string, extra http.Header) (*http.Response, error) {
	var reader io.Reader
	if payload != nil {
		reader = bytes.NewReader(payload)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.URL(path), reader)
	if err != nil {
		return nil, fmt.Errorf("nereidlink: build request: %w", err)
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", c.userAgent)
	if idempotencyKey != "" {
		req.Header.Set(IdempotencyHeader, idempotencyKey)
	}
	for k, vs := range extra {
		for _, v := range vs {
			req.Header.Add(k, v)
		}
	}
	if c.creds != nil {
		if err := c.creds.Apply(ctx, req); err != nil {
			return nil, err
		}
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("nereidlink: %s %s: %w", method, path, err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return resp, decodeAPIError(resp)
	}
	if out != nil {
		if err := json.NewDecoder(resp.Body).Decode(out); err != nil && err != io.EOF {
			return resp, fmt.Errorf("nereidlink: decode %s %s response: %w", method, path, err)
		}
	}
	return resp, nil
}

// Get executes a GET request and decodes the result into out.
func (c *Client) Get(ctx context.Context, path string, out any, opts ...RequestOption) error {
	return c.Do(ctx, http.MethodGet, path, nil, out, opts...)
}

// Post executes a POST request.
func (c *Client) Post(ctx context.Context, path string, body, out any, opts ...RequestOption) error {
	return c.Do(ctx, http.MethodPost, path, body, out, opts...)
}

// Put executes a PUT request.
func (c *Client) Put(ctx context.Context, path string, body, out any, opts ...RequestOption) error {
	return c.Do(ctx, http.MethodPut, path, body, out, opts...)
}

// Patch executes a PATCH request.
func (c *Client) Patch(ctx context.Context, path string, body, out any, opts ...RequestOption) error {
	return c.Do(ctx, http.MethodPatch, path, body, out, opts...)
}

// Delete executes a DELETE request.
func (c *Client) Delete(ctx context.Context, path string, opts ...RequestOption) error {
	return c.Do(ctx, http.MethodDelete, path, nil, nil, opts...)
}

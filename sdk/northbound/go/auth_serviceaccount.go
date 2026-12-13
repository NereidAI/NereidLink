// Copyright (C) 2026 YIQISOFT
// SPDX-License-Identifier: Apache-2.0

package nlk

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"
)

// ServiceAccountCredential performs the OAuth2 client_credentials exchange
// at POST /v1/auth/token (ADR-0021) and caches the short-lived machine
// token. Renewal is lazy and lock-serialized: the package starts no
// background goroutine, and concurrent requests trigger at most one
// refresh. There is no refresh token; the client secret is presented again
// whenever the token needs renewing.
type ServiceAccountCredential struct {
	clientID     string
	clientSecret string
	tokenURL     string
	httpClient   *http.Client

	mu        sync.Mutex
	token     string
	expiresAt time.Time
	refreshAt time.Time
}

// NewServiceAccountCredential builds a machine credential against the
// platform's default token endpoint under baseURL.
func NewServiceAccountCredential(baseURL, clientID, clientSecret string, opts ...ServiceAccountOption) *ServiceAccountCredential {
	c := &ServiceAccountCredential{
		clientID:     clientID,
		clientSecret: clientSecret,
		tokenURL:     stringsTrimRight(baseURL) + tokenPath,
		httpClient:   http.DefaultClient,
	}
	for _, opt := range opts {
		opt(c)
	}
	return c
}

// ServiceAccountOption customizes a ServiceAccountCredential.
type ServiceAccountOption func(*ServiceAccountCredential)

// WithTokenURL overrides the token endpoint for proxy or test
// deployments.
func WithTokenURL(url string) ServiceAccountOption {
	return func(c *ServiceAccountCredential) { c.tokenURL = url }
}

// WithAuthHTTPClient injects the HTTP client used for token exchanges.
func WithAuthHTTPClient(h *http.Client) ServiceAccountOption {
	return func(c *ServiceAccountCredential) { c.httpClient = h }
}

// Apply implements CredentialProvider, refreshing the cached token first
// if it is at or past the 80% TTL threshold.
func (c *ServiceAccountCredential) Apply(ctx context.Context, req *http.Request) error {
	token, err := c.Token(ctx)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	return nil
}

// ExpiresAt implements CredentialProvider.
func (c *ServiceAccountCredential) ExpiresAt() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.expiresAt
}

// Token returns a valid access token, exchanging the client secret only
// when the cached token is absent or due for renewal.
func (c *ServiceAccountCredential) Token(ctx context.Context) (string, error) {
	c.mu.Lock()
	if c.token != "" && time.Now().Before(c.refreshAt) {
		token := c.token
		c.mu.Unlock()
		return token, nil
	}
	c.mu.Unlock()

	body, err := json.Marshal(map[string]string{
		"grant_type":    "client_credentials",
		"client_id":     c.clientID,
		"client_secret": c.clientSecret,
	})
	if err != nil {
		return "", fmt.Errorf("nereidlink: encode token request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.tokenURL, bytes.NewReader(body))
	if err != nil {
		return "", fmt.Errorf("nereidlink: build token request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		return "", fmt.Errorf("nereidlink: token exchange failed: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return "", decodeAPIError(resp)
	}

	var issued struct {
		AccessToken string `json:"access_token"`
		TokenType   string `json:"token_type"`
		ExpiresIn   int64  `json:"expires_in"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&issued); err != nil {
		return "", fmt.Errorf("nereidlink: decode token response: %w", err)
	}
	if issued.AccessToken == "" || issued.ExpiresIn <= 0 {
		return "", fmt.Errorf("nereidlink: token response missing access_token or expires_in")
	}

	now := time.Now()
	ttl := time.Duration(issued.ExpiresIn) * time.Second
	c.mu.Lock()
	c.token = issued.AccessToken
	c.expiresAt = now.Add(ttl)
	// Refresh at 80% of TTL so clock skew and a slow first request never
	// push an expired token onto the wire.
	c.refreshAt = now.Add(ttl * 4 / 5)
	c.mu.Unlock()

	return issued.AccessToken, nil
}

// tokenPath is the OAuth2 machine token endpoint.
//
//nolint:gosec // G101 false positive: a URL path fragment, not a credential.
const tokenPath = "/v1/auth/token"

// stringsTrimRight removes a single trailing slash without pulling the
// strings package into every file.
func stringsTrimRight(s string) string {
	if len(s) > 0 && s[len(s)-1] == '/' {
		return s[:len(s)-1]
	}
	return s
}

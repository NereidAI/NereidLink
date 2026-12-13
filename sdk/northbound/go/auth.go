// Copyright (C) 2026 YIQISOFT
// SPDX-License-Identifier: Apache-2.0

package nlk

import (
	"context"
	"net/http"
	"time"
)

// CredentialProvider attaches authentication material to an outgoing
// request. Implementations must be safe for concurrent use.
type CredentialProvider interface {
	// Apply sets the authentication header(s) on req, refreshing any
	// cached token first when necessary.
	Apply(ctx context.Context, req *http.Request) error
	// ExpiresAt reports when the currently held credential expires. The
	// zero time denotes a non-expiring credential (static bearer token or
	// user API key). The realtime package uses it to reconnect before a
	// WebSocket connection outlives its token.
	ExpiresAt() time.Time
}

// BearerCredential authenticates with a static interactive or machine
// access token in the Authorization header. It does not renew the token;
// use ServiceAccountCredential for unattended integrations.
type BearerCredential struct {
	AccessToken string
}

// Apply implements CredentialProvider.
func (c BearerCredential) Apply(_ context.Context, req *http.Request) error {
	req.Header.Set("Authorization", "Bearer "+c.AccessToken)
	return nil
}

// Token returns the static bearer token. It lets the realtime package use
// the same credential for the /ws upgrade query parameter.
func (c BearerCredential) Token(_ context.Context) (string, error) {
	return c.AccessToken, nil
}

// ExpiresAt implements CredentialProvider; a static token has no known
// expiry.
func (c BearerCredential) ExpiresAt() time.Time { return time.Time{} }

// APIKeyCredential authenticates REST calls with a user API key
// (ADR-0041). The /ws upgrade cannot accept API keys at GA, so clients
// needing real-time data must use ServiceAccountCredential.
type APIKeyCredential struct {
	Key string
}

// Apply implements CredentialProvider.
func (c APIKeyCredential) Apply(_ context.Context, req *http.Request) error {
	req.Header.Set("X-Api-Key", c.Key)
	return nil
}

// ExpiresAt implements CredentialProvider; API keys carry no client-known
// expiry.
func (c APIKeyCredential) ExpiresAt() time.Time { return time.Time{} }

// Compile-time interface checks.
var (
	_ CredentialProvider = BearerCredential{}
	_ CredentialProvider = APIKeyCredential{}
	_ CredentialProvider = (*ServiceAccountCredential)(nil)
)

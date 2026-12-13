// Copyright (C) 2026 YIQISOFT
// SPDX-License-Identifier: Apache-2.0

package nlk

import (
	"context"
	"net/http"

	"github.com/nereidai/nereidlink/sdk/northbound/go/gen"
)

// API returns the generated low-level client covering every OpenAPI
// operation (one method per operationId). The hand-written facades on
// Client wrap the most common ADR-0017 use cases; use this client for
// operations that do not yet have a curated method. Calls made through
// this client share the same HTTP transport, credentials and User-Agent
// as the facades, but not the safe-verb retry policy — retries remain a
// facade/core responsibility.
func (c *Client) API() *gen.ClientWithResponses { return c.api }

// newGeneratedClient builds the oapi-codegen client with the shared
// transport and a request editor that applies authentication and the
// User-Agent header.
func (c *Client) newGeneratedClient() error {
	api, err := gen.NewClientWithResponses(c.baseURL,
		gen.WithHTTPClient(c.httpClient),
		gen.WithRequestEditorFn(c.editGeneratedRequest),
	)
	if err != nil {
		return err
	}
	c.api = api
	return nil
}

// editGeneratedRequest is the request editor for generated calls.
func (c *Client) editGeneratedRequest(ctx context.Context, req *http.Request) error {
	req.Header.Set("User-Agent", c.userAgent)
	if c.creds != nil {
		return c.creds.Apply(ctx, req)
	}
	return nil
}

// failedResponse turns a buffered generated-client failure into an
// *APIError. A nil HTTP response means the exchange never reached the
// server (DNS, connection reset, timeout), which gets a distinct code so
// callers can distinguish transport outages from server rejections.
func failedResponse(httpResp *http.Response, body []byte) error {
	if httpResp == nil {
		return &APIError{
			HTTPStatus: 0,
			Code:       "NO_RESPONSE",
			Message:    "request failed without an HTTP response",
			Details:    map[string]any{},
		}
	}
	return decodeAPIErrorBytes(httpResp.StatusCode, body)
}

// Copyright (C) 2026 YIQISOFT
// SPDX-License-Identifier: Apache-2.0

package nlk

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
)

// Error codes shared by REST and the WebSocket endpoint. The set is
// append-only (ADR-0017); callers must treat unknown codes as generic
// failures rather than failing to decode them.
const (
	// CodeQuotaExceeded is returned by REST quota checks and by /ws when a
	// subscription would exceed the tenant subscription cap.
	CodeQuotaExceeded = "QUOTA_EXCEEDED"
	// CodeWSInvalidFrame reports malformed WebSocket control JSON.
	CodeWSInvalidFrame = "WS_INVALID_FRAME"
	// CodeWSUnsupportedSubscription reports an unknown resource, a missing
	// permission point, or a reserved control op that is not yet implemented.
	CodeWSUnsupportedSubscription = "WS_UNSUPPORTED_SUBSCRIPTION"
)

// APIError is the unified NereidLink error model. The server emits it as
// either {"error":{...}} (the standard REST envelope, writeRESTError) or
// flat {"code",...} on a few endpoints, and OAuth endpoints use
// {"error","error_description"}; decodeAPIError accepts all three.
type APIError struct {
	// HTTPStatus is the response status that carried the error.
	HTTPStatus int
	// Code is the global upper-snake-case machine code, e.g.
	// DEVICE_NOT_FOUND. It is stable across releases; new codes may be
	// added but existing semantics never change.
	Code string
	// Message is a human-readable description intended for logs, not for
	// user interfaces and not for programmatic branching.
	Message string
	// TraceID correlates the failure with server-side logs.
	TraceID string
	// Details carries optional structured context; it is never nil after
	// decoding.
	Details map[string]any
}

// Error implements the error interface.
func (e *APIError) Error() string {
	if e.TraceID != "" {
		return "nereidlink: " + e.Code + " (" + e.Message + ") trace=" + e.TraceID
	}
	return "nereidlink: " + e.Code + " (" + e.Message + ")"
}

// IsCode reports whether err is an *APIError with the given code.
func IsCode(err error, code string) bool {
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		return apiErr.Code == code
	}
	return false
}

// errorBody mirrors the inner object of components/schemas/Error.
type errorBody struct {
	Code     string         `json:"code"`
	Message  string         `json:"message"`
	TraceID  string         `json:"trace_id"`
	Details  map[string]any `json:"details"`
	Error    string         `json:"error"`
	ErrorDes string         `json:"error_description"`
}

// wrappedErrorBody matches the standard REST envelope {"error":{...}}.
type wrappedErrorBody struct {
	Error errorBody `json:"error"`
}

// decodeAPIError reads a non-2xx response body and converts it into an
// *APIError. The body is always fully consumed so the underlying
// connection can be reused.
func decodeAPIError(resp *http.Response) *APIError {
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBodyBytes))
	return decodeAPIErrorBytes(resp.StatusCode, raw)
}

// decodeAPIErrorBytes converts an already-buffered non-2xx body into an
// *APIError. It is shared by the transport core and the generated-layer
// facades, whose response types expose the body as []byte.
func decodeAPIErrorBytes(status int, raw []byte) *APIError {
	apiErr := &APIError{
		HTTPStatus: status,
		Details:    map[string]any{},
	}

	var wrapped wrappedErrorBody
	if err := json.Unmarshal(raw, &wrapped); err == nil &&
		(wrapped.Error.Code != "" || wrapped.Error.Error != "") {
		applyErrorBody(apiErr, wrapped.Error)
	} else {
		var flat errorBody
		if err := json.Unmarshal(raw, &flat); err == nil &&
			(flat.Code != "" || flat.Error != "") {
			applyErrorBody(apiErr, flat)
		}
	}

	if apiErr.Code == "" {
		apiErr.Code = "HTTP_" + strconv.Itoa(status)
		if apiErr.Message == "" {
			apiErr.Message = truncate(string(raw), 512)
		}
	}
	return apiErr
}

// applyErrorBody maps every documented error-body shape onto apiErr.
func applyErrorBody(apiErr *APIError, body errorBody) {
	// OAuth2 error responses use "error" as the code and
	// "error_description" as the message.
	if body.Code == "" && body.Error != "" {
		body.Code = body.Error
	}
	if body.Message == "" && body.ErrorDes != "" {
		body.Message = body.ErrorDes
	}
	apiErr.Code = body.Code
	apiErr.Message = body.Message
	apiErr.TraceID = body.TraceID
	if body.Details != nil {
		apiErr.Details = body.Details
	}
}

// maxErrorBodyBytes bounds memory spent on an unexpected error payload.
const maxErrorBodyBytes = 1 << 20

// truncate returns s shortened to n bytes with an ellipsis marker.
func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

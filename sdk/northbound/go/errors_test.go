// Copyright (C) 2026 YIQISOFT
// SPDX-License-Identifier: Apache-2.0

package nlk

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestDecodeAPIErrorEnvelope(t *testing.T) {
	body := `{"error":{"code":"DEVICE_NOT_FOUND","message":"no such device","trace_id":"tr-1","details":{"id":"x"}}}`
	resp := &http.Response{
		StatusCode: http.StatusNotFound,
		Body:       io.NopCloser(strings.NewReader(body)),
	}
	err := decodeAPIError(resp)
	if err.Code != "DEVICE_NOT_FOUND" || err.Message != "no such device" ||
		err.TraceID != "tr-1" || err.HTTPStatus != 404 || err.Details["id"] != "x" {
		t.Fatalf("decoded envelope mismatch: %+v", err)
	}
	if !IsCode(err, "DEVICE_NOT_FOUND") || IsCode(err, "OTHER") {
		t.Fatal("IsCode did not classify the APIError")
	}
}

func TestDecodeAPIErrorFlat(t *testing.T) {
	body := `{"code":"AUTH_EXPIRED","message":"token expired","trace_id":"tr-2"}`
	resp := &http.Response{
		StatusCode: http.StatusUnauthorized,
		Body:       io.NopCloser(strings.NewReader(body)),
	}
	err := decodeAPIError(resp)
	if err.Code != "AUTH_EXPIRED" || err.TraceID != "tr-2" || err.Details == nil {
		t.Fatalf("flat decode mismatch: %+v", err)
	}
}

func TestDecodeAPIErrorOAuth(t *testing.T) {
	body := `{"error":"invalid_client","error_description":"unknown client id"}`
	resp := &http.Response{
		StatusCode: http.StatusUnauthorized,
		Body:       io.NopCloser(strings.NewReader(body)),
	}
	err := decodeAPIError(resp)
	if err.Code != "invalid_client" || err.Message != "unknown client id" {
		t.Fatalf("oauth decode mismatch: %+v", err)
	}
}

func TestDecodeAPIErrorNonJSON(t *testing.T) {
	resp := &http.Response{
		Status:     "502 Bad Gateway",
		StatusCode: http.StatusBadGateway,
		Body:       io.NopCloser(strings.NewReader("upstream down")),
	}
	err := decodeAPIError(resp)
	if err.Code != "HTTP_502" {
		t.Fatalf("fallback code mismatch: %q", err.Code)
	}
	if !strings.Contains(err.Message, "upstream down") {
		t.Fatalf("fallback message mismatch: %q", err.Message)
	}
}

func TestIsCodeWrapsErrors(t *testing.T) {
	base := &APIError{Code: "QUOTA_EXCEEDED"}
	wrapped := errors.Join(base, errors.New("outer"))
	if !IsCode(wrapped, CodeQuotaExceeded) {
		t.Fatal("IsCode must traverse wrapped errors")
	}
	if IsCode(errors.New("plain"), CodeQuotaExceeded) {
		t.Fatal("a plain error must not match a code")
	}
}

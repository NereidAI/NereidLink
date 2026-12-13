// Copyright (C) 2026 YIQISOFT
// SPDX-License-Identifier: Apache-2.0

// Package contract holds opt-in black-box tests that exercise the
// northbound SDK against a real NereidLink deployment (the docker-compose
// backend plus a locally started serve process, or any reachable
// platform). They never run in ordinary CI without infrastructure:
//
//	NL_TEST_BASE_URL      e.g. http://127.0.0.1:8080
//	NL_TEST_TENANT        tenant UUID the service account belongs to
//	NL_TEST_CLIENT_ID     service-account client id (sa_...)
//	NL_TEST_CLIENT_SECRET service-account secret
//
// Provision the account once through an interactive console session and
// grant it the scopes under test. Because scopes are deployment-specific,
// a 403 or WS_UNSUPPORTED_SUBSCRIPTION is a valid contract outcome: it
// proves authentication and the error vocabulary work. Only failed
// authentication, broken envelopes or protocol violations fail the run.
package contract

import (
	"context"
	"errors"
	"net/http"
	"os"
	"testing"
	"time"

	nlk "github.com/nereidai/nereidlink/sdk/northbound/go"
	"github.com/nereidai/nereidlink/sdk/northbound/go/realtime"
)

type env struct {
	baseURL      string
	tenant       string
	clientID     string
	clientSecret string
}

func loadEnv(t *testing.T) env {
	t.Helper()
	e := env{
		baseURL:      os.Getenv("NL_TEST_BASE_URL"),
		tenant:       os.Getenv("NL_TEST_TENANT"),
		clientID:     os.Getenv("NL_TEST_CLIENT_ID"),
		clientSecret: os.Getenv("NL_TEST_CLIENT_SECRET"),
	}
	if e.baseURL == "" || e.clientID == "" || e.clientSecret == "" {
		t.Skip("set NL_TEST_BASE_URL, NL_TEST_CLIENT_ID and NL_TEST_CLIENT_SECRET to run contract tests")
	}
	return e
}

func newClient(t *testing.T, e env) *nlk.Client {
	t.Helper()
	client, err := nlk.NewClient(e.baseURL,
		nlk.WithTenant(e.tenant),
		nlk.WithCredentials(nlk.NewServiceAccountCredential(
			e.baseURL, e.clientID, e.clientSecret)),
	)
	if err != nil {
		t.Fatalf("new client: %v", err)
	}
	return client
}

// TestServiceAccountTokenExchange verifies the client_credentials flow
// end to end; every other test depends on this contract holding.
func TestServiceAccountTokenExchange(t *testing.T) {
	e := loadEnv(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	good := nlk.NewServiceAccountCredential(e.baseURL, e.clientID, e.clientSecret)
	token, err := good.Token(ctx)
	if err != nil {
		t.Fatalf("token exchange failed: %v", err)
	}
	if token == "" {
		t.Fatal("empty access token")
	}
	if good.ExpiresAt().IsZero() {
		t.Fatal("ExpiresAt must be populated after exchange")
	}

	bad := nlk.NewServiceAccountCredential(e.baseURL, e.clientID, "wrong-secret")
	if _, err := bad.Token(ctx); err == nil {
		t.Fatal("wrong secret must fail")
	} else if !nlk.IsCode(err, "invalid_client") {
		// OAuth error vocabulary per the integration spec.
		t.Fatalf("wrong-secret error = %v, want code invalid_client", err)
	}
}

// TestHealthzIsPublicReachable confirms the platform is up and the SDK
// transport works against a public endpoint.
func TestHealthzIsPublicReachable(t *testing.T) {
	e := loadEnv(t)
	resp, err := http.Get(e.baseURL + "/healthz")
	if err != nil {
		t.Fatalf("healthz: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("healthz status = %d", resp.StatusCode)
	}
}

// TestRESTErrorEnvelopeOnUnknownDevice asserts the unified error model:
// a random UUID cannot exist, so the response must be a typed APIError
// carrying a machine code regardless of the deployment's data.
func TestRESTErrorEnvelopeOnUnknownDevice(t *testing.T) {
	e := loadEnv(t)
	client := newClient(t, e)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	const unknown = "00000000-0000-4000-8000-0000000000ff"
	_, err := client.GetDevice(ctx, unknown)
	if err == nil {
		t.Fatal("unknown device must not resolve")
	}
	var apiErr *nlk.APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("error is not *APIError: %v", err)
	}
	if apiErr.Code == "" || apiErr.HTTPStatus == 0 {
		t.Fatalf("APIError missing code/status: %+v", apiErr)
	}
}

// TestListDevicesContract validates the pagination envelope and the
// no-null-arrays invariant. A scope-less account may answer 403, which
// still must arrive as a typed APIError.
func TestListDevicesContract(t *testing.T) {
	e := loadEnv(t)
	client := newClient(t, e)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	page, err := client.ListDevices(ctx, nlk.DeviceListFilter{Page: 1, PageSize: 10})
	if err != nil {
		var apiErr *nlk.APIError
		if !errors.As(err, &apiErr) {
			t.Fatalf("untyped error: %v", err)
		}
		if apiErr.HTTPStatus != http.StatusForbidden {
			t.Fatalf("unexpected status %d: %v", apiErr.HTTPStatus, err)
		}
		t.Skipf("service account lacks device read scope: %s", apiErr.Code)
	}
	if page.Items == nil {
		t.Fatal("items must be a non-nil slice even when empty")
	}
	if page.Page != 1 || page.PageSize != 10 {
		t.Fatalf("echoed pagination mismatch: %+v", page)
	}
	if page.TotalPages < 0 {
		t.Fatal("negative total pages")
	}
}

// TestWebSocketAuthAndSubscriptionContract opens the real /ws channel.
// A permission rejection is acceptable, but the upgrade must succeed and
// an error must arrive as a typed error frame through the hook.
func TestWebSocketAuthAndSubscriptionContract(t *testing.T) {
	e := loadEnv(t)
	if e.tenant == "" {
		t.Skip("NL_TEST_TENANT is required for WebSocket contract tests")
	}
	creds := nlk.NewServiceAccountCredential(
		e.baseURL, e.clientID, e.clientSecret)

	errorCh := make(chan realtime.Frame, 4)
	rt, err := realtime.NewClient(e.baseURL, creds,
		realtime.WithBackoff(200*time.Millisecond, time.Second),
		realtime.WithOnError(func(f realtime.Frame) {
			errorCh <- f
		}),
	)
	if err != nil {
		t.Fatalf("new realtime client: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	runDone := make(chan struct{})
	go func() {
		_ = rt.Run(ctx)
		close(runDone)
	}()
	defer func() {
		cancel()
		_ = rt.Close()
		<-runDone
	}()

	frames, err := rt.Subscribe("contract-telemetry", realtime.Resource{
		Type:   realtime.ResourceTelemetry,
		Tenant: e.tenant,
	})
	if err != nil {
		t.Fatalf("subscribe: %v", err)
	}

	select {
	case f := <-frames:
		if f.Type != realtime.ResourceTelemetry {
			t.Fatalf("unexpected frame type %q", f.Type)
		}
	case f := <-errorCh:
		// Permission rejection is a valid contract outcome; anything
		// else means the wire vocabulary drifted.
		if f.Code != realtime.CodeUnsupportedSubscription &&
			f.Code != realtime.CodeQuotaExceeded {
			t.Fatalf("unexpected WS error code %q: %s", f.Code, f.Message)
		}
	case <-time.After(5 * time.Second):
		// No traffic and no rejection: acceptable on an idle tenant,
		// but the connection must be open.
		if !rt.Connected() {
			t.Fatal("no frame and connection is not open")
		}
	}
}

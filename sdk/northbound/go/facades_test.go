// Copyright (C) 2026 YIQISOFT
// SPDX-License-Identifier: Apache-2.0

package nlk

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/nereidai/nereidlink/sdk/northbound/go/gen"
)

const testTenant = "11111111-1111-4111-8111-111111111111"
const testDevice = "22222222-2222-4222-8222-222222222222"
const testAlarm = "33333333-3333-4333-8333-333333333333"

// newFacadeServer returns a canned-JSON server plus the client built on
// top of it. handler receives every request for path-specific assertions.
func newFacadeServer(t *testing.T, handler http.HandlerFunc) (*Client, *httptest.Server) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer machine" {
			t.Errorf("missing bearer header on %s: %q", r.URL.Path, r.Header.Get("Authorization"))
		}
		handler(w, r)
	}))
	t.Cleanup(srv.Close)
	client, err := NewClient(srv.URL,
		WithTenant(testTenant),
		WithCredentials(BearerCredential{AccessToken: "machine"}))
	if err != nil {
		t.Fatal(err)
	}
	return client, srv
}

func writeJSON(t *testing.T, w http.ResponseWriter, status int, v any) {
	t.Helper()
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func TestFacadeRequiresTenant(t *testing.T) {
	client, err := NewClient("http://example.com",
		WithCredentials(BearerCredential{AccessToken: "t"}))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.ListDevices(context.Background(), DeviceListFilter{}); err == nil {
		t.Fatal("facade without WithTenant must fail")
	}
	if _, err := client.GetDevice(context.Background(), "not-a-uuid"); err == nil {
		t.Fatal("invalid device uuid must fail")
	}
}

func TestListDevicesFacade(t *testing.T) {
	client, _ := newFacadeServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("page") != "2" || r.URL.Query().Get("page_size") != "50" {
			t.Errorf("pagination query = %q", r.URL.RawQuery)
		}
		writeJSON(t, w, http.StatusOK, map[string]any{
			"items": []map[string]any{
				{"canonical_name": "dev-1"},
				{"canonical_name": "dev-2"},
			},
			"total": 2, "page": 2, "page_size": 50, "total_pages": 1,
		})
	})

	page, err := client.ListDevices(context.Background(), DeviceListFilter{Page: 2, PageSize: 50})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 2 || page.Items[0].CanonicalName != "dev-1" ||
		page.Total != 2 || page.TotalPages != 1 {
		t.Fatalf("decoded page mismatch: %+v", page)
	}
}

func TestGetDeviceNotFoundTranslatesToAPIError(t *testing.T) {
	client, _ := newFacadeServer(t, func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(t, w, http.StatusNotFound, map[string]any{
			"error": map[string]any{
				"code": "DEVICE_NOT_FOUND", "message": "gone", "trace_id": "tr-1",
			},
		})
	})

	_, err := client.GetDevice(context.Background(), testDevice)
	if !IsCode(err, "DEVICE_NOT_FOUND") {
		t.Fatalf("want DEVICE_NOT_FOUND, got %v", err)
	}
}

func TestSendCommandFacade(t *testing.T) {
	client, srv := newFacadeServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method = %s", r.Method)
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if body["name"] != "set-mode" {
			t.Errorf("command body = %+v", body)
		}
		writeJSON(t, w, http.StatusOK, map[string]any{
			"command_id": testDevice, "status": "DELIVERED",
		})
	})
	_ = srv

	result, err := client.SendCommand(context.Background(), testDevice, "set-mode", CommandOptions{
		Params:    map[string]any{"mode": "fast"},
		Direction: "write",
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != "DELIVERED" {
		t.Fatalf("command result = %+v", result)
	}
}

func TestAlarmFacades(t *testing.T) {
	acked := false
	client, _ := newFacadeServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/tenants/"+testTenant+"/alarms":
			writeJSON(t, w, http.StatusOK, map[string]any{
				"items": []map[string]any{
					{"alarm_id": testAlarm, "state": "ACTIVE", "severity": "MAJOR"},
				},
				"total": 1, "page": 1, "page_size": 20, "total_pages": 1,
			})
		case r.Method == http.MethodPost && r.URL.Path == "/v1/tenants/"+testTenant+"/alarms/"+testAlarm+"/ack":
			acked = true
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodGet && r.URL.Path == "/v1/tenants/"+testTenant+"/alarms/"+testAlarm+"/comments":
			writeJSON(t, w, http.StatusOK, []map[string]any{{"comment": "seen"}})
		default:
			t.Errorf("unexpected route %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})

	page, err := client.ListAlarms(context.Background(), AlarmFilter{Severity: "MAJOR"})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 1 || page.Items[0].AlarmId.String() != testAlarm {
		t.Fatalf("alarm page mismatch: %+v", page)
	}
	if err := client.AckAlarm(context.Background(), testAlarm); err != nil {
		t.Fatal(err)
	}
	if !acked {
		t.Fatal("ack endpoint was not called")
	}
	comments, err := client.ListAlarmComments(context.Background(), testAlarm)
	if err != nil || len(comments) != 1 {
		t.Fatalf("comments = %v err = %v", comments, err)
	}
}

func TestShadowFacades(t *testing.T) {
	client, _ := newFacadeServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			writeJSON(t, w, http.StatusOK, map[string]any{
				"device_id": testDevice, "desired": map[string]any{"a": 1},
				"reported": map[string]any{}, "in_sync": false,
			})
		case http.MethodPut:
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			state, ok := body["state"].(map[string]any)
			if !ok || state["mode"] != "fast" {
				t.Errorf("desired body = %+v", body)
			}
			writeJSON(t, w, http.StatusOK, map[string]any{
				"device_id": testDevice, "desired": state, "reported": map[string]any{},
			})
		}
	})

	shadow, err := client.GetShadow(context.Background(), testDevice)
	if err != nil || shadow.InSync || shadow.DeviceId.String() != testDevice {
		t.Fatalf("shadow = %+v err = %v", shadow, err)
	}
	updated, err := client.UpdateDesired(context.Background(), testDevice, map[string]any{"mode": "fast"})
	if err != nil || updated.Desired["mode"] != "fast" {
		t.Fatalf("updated shadow = %+v err = %v", updated, err)
	}
}

func TestAttributeAndProfileFacades(t *testing.T) {
	client, _ := newFacadeServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/tenants/" + testTenant + "/devices/" + testDevice + "/attributes":
			if r.Method == http.MethodGet {
				writeJSON(t, w, http.StatusOK, []map[string]any{{"key": "k", "scope": "CLIENT"}})
				return
			}
			w.WriteHeader(http.StatusOK)
		case "/v1/tenants/" + testTenant + "/profiles":
			writeJSON(t, w, http.StatusOK, []map[string]any{{"name": "p-1"}})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	attrs, err := client.ListAttributes(context.Background(), testDevice)
	if err != nil || len(attrs) != 1 || attrs[0].Key != "k" {
		t.Fatalf("attributes = %+v err = %v", attrs, err)
	}
	if err := client.PutAttribute(context.Background(), testDevice, gen.DeviceAttributeWrite{
		Key: "k", Scope: "CLIENT", Value: "v",
	}); err != nil {
		t.Fatal(err)
	}
	profiles, err := client.ListProfiles(context.Background())
	if err != nil || len(profiles) != 1 || profiles[0].Name != "p-1" {
		t.Fatalf("profiles = %+v err = %v", profiles, err)
	}
}

func TestTelemetryFacade(t *testing.T) {
	client, _ := newFacadeServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("key") != "temperature" {
			t.Errorf("key filter = %q", r.URL.Query().Get("key"))
		}
		writeJSON(t, w, http.StatusOK, map[string]any{
			"items": []map[string]any{{"measurement_key": "temperature", "v_double": 1.5}},
			"total": 1, "page": 1, "page_size": 20, "total_pages": 1,
		})
	})

	page, err := client.ListDeviceTelemetry(context.Background(), testDevice, TelemetryFilter{Key: "temperature"})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 1 || page.Items[0].MeasurementKey != "temperature" {
		t.Fatalf("telemetry page = %+v", page)
	}
}

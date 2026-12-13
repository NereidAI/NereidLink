// Copyright (C) 2026 YIQISOFT
// SPDX-License-Identifier: Apache-2.0

package gatewayapi

import (
	"regexp"
	"strings"
	"testing"

	apidocs "github.com/nereidai/nereidlink/docs/api"
)

// TestWSContractMatchesSpec is the drift guard for the /ws wire contract.
// The OpenAPI description is the externally documented protocol, while the
// constants below are what the server actually accepts: a resource shipped
// in code but missing from the spec (model_inventory once was), or a
// control op whose implementation status is misstated, must fail CI here
// instead of being discovered by an external integrator.
func TestWSContractMatchesSpec(t *testing.T) {
	raw, err := apidocs.Spec()
	if err != nil {
		t.Fatalf("load embedded openapi spec: %v", err)
	}
	spec := string(raw)

	start := strings.Index(spec, "  /ws:")
	if start < 0 {
		t.Fatal("spec has no /ws path")
	}
	// The next top-level path ends the /ws block without depending on any
	// particular operation length.
	end := strings.Index(spec[start+8:], "\n  /")
	var wsSection string
	if end < 0 {
		wsSection = spec[start:]
	} else {
		wsSection = spec[start : start+8+end]
	}

	// Every resource type accepted by serveWS must be documented, including
	// tenant-scoped resources whose devices filter is ignored.
	resources := []string{
		ResourceTelemetry,
		ResourcePresence,
		ResourceAlarm,
		ResourceNotification,
		ResourceCommandTask,
		ResourceProbeTask,
		ResourceOTATask,
		ResourceDeviceEvent,
		ResourceConnector,
		ResourceModelInventory,
		ResourceSecretBinding,
		ResourceMember,
		ResourceAttribute,
		ResourceShadow,
	}
	for _, resource := range resources {
		// Word-boundary match so the JSON example (quoted) and the prose
		// (backticked or bare) all count as documentation.
		pattern := regexp.MustCompile(`\b` + regexp.QuoteMeta(resource) + `\b`)
		if !pattern.MatchString(wsSection) {
			t.Errorf("WS resource %q is accepted by the server but not documented in the /ws spec section", resource)
		}
	}

	// Every reserved control op must be named, and the GA implementation
	// status must be stated explicitly so clients cannot assume resume,
	// unsubscribe or reauth work.
	for _, op := range []string{OpSubscribe, OpUnsubscribe, OpResume, OpReauth} {
		if !strings.Contains(wsSection, `"op":"`+op+`"`) {
			t.Errorf("control op %q missing from the /ws spec frame examples", op)
		}
	}
	if !strings.Contains(wsSection, "Implementation status") ||
		!strings.Contains(wsSection, "only `subscribe` is processed") {
		t.Error("the /ws spec must state the GA implementation status (only subscribe is processed)")
	}
	for _, reserved := range []string{OpUnsubscribe, OpResume, OpReauth} {
		if !strings.Contains(wsSection, "`"+reserved+"`") {
			t.Errorf("reserved op %q must be documented with its implementation status", reserved)
		}
	}

	// Error frames reuse the global error vocabulary; every WS error code
	// the server can emit must appear somewhere in the published spec.
	for _, code := range []string{
		ErrorCodeInvalidFrame,
		ErrorCodeUnsupportedSubscription,
		ErrorCodeQuotaExceeded,
	} {
		if !strings.Contains(spec, code) {
			t.Errorf("WS error code %q is emitted by the server but absent from the openapi spec", code)
		}
	}
}

// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

// Regression tests for Service selector scoping. The nats and postgresql
// pods carry the same app.kubernetes.io/name+instance labels as the app
// pods, so a backend Service selector without the component label also
// matches dependency pods. Named target ports hide this today (no
// matching port on those containers), but the selector must stay correct
// regardless of future port changes. Render tests skip without helm.
package nereidlink_test

import (
	"os/exec"
	"testing"
)

const selectorBaseValues = `
blob:
  endpoint: "seaweedfs.svc.cluster.local:8333"
  accessKey: "test-access-key"
  secretKey: "test-secret-key"
`

// serviceSelector extracts the spec.selector map of the named Service.
func serviceSelector(t *testing.T, docs []map[string]any, name string) map[string]any {
	t.Helper()
	for _, doc := range docs {
		if doc["kind"] != "Service" {
			continue
		}
		meta, _ := doc["metadata"].(map[string]any)
		if meta["name"] != name {
			continue
		}
		spec, _ := doc["spec"].(map[string]any)
		selector, _ := spec["selector"].(map[string]any)
		return selector
	}
	t.Fatalf("Service %q not found", name)
	return nil
}

func TestBackendServicesScopeToAppComponent(t *testing.T) {
	if _, err := exec.LookPath("helm"); err != nil {
		t.Skip("helm binary not available")
	}

	docs := renderChart(t, selectorBaseValues)

	for _, name := range []string{"nereidlink", "nereidlink-mqtt"} {
		selector := serviceSelector(t, docs, name)
		if selector["app.kubernetes.io/component"] != "app" {
			t.Fatalf("Service %q selector = %v, want component=app", name, selector)
		}
		if selector["app.kubernetes.io/name"] != "nereidlink" {
			t.Fatalf("Service %q lost its name label: %v", name, selector)
		}
	}
}

func TestDependencyServicesKeepTheirOwnComponent(t *testing.T) {
	if _, err := exec.LookPath("helm"); err != nil {
		t.Skip("helm binary not available")
	}

	docs := renderChart(t, selectorBaseValues)

	cases := map[string]string{
		"nereidlink-nats":       "nats",
		"nereidlink-postgresql": "postgresql",
	}
	for name, component := range cases {
		selector := serviceSelector(t, docs, name)
		if selector["app.kubernetes.io/component"] != component {
			t.Fatalf("Service %q selector = %v, want component=%s", name, selector, component)
		}
	}
}

func TestDeploymentSelectorStaysImmutableShape(t *testing.T) {
	if _, err := exec.LookPath("helm"); err != nil {
		t.Skip("helm binary not available")
	}

	docs := renderChart(t, selectorBaseValues)

	for _, doc := range docs {
		if doc["kind"] != "Deployment" {
			continue
		}
		spec, _ := doc["spec"].(map[string]any)
		selector, _ := spec["selector"].(map[string]any)
		matchLabels, _ := selector["matchLabels"].(map[string]any)
		if _, ok := matchLabels["app.kubernetes.io/component"]; ok {
			t.Fatal("Deployment selector must stay name+instance only: " +
				"adding component is an immutable-field change that breaks helm upgrade")
		}
	}
}

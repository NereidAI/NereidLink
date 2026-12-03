// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

// Regression tests for the database connection ceiling. The bundled
// TimescaleDB image defaults to max_connections=25, while pgx allows up to
// max(4, NumCPU) connections per process: two app pods on multi-core nodes
// exhaust the user slots (SQLSTATE 53300). The chart must (1) raise the
// bundled server ceiling through postgres args and (2) cap the app pool via
// the non-sensitive ConfigMap. Render tests skip without the helm binary.
package nereidlink_test

import (
	"os/exec"
	"strings"
	"testing"
)

const poolBaseValues = `
blob:
  endpoint: "seaweedfs.svc.cluster.local:8333"
  accessKey: "test-access-key"
  secretKey: "test-secret-key"
`

// findStatefulSetContainer returns the first container spec in the named
// StatefulSet, or fails the test.
func findStatefulSetContainer(t *testing.T, docs []map[string]any, name string) map[string]any {
	t.Helper()
	for _, doc := range docs {
		if doc["kind"] != "StatefulSet" {
			continue
		}
		meta, _ := doc["metadata"].(map[string]any)
		if meta["name"] != name {
			continue
		}
		spec, _ := doc["spec"].(map[string]any)
		template, _ := spec["template"].(map[string]any)
		podSpec, _ := template["spec"].(map[string]any)
		containers, _ := podSpec["containers"].([]any)
		if len(containers) == 0 {
			t.Fatalf("StatefulSet %q has no containers", name)
		}
		container, _ := containers[0].(map[string]any)
		return container
	}
	t.Fatalf("StatefulSet %q not found", name)
	return nil
}

// configMapBase returns the rendered 10-base.yaml content.
func configMapBase(t *testing.T, docs []map[string]any) string {
	t.Helper()
	for _, doc := range docs {
		if doc["kind"] != "ConfigMap" {
			continue
		}
		data, _ := doc["data"].(map[string]any)
		if base, ok := data["10-base.yaml"].(string); ok {
			return base
		}
	}
	t.Fatal("ConfigMap with 10-base.yaml not found")
	return ""
}

func TestBundledPostgresRendersConnectionCeilings(t *testing.T) {
	if _, err := exec.LookPath("helm"); err != nil {
		t.Skip("helm binary not available")
	}

	docs := renderChart(t, poolBaseValues)

	container := findStatefulSetContainer(t, docs, "nereidlink-postgresql")
	args, _ := container["args"].([]any)
	var joined strings.Builder
	for _, a := range args {
		joined.WriteString(a.(string))
		joined.WriteString(" ")
	}
	if !strings.Contains(joined.String(), "max_connections=60") {
		t.Fatalf("bundled postgres args = %v, want a max_connections=60 flag", args)
	}

	base := configMapBase(t, docs)
	if !strings.Contains(base, "pool_max_conns: 10") {
		t.Fatalf("ConfigMap missing pool_max_conns: 10, got:\n%s", base)
	}
}

func TestBundledPostgresZeroCeilingRendersNoArgs(t *testing.T) {
	if _, err := exec.LookPath("helm"); err != nil {
		t.Skip("helm binary not available")
	}

	values := poolBaseValues + `
postgresql:
  maxConnections: 0
  poolMaxConns: 0
`
	docs := renderChart(t, values)

	container := findStatefulSetContainer(t, docs, "nereidlink-postgresql")
	if _, present := container["args"]; present {
		t.Fatalf("maxConnections=0 must render no args, got %v", container["args"])
	}

	base := configMapBase(t, docs)
	if !strings.Contains(base, "pool_max_conns: 0") {
		t.Fatalf("poolMaxConns=0 must render the pgx-default sentinel, got:\n%s", base)
	}
}

func TestPoolCapRendersInCNPGMode(t *testing.T) {
	if _, err := exec.LookPath("helm"); err != nil {
		t.Skip("helm binary not available")
	}

	// The app-side pool cap is independent of who runs PostgreSQL; the
	// CNPG topology has no bundled StatefulSet but the same ConfigMap.
	values := poolBaseValues + `
postgresql:
  mode: cnpg
`
	docs := renderChart(t, values)

	for _, doc := range docs {
		if doc["kind"] == "StatefulSet" {
			meta, _ := doc["metadata"].(map[string]any)
			if strings.HasPrefix(meta["name"].(string), "nereidlink-postgresql") {
				t.Fatal("bundled PostgreSQL StatefulSet must not render in cnpg mode")
			}
		}
	}
	if base := configMapBase(t, docs); !strings.Contains(base, "pool_max_conns: 10") {
		t.Fatalf("CNPG mode must still cap the app pool, got:\n%s", base)
	}
}

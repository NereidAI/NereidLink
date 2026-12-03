// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

// Regression tests for the optional CNPG ImageCatalog integration. Third-party
// operand images such as timescale/timescaledb-ha use tags that do not begin
// with the PostgreSQL major version (e.g. pg16.16-ts2.32.2), so CNPG cannot
// auto-detect the major and the chart must render an ImageCatalog plus an
// imageCatalogRef instead of a bare imageName. The render tests skip without
// the helm binary, mirroring the ingress suite.
package nereidlink_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// catalogImage models one ImageCatalog spec.images entry.
type catalogImage struct {
	Major int    `yaml:"major"`
	Image string `yaml:"image"`
}

// renderedImageCatalog models the rendered ImageCatalog document.
type renderedImageCatalog struct {
	Kind     string `yaml:"kind"`
	Metadata struct {
		Name string `yaml:"name"`
	} `yaml:"metadata"`
	Spec struct {
		Images []catalogImage `yaml:"images"`
	} `yaml:"spec"`
}

// catalogRef models Cluster.spec.imageCatalogRef.
type catalogRef struct {
	APIGroup string `yaml:"apiGroup"`
	Kind     string `yaml:"kind"`
	Name     string `yaml:"name"`
	Major    int    `yaml:"major"`
}

// renderedCNPGCluster models the rendered CNPG Cluster document.
type renderedCNPGCluster struct {
	Kind     string `yaml:"kind"`
	Metadata struct {
		Name string `yaml:"name"`
	} `yaml:"metadata"`
	Spec struct {
		ImageName          string          `yaml:"imageName"`
		ImageCatalogRef    *catalogRef     `yaml:"imageCatalogRef"`
		Instances          int             `yaml:"instances"`
		PodSecurityContext *podSecurityCtx `yaml:"podSecurityContext"`
	} `yaml:"spec"`
}

// podSecurityCtx models the corev1 PodSecurityContext fields the chart
// exposes for operand images whose postgres uid is not CNPG's 26.
type podSecurityCtx struct {
	RunAsUser  *int64 `yaml:"runAsUser"`
	RunAsGroup *int64 `yaml:"runAsGroup"`
	FSGroup    *int64 `yaml:"fsGroup"`
}

const cnpgRenderValues = `
blob:
  endpoint: "seaweedfs.svc.cluster.local:8333"
  accessKey: "test-access-key"
  secretKey: "test-secret-key"
postgresql:
  mode: cnpg
`

const cnpgCatalogRenderValues = cnpgRenderValues + `
  cnpg:
    image:
      registry: docker.io
      repository: timescale/timescaledb-ha
      tag: pg16.16-ts2.32.2
    imageCatalog:
      enabled: true
      major: 16
`

// renderChart templates the chart and returns every non-empty YAML document.
func renderChart(t *testing.T, values string) []map[string]any {
	t.Helper()
	valuesFile := writeValues(t, values)
	cmd := exec.Command("helm", "template", "nereidlink", ".", "-f", valuesFile)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("helm template failed: %v\n%s", err, out)
	}

	var docs []map[string]any
	for _, doc := range strings.Split(string(out), "\n---\n") {
		if strings.TrimSpace(doc) == "" {
			continue
		}
		var parsed map[string]any
		if err := yaml.Unmarshal([]byte(doc), &parsed); err != nil {
			t.Fatalf("unmarshal rendered document: %v\n%s", err, doc)
		}
		docs = append(docs, parsed)
	}
	return docs
}

// findCNPGCluster unmarshals the Cluster document out of rendered docs.
func findCNPGCluster(t *testing.T, docs []map[string]any) renderedCNPGCluster {
	t.Helper()
	for _, doc := range docs {
		if doc["kind"] != "Cluster" {
			continue
		}
		raw, err := yaml.Marshal(doc)
		if err != nil {
			t.Fatal(err)
		}
		var cluster renderedCNPGCluster
		if err := yaml.Unmarshal(raw, &cluster); err != nil {
			t.Fatal(err)
		}
		return cluster
	}
	t.Fatal("no CNPG Cluster document found in rendered manifests")
	return renderedCNPGCluster{}
}

// findImageCatalog unmarshals the ImageCatalog document, or returns false when
// the chart did not render one.
func findImageCatalog(t *testing.T, docs []map[string]any) (renderedImageCatalog, bool) {
	t.Helper()
	for _, doc := range docs {
		if doc["kind"] != "ImageCatalog" {
			continue
		}
		raw, err := yaml.Marshal(doc)
		if err != nil {
			t.Fatal(err)
		}
		var catalog renderedImageCatalog
		if err := yaml.Unmarshal(raw, &catalog); err != nil {
			t.Fatal(err)
		}
		return catalog, true
	}
	return renderedImageCatalog{}, false
}

// TestCNPGTemplateMentionsImageCatalog guards the template source so a future
// edit cannot silently drop the catalog branch. It runs without helm.
func TestCNPGTemplateMentionsImageCatalog(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("templates", "cnpg.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "imageCatalogRef") {
		t.Fatal("templates/cnpg.yaml no longer renders imageCatalogRef")
	}
}

// TestCNPGDefaultUsesImageName keeps the default topology unchanged: no
// catalog resource, and the Cluster keeps a direct imageName.
func TestCNPGDefaultUsesImageName(t *testing.T) {
	if _, err := exec.LookPath("helm"); err != nil {
		t.Skip("helm binary not available")
	}

	docs := renderChart(t, cnpgRenderValues)
	if _, ok := findImageCatalog(t, docs); ok {
		t.Fatal("ImageCatalog must not render when postgresql.cnpg.imageCatalog.enabled=false")
	}

	cluster := findCNPGCluster(t, docs)
	if cluster.Spec.ImageName == "" {
		t.Fatal("default CNPG Cluster must carry an imageName")
	}
	if cluster.Spec.ImageCatalogRef != nil {
		t.Fatalf("default CNPG Cluster must not use imageCatalogRef, got %+v", cluster.Spec.ImageCatalogRef)
	}
}

// TestCNPGImageCatalogRendersRef verifies the full catalog path for third-party
// operand images whose tags do not start with the PostgreSQL major version.
func TestCNPGImageCatalogRendersRef(t *testing.T) {
	if _, err := exec.LookPath("helm"); err != nil {
		t.Skip("helm binary not available")
	}

	docs := renderChart(t, cnpgCatalogRenderValues)

	catalog, ok := findImageCatalog(t, docs)
	if !ok {
		t.Fatal("ImageCatalog must render when postgresql.cnpg.imageCatalog.enabled=true")
	}
	if catalog.Metadata.Name != "nereidlink-pg-catalog" {
		t.Fatalf("catalog name = %q, want nereidlink-pg-catalog", catalog.Metadata.Name)
	}
	if len(catalog.Spec.Images) != 1 {
		t.Fatalf("catalog images = %d, want 1", len(catalog.Spec.Images))
	}
	entry := catalog.Spec.Images[0]
	if entry.Major != 16 {
		t.Fatalf("catalog major = %d, want 16", entry.Major)
	}
	if entry.Image != "docker.io/timescale/timescaledb-ha:pg16.16-ts2.32.2" {
		t.Fatalf("catalog image = %q", entry.Image)
	}

	cluster := findCNPGCluster(t, docs)
	if cluster.Spec.ImageName != "" {
		t.Fatalf("catalog mode must not render imageName, got %q", cluster.Spec.ImageName)
	}
	ref := cluster.Spec.ImageCatalogRef
	if ref == nil {
		t.Fatal("catalog mode Cluster must carry imageCatalogRef")
	}
	if ref.APIGroup != "postgresql.cnpg.io" || ref.Kind != "ImageCatalog" {
		t.Fatalf("unexpected catalog ref group/kind: %+v", ref)
	}
	if ref.Name != "nereidlink-pg-catalog" || ref.Major != 16 {
		t.Fatalf("unexpected catalog ref name/major: %+v", ref)
	}
}

// cnpgSecurityContextRenderValues mirrors the timescaledb-ha topology in
// examples/ha.yaml: catalog image plus the Ubuntu uid 1000 override.
const cnpgSecurityContextRenderValues = cnpgCatalogRenderValues + `
    podSecurityContext:
      runAsUser: 1000
      runAsGroup: 1000
      fsGroup: 1000
`

// TestCNPGDefaultOmitsPodSecurityContext keeps the default topology on
// CNPG's uid/gid 26 convention: no podSecurityContext block is rendered.
func TestCNPGDefaultOmitsPodSecurityContext(t *testing.T) {
	if _, err := exec.LookPath("helm"); err != nil {
		t.Skip("helm binary not available")
	}

	cluster := findCNPGCluster(t, renderChart(t, cnpgRenderValues))
	if cluster.Spec.PodSecurityContext != nil {
		t.Fatalf("default cluster must not override the security context, got %+v",
			cluster.Spec.PodSecurityContext)
	}
}

// TestCNPGPodSecurityContextRenders verifies the uid 1000 override needed
// by the upstream timescaledb-ha operand image.
func TestCNPGPodSecurityContextRenders(t *testing.T) {
	if _, err := exec.LookPath("helm"); err != nil {
		t.Skip("helm binary not available")
	}

	cluster := findCNPGCluster(t, renderChart(t, cnpgSecurityContextRenderValues))
	sc := cluster.Spec.PodSecurityContext
	if sc == nil {
		t.Fatal("cluster must render podSecurityContext when configured")
	}
	want := int64(1000)
	if sc.RunAsUser == nil || *sc.RunAsUser != want ||
		sc.RunAsGroup == nil || *sc.RunAsGroup != want ||
		sc.FSGroup == nil || *sc.FSGroup != want {
		t.Fatalf("podSecurityContext = %+v, want all fields 1000", sc)
	}
}

// TestCNPGHelmLint exercises both branches through the chart linter.
func TestCNPGHelmLint(t *testing.T) {
	if _, err := exec.LookPath("helm"); err != nil {
		t.Skip("helm binary not available")
	}
	for name, values := range map[string]string{
		"default":         cnpgRenderValues,
		"catalog":         cnpgCatalogRenderValues,
		"securityContext": cnpgSecurityContextRenderValues,
		"backup":          cnpgBackupRenderValues,
	} {
		t.Run(name, func(t *testing.T) {
			valuesFile := writeValues(t, values)
			cmd := exec.Command("helm", "lint", ".", "-f", valuesFile)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("helm lint failed: %v\n%s", err, out)
			}
		})
	}
}

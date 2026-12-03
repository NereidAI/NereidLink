// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

// Regression tests for the optional CNPG pgBackRest backup seam. It is
// opt-in (default renders no backup block and no ScheduledBackup), validates
// its required fields and the CNPG-only mode constraint at render time, and
// points at an operator-managed credentials Secret by name.
package nereidlink_test

import (
	"os/exec"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// renderedBackupCluster models the backup-related subset of a Cluster.
type renderedBackupCluster struct {
	Spec struct {
		Backup *struct {
			BarmanObjectStore struct {
				DestinationPath string `yaml:"destinationPath"`
				EndpointURL     string `yaml:"endpointURL"`
				S3Credentials   struct {
					AccessKeyID struct {
						Name string `yaml:"name"`
						Key  string `yaml:"key"`
					} `yaml:"accessKeyId"`
					SecretAccessKey struct {
						Name string `yaml:"name"`
						Key  string `yaml:"key"`
					} `yaml:"secretAccessKey"`
				} `yaml:"s3Credentials"`
				Wal struct {
					MaxParallel int `yaml:"maxParallel"`
				} `yaml:"wal"`
				Data struct {
					Compression string `yaml:"compression"`
					Jobs        int    `yaml:"jobs"`
				} `yaml:"data"`
			} `yaml:"barmanObjectStore"`
			RetentionPolicy string `yaml:"retentionPolicy"`
		} `yaml:"backup"`
	} `yaml:"spec"`
}

// renderedScheduledBackup models the CNPG ScheduledBackup document.
type renderedScheduledBackup struct {
	Kind     string `yaml:"kind"`
	Metadata struct {
		Name string `yaml:"name"`
	} `yaml:"metadata"`
	Spec struct {
		Schedule             string `yaml:"schedule"`
		BackupOwnerReference string `yaml:"backupOwnerReference"`
		Target               string `yaml:"target"`
		Cluster              struct {
			Name string `yaml:"name"`
		} `yaml:"cluster"`
	} `yaml:"spec"`
}

const cnpgBackupRenderValues = cnpgRenderValues + `
  cnpg:
    backup:
      enabled: true
      schedule: "0 30 2 * * *"
      retentionPolicy: "14d"
      s3:
        destinationPath: "s3://test-bucket/nereidlink"
        endpointURL: "https://s3.example.test:8333"
        credentialsSecret: "pg-backup-s3"
`

// findScheduledBackup unmarshals the ScheduledBackup document, or returns
// false when the chart did not render one.
func findScheduledBackup(t *testing.T, docs []map[string]any) (renderedScheduledBackup, bool) {
	t.Helper()
	for _, doc := range docs {
		if doc["kind"] != "ScheduledBackup" {
			continue
		}
		raw, err := yaml.Marshal(doc)
		if err != nil {
			t.Fatal(err)
		}
		var sb renderedScheduledBackup
		if err := yaml.Unmarshal(raw, &sb); err != nil {
			t.Fatal(err)
		}
		return sb, true
	}
	return renderedScheduledBackup{}, false
}

// backupCluster unmarshals the Cluster document's backup subset.
func backupCluster(t *testing.T, docs []map[string]any) renderedBackupCluster {
	t.Helper()
	for _, doc := range docs {
		if doc["kind"] != "Cluster" {
			continue
		}
		raw, err := yaml.Marshal(doc)
		if err != nil {
			t.Fatal(err)
		}
		var cluster renderedBackupCluster
		if err := yaml.Unmarshal(raw, &cluster); err != nil {
			t.Fatal(err)
		}
		return cluster
	}
	t.Fatal("no CNPG Cluster document found in rendered manifests")
	return renderedBackupCluster{}
}

// TestCNPGBackupDisabledByDefault keeps the default topology free of any
// backup resource: no spec.backup on the Cluster and no ScheduledBackup.
func TestCNPGBackupDisabledByDefault(t *testing.T) {
	if _, err := exec.LookPath("helm"); err != nil {
		t.Skip("helm binary not available")
	}

	docs := renderChart(t, cnpgRenderValues)
	if _, ok := findScheduledBackup(t, docs); ok {
		t.Fatal("ScheduledBackup must not render when backup.enabled=false")
	}
	if backup := backupCluster(t, docs).Spec.Backup; backup != nil {
		t.Fatalf("Cluster must not render spec.backup when disabled, got %+v", backup)
	}
}

// TestCNPGBackupRendersBarmanStoreAndSchedule verifies the full enabled path:
// WAL archiving configuration on the Cluster and a companion cron resource.
func TestCNPGBackupRendersBarmanStoreAndSchedule(t *testing.T) {
	if _, err := exec.LookPath("helm"); err != nil {
		t.Skip("helm binary not available")
	}

	docs := renderChart(t, cnpgBackupRenderValues)

	cluster := backupCluster(t, docs)
	backup := cluster.Spec.Backup
	if backup == nil {
		t.Fatal("Cluster must render spec.backup when backup.enabled=true")
	}
	store := backup.BarmanObjectStore
	if store.DestinationPath != "s3://test-bucket/nereidlink" {
		t.Fatalf("destinationPath = %q", store.DestinationPath)
	}
	if store.EndpointURL != "https://s3.example.test:8333" {
		t.Fatalf("endpointURL = %q", store.EndpointURL)
	}
	if store.S3Credentials.AccessKeyID.Name != "pg-backup-s3" ||
		store.S3Credentials.AccessKeyID.Key != "ACCESS_KEY_ID" ||
		store.S3Credentials.SecretAccessKey.Name != "pg-backup-s3" ||
		store.S3Credentials.SecretAccessKey.Key != "ACCESS_SECRET_KEY" {
		t.Fatalf("s3Credentials must reference the external Secret by name, got %+v",
			store.S3Credentials)
	}
	if store.Wal.MaxParallel != 8 || store.Data.Compression != "gzip" || store.Data.Jobs != 2 {
		t.Fatalf("unexpected pgBackRest tuning: %+v / %+v", store.Wal, store.Data)
	}
	if backup.RetentionPolicy != "14d" {
		t.Fatalf("retentionPolicy = %q, want 14d", backup.RetentionPolicy)
	}

	sb, ok := findScheduledBackup(t, docs)
	if !ok {
		t.Fatal("ScheduledBackup must render when backup.enabled=true")
	}
	if sb.Metadata.Name != "nereidlink-pg-backup" {
		t.Fatalf("ScheduledBackup name = %q", sb.Metadata.Name)
	}
	if sb.Spec.Schedule != "0 30 2 * * *" || sb.Spec.Target != "primary" ||
		sb.Spec.BackupOwnerReference != "self" ||
		sb.Spec.Cluster.Name != "nereidlink-postgresql" {
		t.Fatalf("unexpected ScheduledBackup spec: %+v", sb.Spec)
	}
}

// TestCNPGBackupValidationFails covers the three render-time guardrails:
// missing destination, missing credentials Secret, and a non-CNPG mode.
func TestCNPGBackupValidationFails(t *testing.T) {
	if _, err := exec.LookPath("helm"); err != nil {
		t.Skip("helm binary not available")
	}

	cases := map[string]struct {
		values  string
		wantErr string
	}{
		"missing destination": {
			values: cnpgRenderValues + `
  cnpg:
    backup:
      enabled: true
      s3:
        credentialsSecret: "pg-backup-s3"
`,
			wantErr: "destinationPath",
		},
		"missing credentials secret": {
			values: cnpgRenderValues + `
  cnpg:
    backup:
      enabled: true
      s3:
        destinationPath: "s3://bucket/prefix"
`,
			wantErr: "credentialsSecret",
		},
		"bundled mode": {
			values: `
blob:
  endpoint: "seaweedfs.svc.cluster.local:8333"
  accessKey: "test-access-key"
  secretKey: "test-secret-key"
postgresql:
  mode: bundled
  cnpg:
    backup:
      enabled: true
      s3:
        destinationPath: "s3://bucket/prefix"
        credentialsSecret: "pg-backup-s3"
`,
			wantErr: "postgresql.mode=cnpg",
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			valuesFile := writeValues(t, tc.values)
			cmd := exec.Command("helm", "template", "nereidlink", ".", "-f", valuesFile)
			out, err := cmd.CombinedOutput()
			if err == nil {
				t.Fatalf("helm template must fail for %s", name)
			}
			if !strings.Contains(string(out), tc.wantErr) {
				t.Fatalf("error %q must mention %q\n%s", err, tc.wantErr, out)
			}
		})
	}
}

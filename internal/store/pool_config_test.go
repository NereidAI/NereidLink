// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

// Offline tests for pool option wiring. They never open a database
// connection: parsePoolConfig stops after pgxpool.ParseConfig, so the
// pgx default ceiling and the WithMaxConns override can be asserted from
// the parsed configuration alone.
package store

import (
	"runtime"
	"testing"
)

// parseableDSN points at a nonexistent local database; parsing it never
// dials, only the later NewWithConfig would connect.
const parseableDSN = "postgres://nereidlink:nereidlink@localhost:5432/nereidlink?sslmode=disable"

// defaultMaxConns mirrors the pgxpool fallback: at least 4, otherwise the
// node's CPU count. This is the value that exhausted a 25-slot database
// when two 12-core pods each opened 12 connections.
func defaultMaxConns() int32 {
	return int32(max(4, runtime.NumCPU()))
}

func TestParsePoolConfigKeepsPgxDefault(t *testing.T) {
	cfg, err := parsePoolConfig(parseableDSN)
	if err != nil {
		t.Fatalf("parsePoolConfig: %v", err)
	}
	if cfg.MaxConns != defaultMaxConns() {
		t.Fatalf("default MaxConns = %d, want %d", cfg.MaxConns, defaultMaxConns())
	}
}

func TestParsePoolConfigWithMaxConns(t *testing.T) {
	cfg, err := parsePoolConfig(parseableDSN, WithMaxConns(7))
	if err != nil {
		t.Fatalf("parsePoolConfig: %v", err)
	}
	if cfg.MaxConns != 7 {
		t.Fatalf("capped MaxConns = %d, want 7", cfg.MaxConns)
	}
}

func TestWithMaxConnsNonPositiveKeepsDefault(t *testing.T) {
	// Zero means "use the pgx default"; negatives are the same no-op so a
	// misconfigured value can never shrink the pool below pgx's floor.
	for _, n := range []int{0, -1, -10} {
		cfg, err := parsePoolConfig(parseableDSN, WithMaxConns(n))
		if err != nil {
			t.Fatalf("parsePoolConfig(%d): %v", n, err)
		}
		if cfg.MaxConns != defaultMaxConns() {
			t.Fatalf("WithMaxConns(%d): MaxConns = %d, want default %d",
				n, cfg.MaxConns, defaultMaxConns())
		}
	}
}

func TestParsePoolConfigRejectsInvalidDSN(t *testing.T) {
	if _, err := parsePoolConfig("://not-a-connection-string"); err == nil {
		t.Fatal("expected error for an unparseable DSN, got nil")
	}
}

// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"testing"

	"gopkg.in/yaml.v3"
)

func TestPostgresPoolValidation(t *testing.T) {
	// Zero is the documented "pgx default" sentinel and must pass.
	c := Config{Postgres: PostgresSection{DSN: "postgres://localhost/db", PoolMaxConns: 0}}
	if err := c.validatePostgres(); err != nil {
		t.Fatalf("zero pool cap must validate: %v", err)
	}
	// Positive caps pass.
	c.Postgres.PoolMaxConns = 10
	if err := c.validatePostgres(); err != nil {
		t.Fatalf("positive pool cap must validate: %v", err)
	}
	// Negative values have no meaning and are rejected at load time.
	c.Postgres.PoolMaxConns = -1
	if err := c.validatePostgres(); err == nil {
		t.Fatal("negative pool cap must fail validation")
	}
}

func TestPostgresSectionParsesPoolMaxConns(t *testing.T) {
	var section PostgresSection
	if err := yaml.Unmarshal([]byte("dsn: postgres://localhost/db\npool_max_conns: 10\n"), &section); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if section.PoolMaxConns != 10 {
		t.Fatalf("PoolMaxConns = %d, want 10", section.PoolMaxConns)
	}
}

// Copyright (C) 2026 YIQISOFT
// SPDX-License-Identifier: Apache-2.0

package nlk

import (
	"regexp"
	"testing"
)

var uuidV4Pattern = regexp.MustCompile(
	`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

func TestNewIdempotencyKeyIsUUIDv4AndUnique(t *testing.T) {
	seen := make(map[string]struct{}, 100)
	for range 100 {
		key, err := NewIdempotencyKey()
		if err != nil {
			t.Fatal(err)
		}
		if !uuidV4Pattern.MatchString(key) {
			t.Fatalf("key %q is not an RFC 4122 v4 UUID", key)
		}
		if _, dup := seen[key]; dup {
			t.Fatalf("duplicate key %q", key)
		}
		seen[key] = struct{}{}
	}
}

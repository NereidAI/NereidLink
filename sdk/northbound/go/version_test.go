// Copyright (C) 2026 YIQISOFT
// SPDX-License-Identifier: Apache-2.0

package nlk

import "testing"

func TestVersionDefaultsToDevChannel(t *testing.T) {
	// Release builds override Version through ldflags from the
	// git-derived VERSION; an unmodified build must always report the
	// rolling dev channel rather than a made-up release string.
	if Version != "0.0.0-dev" {
		t.Fatalf("Version = %q, want 0.0.0-dev", Version)
	}
	if got := defaultUserAgentPrefix + Version; got != "nereidlink-northbound-go/0.0.0-dev" {
		t.Fatalf("user agent = %q", got)
	}
}

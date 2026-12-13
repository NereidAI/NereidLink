// Copyright (C) 2026 YIQISOFT
// SPDX-License-Identifier: Apache-2.0

package nlk

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
)

// IdempotencyHeader is the standard request header carrying a client-
// generated idempotency key for safe retries of write operations.
const IdempotencyHeader = "Idempotency-Key"

// NewIdempotencyKey returns a random RFC 4122 version-4 UUID string. The
// key identifies one logical operation: retrying the same key after a
// network failure replays the server-side result instead of creating a
// duplicate, subject to the endpoint's idempotency support.
func NewIdempotencyKey() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("nereidlink: generate idempotency key: %w", err)
	}
	// RFC 4122 variant and version bits.
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	h := hex.EncodeToString(b[:])
	return h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:32], nil
}

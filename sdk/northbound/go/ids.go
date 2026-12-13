// Copyright (C) 2026 YIQISOFT
// SPDX-License-Identifier: Apache-2.0

package nlk

import (
	"fmt"

	"github.com/google/uuid"
	openapitypes "github.com/oapi-codegen/runtime/types"
)

// parseUUID validates s as a UUID and returns the generated-layer typed
// id. Facades accept plain strings so callers do not depend on the
// generator's UUID implementation directly.
func parseUUID(s string) (openapitypes.UUID, error) {
	id, err := uuid.Parse(s)
	if err != nil {
		return openapitypes.UUID{}, fmt.Errorf("nereidlink: invalid uuid %q: %w", s, err)
	}
	return id, nil
}

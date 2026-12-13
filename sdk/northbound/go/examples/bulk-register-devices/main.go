// Copyright (C) 2026 YIQISOFT
// SPDX-License-Identifier: Apache-2.0

// Example bulk-register-devices registers a small device catalog with
// one idempotency key per logical device, so a crashed run can be retried
// without creating duplicates.
//
//	NL_BASE_URL, NL_TENANT, NL_CLIENT_ID, NL_CLIENT_SECRET env vars.
package main

import (
	"context"
	"log"
	"os"

	nlk "github.com/nereidai/nereidlink/sdk/northbound/go"
	"github.com/nereidai/nereidlink/sdk/northbound/go/gen"
)

func main() {
	baseURL := os.Getenv("NL_BASE_URL")
	client, err := nlk.NewClient(baseURL,
		nlk.WithTenant(os.Getenv("NL_TENANT")),
		nlk.WithCredentials(nlk.NewServiceAccountCredential(
			baseURL, os.Getenv("NL_CLIENT_ID"), os.Getenv("NL_CLIENT_SECRET"))),
	)
	if err != nil {
		log.Fatalf("create client: %v", err)
	}

	devices := []gen.CreateDeviceJSONRequestBody{
		{CanonicalName: "line-a-sensor-01"},
		{CanonicalName: "line-a-sensor-02"},
		{CanonicalName: "line-a-sensor-03"},
	}

	ctx := context.Background()
	for _, spec := range devices {
		key, err := nlk.NewIdempotencyKey()
		if err != nil {
			log.Fatalf("idempotency key: %v", err)
		}
		device, err := client.RegisterDevice(ctx, spec, nlk.WithIdempotencyKey(key))
		if err != nil {
			// A retried key that the server already admitted returns the
			// existing record rather than this error; a fresh conflict
			// means the canonical name is taken by another registration.
			if nlk.IsCode(err, "DEVICE_ALREADY_EXISTS") {
				log.Printf("skip existing device %s", spec.CanonicalName)
				continue
			}
			log.Fatalf("register %s: %v", spec.CanonicalName, err)
		}
		//nolint:gosec // G706: example logs server-provided identifiers; production code sanitizes log fields.
		log.Printf("registered %s (id=%s)", device.CanonicalName, device.Id)
	}
}

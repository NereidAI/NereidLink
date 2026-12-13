// Copyright (C) 2026 YIQISOFT
// SPDX-License-Identifier: Apache-2.0

// Example dispatch-command sends a request-response command and
// branches on the stable error code when the device is unreachable.
//
//	NL_BASE_URL, NL_TENANT, NL_DEVICE, NL_CLIENT_ID, NL_CLIENT_SECRET.
package main

import (
	"context"
	"log"
	"os"

	nlk "github.com/nereidai/nereidlink/sdk/northbound/go"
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

	result, err := client.SendCommand(context.Background(), os.Getenv("NL_DEVICE"),
		"set-threshold", nlk.CommandOptions{
			Direction: "write",
			Params:    map[string]any{"high": 80, "low": 20},
		})
	if err != nil {
		switch {
		case nlk.IsCode(err, "NOT_CONNECTED"):
			log.Fatal("device offline; queue a persistent batch command instead")
		default:
			log.Fatalf("dispatch failed: %v", err)
		}
	}

	//nolint:gosec // G706: example logs server-provided identifiers; production code sanitizes log fields.
	log.Printf("command %s finished with status %s: %v",
		result.CommandId, result.Status, result.Response)
}

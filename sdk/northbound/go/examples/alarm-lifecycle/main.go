// Copyright (C) 2026 YIQISOFT
// SPDX-License-Identifier: Apache-2.0

// Example alarm-lifecycle pages through active MAJOR alarms,
// acknowledges each one and records the comment thread length.
//
//	NL_BASE_URL, NL_TENANT, NL_CLIENT_ID, NL_CLIENT_SECRET.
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

	ctx := context.Background()
	page := 1
	for {
		alarms, err := client.ListAlarms(ctx, nlk.AlarmFilter{
			Severity: "MAJOR",
			State:    "ACTIVE",
			Page:     page,
			PageSize: 50,
		})
		if err != nil {
			log.Fatalf("list alarms: %v", err)
		}
		for _, alarm := range alarms.Items {
			id := alarm.AlarmId.String()
			comments, err := client.ListAlarmComments(ctx, id)
			if err != nil {
				log.Printf("comments for %s: %v", id, err)
			}
			if err := client.AckAlarm(ctx, id); err != nil {
				log.Printf("ack %s failed: %v", id, err)
				continue
			}
			//nolint:gosec // G706: example logs server-provided identifiers; production code sanitizes log fields.
			log.Printf("acknowledged %s (%s, %d comments)",
				id, alarm.AlarmType, len(comments))
		}
		if page >= alarms.TotalPages {
			break
		}
		page++
	}
}

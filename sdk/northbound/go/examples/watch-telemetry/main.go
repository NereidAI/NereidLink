// Copyright (C) 2026 YIQISOFT
// SPDX-License-Identifier: Apache-2.0

// Example watch-telemetry streams live telemetry over the single
// WebSocket and REST-reconciles the recent window on every (re)connect,
// because GA delivery is at-most-once per connection.
//
//	NL_BASE_URL, NL_TENANT, NL_DEVICE, NL_CLIENT_ID, NL_CLIENT_SECRET.
package main

import (
	"context"
	"log"
	"os"
	"time"

	nlk "github.com/nereidai/nereidlink/sdk/northbound/go"
	"github.com/nereidai/nereidlink/sdk/northbound/go/realtime"
)

func main() {
	baseURL := os.Getenv("NL_BASE_URL")
	tenant := os.Getenv("NL_TENANT")
	deviceID := os.Getenv("NL_DEVICE")

	creds := nlk.NewServiceAccountCredential(
		baseURL, os.Getenv("NL_CLIENT_ID"), os.Getenv("NL_CLIENT_SECRET"))
	client, err := nlk.NewClient(baseURL, nlk.WithTenant(tenant), nlk.WithCredentials(creds))
	if err != nil {
		log.Fatalf("create rest client: %v", err)
	}

	rt, err := realtime.NewClient(baseURL, creds,
		realtime.WithOnConnect(func(ctx context.Context) {
			// Gap-fill: anything pushed while disconnected is recovered
			// through the historical REST endpoint.
			page, err := client.ListDeviceTelemetry(ctx, deviceID, nlk.TelemetryFilter{
				Start: time.Now().Add(-15 * time.Minute),
			})
			if err != nil {
				log.Printf("gap-fill failed: %v", err)
				return
			}
			log.Printf("reconciled %d recent points", len(page.Items))
		}),
		realtime.WithOnError(func(f realtime.Frame) {
			log.Printf("ws error: %s %s", f.Code, f.Message)
		}),
	)
	if err != nil {
		log.Fatalf("create realtime client: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		if err := rt.Run(ctx); err != nil {
			log.Printf("realtime loop ended: %v", err)
		}
	}()

	frames, err := rt.Subscribe("telemetry-main", realtime.Resource{
		Type:    realtime.ResourceTelemetry,
		Tenant:  tenant,
		Devices: []string{deviceID},
	})
	if err != nil {
		log.Fatalf("subscribe: %v", err)
	}

	for frame := range frames {
		var point realtime.TelemetryPoint
		if err := frame.Decode(&point); err != nil {
			log.Printf("decode: %v", err)
			continue
		}
		log.Printf("%s %s=%v quality=%s", point.DeviceID,
			point.MeasurementKey, point.VDouble, point.Quality)
	}
}

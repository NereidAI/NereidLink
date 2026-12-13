// Copyright (C) 2026 YIQISOFT
// SPDX-License-Identifier: Apache-2.0

package nlk

import (
	"context"
	"time"

	"github.com/nereidai/nereidlink/sdk/northbound/go/gen"
)

// TelemetryFilter narrows a historical telemetry query. The server
// caps each window at seven days and defaults to the last 24 hours;
// longer spans must use the series/aggregate endpoints.
type TelemetryFilter struct {
	Key      string
	Start    time.Time
	End      time.Time
	Page     int
	PageSize int
}

// ListDeviceTelemetry returns one page of historical telemetry points
// for one measurement key (or all keys when Key is empty).
func (c *Client) ListDeviceTelemetry(ctx context.Context, deviceID string, filter TelemetryFilter) (Page[gen.TelemetryHistory], error) {
	tenant, err := c.requireTenant()
	if err != nil {
		return Page[gen.TelemetryHistory]{}, err
	}
	id, err := parseUUID(deviceID)
	if err != nil {
		return Page[gen.TelemetryHistory]{}, err
	}

	params := gen.ListDeviceTelemetryParams{}
	if filter.Key != "" {
		params.Key = &filter.Key
	}
	if !filter.Start.IsZero() {
		start := filter.Start
		params.Start = &start
	}
	if !filter.End.IsZero() {
		end := filter.End
		params.End = &end
	}
	if filter.Page > 0 {
		page := gen.Page(filter.Page)
		params.Page = &page
	}
	if filter.PageSize > 0 {
		size := gen.PageSize(filter.PageSize)
		params.PageSize = &size
	}

	resp, err := c.api.ListDeviceTelemetryWithResponse(ctx, tenant, id, &params)
	if err != nil {
		return Page[gen.TelemetryHistory]{}, err
	}
	if resp.JSON200 == nil {
		return Page[gen.TelemetryHistory]{}, failedResponse(resp.HTTPResponse, resp.Body)
	}
	return Page[gen.TelemetryHistory]{
		Items:      resp.JSON200.Items,
		Total:      int64(resp.JSON200.Total),
		Page:       resp.JSON200.Page,
		PageSize:   resp.JSON200.PageSize,
		TotalPages: resp.JSON200.TotalPages,
	}, nil
}

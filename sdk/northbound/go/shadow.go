// Copyright (C) 2026 YIQISOFT
// SPDX-License-Identifier: Apache-2.0

package nlk

import (
	"context"

	"github.com/nereidai/nereidlink/sdk/northbound/go/gen"
)

// GetShadow returns the complete desired/reported device shadow.
func (c *Client) GetShadow(ctx context.Context, deviceID string) (*gen.DeviceShadow, error) {
	tenant, err := c.requireTenant()
	if err != nil {
		return nil, err
	}
	id, err := parseUUID(deviceID)
	if err != nil {
		return nil, err
	}
	resp, err := c.api.GetDeviceShadowWithResponse(ctx, tenant, gen.DeviceId(id))
	if err != nil {
		return nil, err
	}
	if resp.JSON200 == nil {
		return nil, failedResponse(resp.HTTPResponse, resp.Body)
	}
	return resp.JSON200, nil
}

// UpdateDesired patches the desired state of a device shadow and returns
// the post-commit document. The change is also pushed on the shadow
// WebSocket resource.
func (c *Client) UpdateDesired(ctx context.Context, deviceID string, state map[string]any) (*gen.DeviceShadow, error) {
	tenant, err := c.requireTenant()
	if err != nil {
		return nil, err
	}
	id, err := parseUUID(deviceID)
	if err != nil {
		return nil, err
	}
	resp, err := c.api.UpdateDeviceShadowDesiredWithResponse(ctx, tenant, gen.DeviceId(id),
		nil, gen.UpdateShadowDesiredRequest{State: state})
	if err != nil {
		return nil, err
	}
	if resp.JSON200 == nil {
		return nil, failedResponse(resp.HTTPResponse, resp.Body)
	}
	return resp.JSON200, nil
}

// ReportShadow submits device-reported state and returns the post-commit
// shadow document.
func (c *Client) ReportShadow(ctx context.Context, deviceID string, body gen.ReportDeviceShadowJSONRequestBody) (*gen.DeviceShadow, error) {
	tenant, err := c.requireTenant()
	if err != nil {
		return nil, err
	}
	id, err := parseUUID(deviceID)
	if err != nil {
		return nil, err
	}
	resp, err := c.api.ReportDeviceShadowWithResponse(ctx, tenant, gen.DeviceId(id), body)
	if err != nil {
		return nil, err
	}
	if resp.JSON200 == nil {
		return nil, failedResponse(resp.HTTPResponse, resp.Body)
	}
	return resp.JSON200, nil
}

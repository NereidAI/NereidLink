// Copyright (C) 2026 YIQISOFT
// SPDX-License-Identifier: Apache-2.0

package nlk

import (
	"context"

	"github.com/nereidai/nereidlink/sdk/northbound/go/gen"
)

// ListAttributes returns all attributes of one device across every
// scope (CLIENT, SERVER_SCOPE, SHARED_SCOPE).
func (c *Client) ListAttributes(ctx context.Context, deviceID string) ([]gen.DeviceAttribute, error) {
	tenant, err := c.requireTenant()
	if err != nil {
		return nil, err
	}
	id, err := parseUUID(deviceID)
	if err != nil {
		return nil, err
	}
	resp, err := c.api.ListDeviceAttributesWithResponse(ctx, tenant, id, nil)
	if err != nil {
		return nil, err
	}
	if resp.JSON200 == nil {
		return nil, failedResponse(resp.HTTPResponse, resp.Body)
	}
	return *resp.JSON200, nil
}

// PutAttribute upserts one attribute key. The write is pushed on the
// attribute WebSocket resource with source "server".
func (c *Client) PutAttribute(ctx context.Context, deviceID string, write gen.DeviceAttributeWrite) error {
	tenant, err := c.requireTenant()
	if err != nil {
		return err
	}
	id, err := parseUUID(deviceID)
	if err != nil {
		return err
	}
	resp, err := c.api.PutDeviceAttributeWithResponse(ctx, tenant, id, write)
	if err != nil {
		return err
	}
	if resp.HTTPResponse.StatusCode < 200 || resp.HTTPResponse.StatusCode >= 300 {
		return failedResponse(resp.HTTPResponse, resp.Body)
	}
	return nil
}

// DeleteAttribute removes one attribute key in the given scope.
func (c *Client) DeleteAttribute(ctx context.Context, deviceID string, params gen.DeleteDeviceAttributeParams) error {
	tenant, err := c.requireTenant()
	if err != nil {
		return err
	}
	id, err := parseUUID(deviceID)
	if err != nil {
		return err
	}
	resp, err := c.api.DeleteDeviceAttributeWithResponse(ctx, tenant, id, &params)
	if err != nil {
		return err
	}
	if resp.HTTPResponse.StatusCode < 200 || resp.HTTPResponse.StatusCode >= 300 {
		return failedResponse(resp.HTTPResponse, resp.Body)
	}
	return nil
}

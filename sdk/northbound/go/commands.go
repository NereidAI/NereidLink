// Copyright (C) 2026 YIQISOFT
// SPDX-License-Identifier: Apache-2.0

package nlk

import (
	"context"

	"github.com/nereidai/nereidlink/sdk/northbound/go/gen"
)

// CommandOptions customizes a single command dispatch.
type CommandOptions struct {
	// Params is the JSON parameter document; nil sends no params.
	Params map[string]any
	// Direction is "read" or "write"; empty lets the server choose from
	// the catalog mask.
	Direction string
	// TimeoutMs overrides the catalog default timeout.
	TimeoutMs int64
}

// SendCommand dispatches one command to one device and returns the
// synchronous result. Commands to an offline device fail with
// NOT_CONNECTED; use CreateBatchCommand for persistent or group tasks.
func (c *Client) SendCommand(ctx context.Context, deviceID, name string, opts CommandOptions) (*gen.CommandResult, error) {
	tenant, err := c.requireTenant()
	if err != nil {
		return nil, err
	}
	id, err := parseUUID(deviceID)
	if err != nil {
		return nil, err
	}

	req := gen.CommandRequest{Name: name}
	if opts.Params != nil {
		params := opts.Params
		req.Params = &params
	}
	if opts.Direction != "" {
		direction := gen.CommandRequestDirection(opts.Direction)
		req.Direction = &direction
	}
	if opts.TimeoutMs > 0 {
		timeout := opts.TimeoutMs
		req.TimeoutMs = &timeout
	}

	resp, err := c.api.SendDeviceCommandWithResponse(ctx, tenant, id, req)
	if err != nil {
		return nil, err
	}
	if resp.JSON200 == nil {
		return nil, failedResponse(resp.HTTPResponse, resp.Body)
	}
	return resp.JSON200, nil
}

// CreateBatchCommand submits a group/selector batch command task. Track
// progress through the command_task WebSocket resource or
// GetBatchCommand.
func (c *Client) CreateBatchCommand(ctx context.Context, body gen.CreateBatchCommandJSONRequestBody) (*gen.CreateBatchCommandResponse, error) {
	tenant, err := c.requireTenant()
	if err != nil {
		return nil, err
	}
	resp, err := c.api.CreateBatchCommandWithResponse(ctx, tenant, body)
	if err != nil {
		return nil, err
	}
	if resp.HTTPResponse.StatusCode < 200 || resp.HTTPResponse.StatusCode >= 300 {
		return nil, failedResponse(resp.HTTPResponse, resp.Body)
	}
	return resp, nil
}

// GetBatchCommand fetches the aggregate state of one batch task.
func (c *Client) GetBatchCommand(ctx context.Context, taskID string) (*gen.GetBatchCommandResponse, error) {
	tenant, err := c.requireTenant()
	if err != nil {
		return nil, err
	}
	id, err := parseUUID(taskID)
	if err != nil {
		return nil, err
	}
	resp, err := c.api.GetBatchCommandWithResponse(ctx, tenant, id)
	if err != nil {
		return nil, err
	}
	if resp.HTTPResponse.StatusCode < 200 || resp.HTTPResponse.StatusCode >= 300 {
		return nil, failedResponse(resp.HTTPResponse, resp.Body)
	}
	return resp, nil
}

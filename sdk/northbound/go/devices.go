// Copyright (C) 2026 YIQISOFT
// SPDX-License-Identifier: Apache-2.0

package nlk

import (
	"context"
	"errors"
	"net/http"

	"github.com/nereidai/nereidlink/sdk/northbound/go/gen"
	openapitypes "github.com/oapi-codegen/runtime/types"
)

// DeviceListFilter narrows a ListDevices query. Zero values omit the
// filter. Page numbers are 1-based, matching the REST contract.
type DeviceListFilter struct {
	Search     string
	ProfileID  string
	State      string
	Gateway    *bool
	Type       string
	Connection string
	Page       int
	PageSize   int
}

// requireTenant returns the configured tenant as a generated id, failing
// explicitly when a facade method is called without WithTenant. Platform
// administrators needing per-call tenant selection use Client.API() with
// an explicit tenant id.
func (c *Client) requireTenant() (gen.TenantId, error) {
	if c.tenant == "" {
		return gen.TenantId{}, errors.New("nereidlink: facade calls require a default tenant; pass WithTenant at construction or use Client.API() for explicit per-call tenants")
	}
	id, err := parseUUID(c.tenant)
	if err != nil {
		return gen.TenantId{}, err
	}
	return gen.TenantId(id), nil
}

// ListDevices returns one page of devices visible to the caller.
func (c *Client) ListDevices(ctx context.Context, filter DeviceListFilter) (Page[gen.Device], error) {
	tenant, err := c.requireTenant()
	if err != nil {
		return Page[gen.Device]{}, err
	}

	params := gen.ListDevicesParams{}
	if filter.Search != "" {
		params.Search = &filter.Search
	}
	if filter.ProfileID != "" {
		id, err := parseUUID(filter.ProfileID)
		if err != nil {
			return Page[gen.Device]{}, err
		}
		params.ProfileId = &id
	}
	if filter.State != "" {
		state := gen.ListDevicesParamsState(filter.State)
		params.State = &state
	}
	if filter.Type != "" {
		kind := gen.ListDevicesParamsType(filter.Type)
		params.Type = &kind
	}
	if filter.Connection != "" {
		conn := gen.ListDevicesParamsConnection(filter.Connection)
		params.Connection = &conn
	}
	params.Gateway = filter.Gateway
	if filter.Page > 0 {
		page := gen.Page(filter.Page)
		params.Page = &page
	}
	if filter.PageSize > 0 {
		size := gen.PageSize(filter.PageSize)
		params.PageSize = &size
	}

	resp, err := c.api.ListDevicesWithResponse(ctx, tenant, &params)
	if err != nil {
		return Page[gen.Device]{}, err
	}
	if resp.JSON200 == nil {
		return Page[gen.Device]{}, failedResponse(resp.HTTPResponse, resp.Body)
	}
	return Page[gen.Device]{
		Items:      resp.JSON200.Items,
		Total:      int64(resp.JSON200.Total),
		Page:       resp.JSON200.Page,
		PageSize:   resp.JSON200.PageSize,
		TotalPages: resp.JSON200.TotalPages,
	}, nil
}

// IterateDevices walks every page matching filter with the given page
// size, applying the same filter on each request.
func (c *Client) IterateDevices(ctx context.Context, filter DeviceListFilter, pageSize int) *Iterator[gen.Device] {
	if pageSize <= 0 {
		pageSize = DefaultPageSize
	}
	return NewIterator[gen.Device](func(ctx context.Context, page, size int) (Page[gen.Device], error) {
		filter.Page = page
		filter.PageSize = size
		return c.ListDevices(ctx, filter)
	}, pageSize)
}

// GetDevice fetches one device by id.
func (c *Client) GetDevice(ctx context.Context, deviceID string) (*gen.Device, error) {
	tenant, err := c.requireTenant()
	if err != nil {
		return nil, err
	}
	id, err := parseUUID(deviceID)
	if err != nil {
		return nil, err
	}
	resp, err := c.api.GetDeviceWithResponse(ctx, tenant, id)
	if err != nil {
		return nil, err
	}
	if resp.JSON200 == nil {
		return nil, failedResponse(resp.HTTPResponse, resp.Body)
	}
	return resp.JSON200, nil
}

// RegisterDevice creates one device and returns the stored record.
// RequestOption values such as WithIdempotencyKey apply to this call;
// when no key is supplied the generated client sends none, so retry
// callers should pin one explicitly.
func (c *Client) RegisterDevice(ctx context.Context, body gen.CreateDeviceJSONRequestBody, opts ...RequestOption) (*gen.Device, error) {
	tenant, err := c.requireTenant()
	if err != nil {
		return nil, err
	}
	ro := &requestOptions{}
	for _, opt := range opts {
		opt(ro)
	}
	var editors []gen.RequestEditorFn
	if ro.idempotencyKey != "" {
		key := ro.idempotencyKey
		editors = append(editors, func(_ context.Context, req *http.Request) error {
			req.Header.Set(IdempotencyHeader, key)
			return nil
		})
	}
	resp, err := c.api.CreateDeviceWithResponse(ctx, tenant, body, editors...)
	if err != nil {
		return nil, err
	}
	if resp.JSON201 == nil {
		return nil, failedResponse(resp.HTTPResponse, resp.Body)
	}
	return resp.JSON201, nil
}

// DecommissionDevice applies the non-destructive decommission transition.
// recall is an optional Go duration string (e.g. "720h") overriding the
// default recall window.
func (c *Client) DecommissionDevice(ctx context.Context, deviceID, recall string) error {
	tenant, err := c.requireTenant()
	if err != nil {
		return err
	}
	id, err := parseUUID(deviceID)
	if err != nil {
		return err
	}
	body := gen.DecommissionDeviceJSONRequestBody{}
	if recall != "" {
		body.Recall = &recall
	}
	resp, err := c.api.DecommissionDeviceWithResponse(ctx, tenant, id, body)
	if err != nil {
		return err
	}
	if resp.HTTPResponse.StatusCode < 200 || resp.HTTPResponse.StatusCode >= 300 {
		return failedResponse(resp.HTTPResponse, resp.Body)
	}
	return nil
}

// BulkDecommission decommits multiple devices in one call; devices that
// cannot be decommissioned are reported in the response's skipped array
// rather than failing the whole batch.
func (c *Client) BulkDecommission(ctx context.Context, deviceIDs []string, recallDays *int) (*gen.BulkDecommissionDevicesResponse, error) {
	tenant, err := c.requireTenant()
	if err != nil {
		return nil, err
	}
	ids := make([]openapitypes.UUID, 0, len(deviceIDs))
	for _, raw := range deviceIDs {
		id, err := parseUUID(raw)
		if err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	resp, err := c.api.BulkDecommissionDevicesWithResponse(ctx, tenant,
		gen.BulkDecommissionDevicesJSONRequestBody{
			DeviceIds:  ids,
			RecallDays: recallDays,
		})
	if err != nil {
		return nil, err
	}
	if resp.HTTPResponse.StatusCode < 200 || resp.HTTPResponse.StatusCode >= 300 {
		return nil, failedResponse(resp.HTTPResponse, resp.Body)
	}
	return resp, nil
}

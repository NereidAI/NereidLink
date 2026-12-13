// Copyright (C) 2026 YIQISOFT
// SPDX-License-Identifier: Apache-2.0

package nlk

import (
	"context"

	"github.com/nereidai/nereidlink/sdk/northbound/go/gen"
)

// ListProfiles returns the tenant's device profiles, including their
// measurement descriptors.
func (c *Client) ListProfiles(ctx context.Context) ([]gen.Profile, error) {
	tenant, err := c.requireTenant()
	if err != nil {
		return nil, err
	}
	resp, err := c.api.ListProfilesWithResponse(ctx, tenant)
	if err != nil {
		return nil, err
	}
	if resp.JSON200 == nil {
		return nil, failedResponse(resp.HTTPResponse, resp.Body)
	}
	return *resp.JSON200, nil
}

// GetProfile fetches one profile by id.
func (c *Client) GetProfile(ctx context.Context, profileID string) (*gen.Profile, error) {
	tenant, err := c.requireTenant()
	if err != nil {
		return nil, err
	}
	id, err := parseUUID(profileID)
	if err != nil {
		return nil, err
	}
	resp, err := c.api.GetProfileWithResponse(ctx, tenant, id)
	if err != nil {
		return nil, err
	}
	if resp.JSON200 == nil {
		return nil, failedResponse(resp.HTTPResponse, resp.Body)
	}
	return resp.JSON200, nil
}

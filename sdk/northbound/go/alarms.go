// Copyright (C) 2026 YIQISOFT
// SPDX-License-Identifier: Apache-2.0

package nlk

import (
	"context"

	"github.com/nereidai/nereidlink/sdk/northbound/go/gen"
)

// AlarmFilter narrows an alarm query. Zero values omit the filter.
type AlarmFilter struct {
	DeviceID  string
	State     string
	Severity  string
	AlarmType string
	Assignee  string
	Page      int
	PageSize  int
}

// ListAlarms returns one page of alarms.
func (c *Client) ListAlarms(ctx context.Context, filter AlarmFilter) (Page[gen.Alarm], error) {
	tenant, err := c.requireTenant()
	if err != nil {
		return Page[gen.Alarm]{}, err
	}

	params := gen.ListTenantAlarmsParams{}
	if filter.DeviceID != "" {
		id, err := parseUUID(filter.DeviceID)
		if err != nil {
			return Page[gen.Alarm]{}, err
		}
		params.DeviceId = &id
	}
	if filter.State != "" {
		state := gen.ListTenantAlarmsParamsState(filter.State)
		params.State = &state
	}
	if filter.Severity != "" {
		severity := gen.ListTenantAlarmsParamsSeverity(filter.Severity)
		params.Severity = &severity
	}
	if filter.AlarmType != "" {
		params.AlarmType = &filter.AlarmType
	}
	if filter.Assignee != "" {
		params.Assignee = &filter.Assignee
	}
	if filter.Page > 0 {
		params.Page = &filter.Page
	}
	if filter.PageSize > 0 {
		params.PageSize = &filter.PageSize
	}

	resp, err := c.api.ListTenantAlarmsWithResponse(ctx, tenant, &params)
	if err != nil {
		return Page[gen.Alarm]{}, err
	}
	if resp.JSON200 == nil {
		return Page[gen.Alarm]{}, failedResponse(resp.HTTPResponse, resp.Body)
	}
	return Page[gen.Alarm]{
		Items:      resp.JSON200.Items,
		Total:      int64(resp.JSON200.Total),
		Page:       resp.JSON200.Page,
		PageSize:   resp.JSON200.PageSize,
		TotalPages: resp.JSON200.TotalPages,
	}, nil
}

// AckAlarm acknowledges one alarm.
func (c *Client) AckAlarm(ctx context.Context, alarmID string) error {
	tenant, err := c.requireTenant()
	if err != nil {
		return err
	}
	id, err := parseUUID(alarmID)
	if err != nil {
		return err
	}
	resp, err := c.api.AckAlarmWithResponse(ctx, tenant, id)
	if err != nil {
		return err
	}
	if resp.HTTPResponse.StatusCode < 200 || resp.HTTPResponse.StatusCode >= 300 {
		return failedResponse(resp.HTTPResponse, resp.Body)
	}
	return nil
}

// AssignAlarm assigns one alarm to a user. Pass an empty assigneeID to
// clear the current assignment.
func (c *Client) AssignAlarm(ctx context.Context, alarmID, assigneeID string) error {
	tenant, err := c.requireTenant()
	if err != nil {
		return err
	}
	id, err := parseUUID(alarmID)
	if err != nil {
		return err
	}
	body := gen.AssignAlarmRequest{}
	if assigneeID != "" {
		assignee, err := parseUUID(assigneeID)
		if err != nil {
			return err
		}
		body.AssigneeId = &assignee
	}
	resp, err := c.api.AssignAlarmWithResponse(ctx, tenant, id, body)
	if err != nil {
		return err
	}
	if resp.HTTPResponse.StatusCode < 200 || resp.HTTPResponse.StatusCode >= 300 {
		return failedResponse(resp.HTTPResponse, resp.Body)
	}
	return nil
}

// ListAlarmComments returns the audit-comment thread of one alarm.
func (c *Client) ListAlarmComments(ctx context.Context, alarmID string) ([]gen.AlarmComment, error) {
	tenant, err := c.requireTenant()
	if err != nil {
		return nil, err
	}
	id, err := parseUUID(alarmID)
	if err != nil {
		return nil, err
	}
	resp, err := c.api.ListAlarmCommentsWithResponse(ctx, tenant, id)
	if err != nil {
		return nil, err
	}
	if resp.JSON200 == nil {
		return nil, failedResponse(resp.HTTPResponse, resp.Body)
	}
	return *resp.JSON200, nil
}

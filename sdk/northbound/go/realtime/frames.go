// Copyright (C) 2026 YIQISOFT
// SPDX-License-Identifier: Apache-2.0

// Package realtime is the WebSocket client for the NereidLink /ws
// channel. It owns one multiplexed connection, automatic reconnect with
// capped jittered backoff, subscription replay, per-subscription bounded
// delivery channels and proactive token-renewal reconnection.
//
// GA delivery semantics (see docs/protocols/northbound/integration-spec.md):
// the server processes only the subscribe control frame, so delivery is
// at-most-once per connection. Frames missed while disconnected are not
// replayed; reconcile state through REST after each reconnect using the
// OnReconnect hook. The client still sends unsubscribe/resume/reauth
// frames to remain wire-compatible with the post-GA replay protocol.
package realtime

import "encoding/json"

// Resource type identifiers accepted in subscribe frames. They mirror
// the server constants in internal/gatewayapi/constants.go and must not
// drift; the core package's WS contract test guards the wire names.
const (
	ResourceTelemetry      = "telemetry"
	ResourcePresence       = "presence"
	ResourceAlarm          = "alarm"
	ResourceNotification   = "notification"
	ResourceCommandTask    = "command_task"
	ResourceProbeTask      = "probe_task"
	ResourceOTATask        = "ota_task"
	ResourceDeviceEvent    = "device_event"
	ResourceConnector      = "connector"
	ResourceModelInventory = "model_inventory"
	ResourceSecretBinding  = "secret_binding"
	ResourceMember         = "member"
	ResourceAttribute      = "attribute"
	ResourceShadow         = "shadow"
)

// Control frame op values. Only OpSubscribe is processed by GA servers.
const (
	OpSubscribe   = "subscribe"
	OpUnsubscribe = "unsubscribe"
	OpResume      = "resume"
	OpReauth      = "reauth"
)

// Error codes the /ws endpoint can emit.
const (
	CodeInvalidFrame            = "WS_INVALID_FRAME"
	CodeUnsupportedSubscription = "WS_UNSUPPORTED_SUBSCRIPTION"
	CodeQuotaExceeded           = "QUOTA_EXCEEDED"
)

// Resource is the business-resource selector of a subscription. Tenant
// is required for multi-tenant principals; device-scoped resources honor
// Devices (empty means everything the caller may see), while
// tenant-scoped resources ignore it.
type Resource struct {
	Type    string   `json:"type"`
	Tenant  string   `json:"tenant,omitempty"`
	Devices []string `json:"devices,omitempty"`
}

// controlFrame is the client-to-server JSON envelope.
type controlFrame struct {
	Op       string    `json:"op"`
	ID       string    `json:"id,omitempty"`
	Resource *Resource `json:"resource,omitempty"`
	Cursor   uint64    `json:"cursor,omitempty"`
	Token    string    `json:"token,omitempty"`
}

// Frame is one server-to-client message. Data stays raw so callers
// decode only the resource types they use; error frames populate Code
// and Message instead.
type Frame struct {
	Type           string
	SubscriptionID string
	Seq            uint64
	Data           json.RawMessage
	Code           string
	Message        string
}

// Decode unmarshals the frame data into v. It must not be called on an
// error frame.
func (f Frame) Decode(v any) error {
	return json.Unmarshal(f.Data, v)
}

// IsError reports whether the frame is a server error frame.
func (f Frame) IsError() bool { return f.Type == "error" }

// Typed data models for the device-scoped resources, field-compatible
// with the /ws OpenAPI description. Tenant-wide task/connector events
// carry varying payloads and are decoded by the caller from Frame.Data.

// TelemetryPoint is one normalized real-time measurement.
type TelemetryPoint struct {
	Time              string  `json:"time"`
	DeviceID          string  `json:"device_id"`
	MeasurementKey    string  `json:"measurement_key"`
	VDouble           float64 `json:"v_double,omitempty"`
	VString           string  `json:"v_string,omitempty"`
	VBool             *bool   `json:"v_bool,omitempty"`
	ValueType         string  `json:"value_type,omitempty"`
	Quality           string  `json:"quality"`
	RawValue          float64 `json:"raw_value,omitempty"`
	Unit              string  `json:"unit,omitempty"`
	DescriptorVersion int     `json:"descriptor_version,omitempty"`
}

// PresenceEvent is one connection-state boundary.
type PresenceEvent struct {
	Time      string `json:"time"`
	DeviceID  string `json:"device_id"`
	State     string `json:"state"`
	Reason    string `json:"reason"`
	SessionID string `json:"session_id"`
}

// AlarmEvent is one alarm lifecycle frame.
type AlarmEvent struct {
	AlarmID   string         `json:"alarm_id"`
	TenantID  string         `json:"tenant_id"`
	DeviceID  string         `json:"device_id"`
	AlarmType string         `json:"alarm_type"`
	Severity  string         `json:"severity"`
	State     string         `json:"state"`
	StartedAt string         `json:"started_at"`
	ClearedAt string         `json:"cleared_at,omitempty"`
	Details   map[string]any `json:"details,omitempty"`
}

// NotificationEvent is one in-app notification frame.
type NotificationEvent struct {
	NotificationID string `json:"notification_id"`
	TenantID       string `json:"tenant_id"`
	Title          string `json:"title"`
	Body           string `json:"body,omitempty"`
	Severity       string `json:"severity,omitempty"`
	CreatedAt      string `json:"created_at"`
	Read           bool   `json:"read"`
}

// DeviceEvent is a device-published domain event (v1/me/events).
type DeviceEvent struct {
	ID        int64          `json:"id"`
	TenantID  string         `json:"tenant_id"`
	DeviceID  string         `json:"device_id"`
	Time      string         `json:"time"`
	EventType string         `json:"event_type"`
	Severity  string         `json:"severity"`
	Payload   map[string]any `json:"payload"`
}

// AttributeEvent is one changed device attribute key.
type AttributeEvent struct {
	TenantID  string `json:"tenant_id"`
	DeviceID  string `json:"device_id"`
	Scope     string `json:"scope"`
	Key       string `json:"key"`
	Value     any    `json:"value"`
	UpdatedAt string `json:"updated_at"`
	Source    string `json:"source"`
}

// ShadowEvent is the complete post-commit device shadow.
type ShadowEvent struct {
	DeviceID        string         `json:"device_id"`
	TenantID        string         `json:"tenant_id"`
	Desired         map[string]any `json:"desired"`
	Reported        map[string]any `json:"reported"`
	Delta           map[string]any `json:"delta"`
	DesiredVersion  int            `json:"desired_version"`
	ReportedVersion int            `json:"reported_version"`
	Etag            string         `json:"etag"`
	InSync          bool           `json:"in_sync"`
	UpdatedAt       string         `json:"updated_at"`
	Source          string         `json:"source"`
}

// ConnectorEvent signals that a gateway's connector view changed;
// consumers re-fetch the connector list rather than patching from it.
type ConnectorEvent struct {
	Kind      string `json:"kind"`
	TenantID  string `json:"tenant_id"`
	GatewayID string `json:"gateway_id"`
	SpecID    string `json:"spec_id,omitempty"`
	State     string `json:"state,omitempty"`
	Revision  int    `json:"revision,omitempty"`
}

// SecretBindingEvent signals an edge secret delivery change.
type SecretBindingEvent struct {
	Kind       string `json:"kind"`
	TenantID   string `json:"tenant_id"`
	GatewayID  string `json:"gateway_id"`
	SecretName string `json:"secret_name,omitempty"`
	Status     string `json:"status,omitempty"`
	Revision   int    `json:"revision,omitempty"`
}

// MemberEvent signals a tenant membership change (platform admins only).
type MemberEvent struct {
	Kind     string `json:"kind"`
	TenantID string `json:"tenant_id"`
	UserID   string `json:"user_id"`
	ActorID  string `json:"actor_id,omitempty"`
	At       string `json:"at,omitempty"`
}

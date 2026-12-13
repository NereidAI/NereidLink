// Copyright (C) 2026 YIQISOFT
// SPDX-License-Identifier: Apache-2.0

// Package nlk is the northbound (application-side) Go SDK for NereidLink.
//
// It wraps the platform's public northbound surface — versioned REST under
// /v1 and the single /ws real-time channel — so external applications never
// depend on internal transports such as NATS (ADR-0017 §5). The hand-written
// core in this package covers transport, authentication, the unified error
// model, pagination and retries; the generated gen/ package offers one
// method per OpenAPI operation, and the realtime package owns the WebSocket
// connection and its reconnect logic.
//
// Semantics callers can rely on:
//
//   - A Client is safe for concurrent use. The core package starts no
//     goroutines; only the realtime package owns background loops.
//   - Every non-2xx response is decoded into *APIError carrying the global
//     upper-snake-case error code and trace id; branch on Code, never on
//     message text.
//   - List collections are page-based (PaginationEnvelope); empty results
//     are always non-nil slices, matching the server's no-null-arrays
//     contract.
//   - Real-time delivery is at-most-once per WebSocket connection at GA:
//     a dropped connection may miss frames and the caller reconciles via
//     REST snapshots. See the realtime package documentation.
//   - Credentials never appear in logs. Service-account secrets are
//     exchanged for short-lived tokens and renewed lazily before expiry.
package nlk

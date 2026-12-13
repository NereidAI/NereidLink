<!--
 Copyright (C) 2026 YIQISOFT
 SPDX-License-Identifier: Apache-2.0
-->

# NereidLink Northbound Go SDK

The application-side (northbound) Go SDK for NereidLink: typed access to the
platform's public REST API and its single multiplexed WebSocket, without any
dependency on internal transports such as NATS.

> **Status: M1 (2026-12-12).** Transport, authentication, the unified error
> model, pagination, retries and idempotency (M0) plus the generated
> operation layer, ADR-0017 use-case facades and the realtime WebSocket
> package are implemented and tested. See
> [`docs/2026-12-12-northbound-sdk-plan.md`](../../../docs/2026-12-12-northbound-sdk-plan.md)
> and the wire-level
> [`docs/protocols/northbound/integration-spec.md`](../../../docs/protocols/northbound/integration-spec.md).

## Install and versioning

The SDK has no independent tag. Its version follows the repository's
single VERSION derivation exactly like the platform binary:

- no exact git tag at the chosen commit → `0.0.0-dev` (the package
  default for `nlk.Version`);
- a tagged commit → the tag minus its leading `v` (e.g. tag `v0.0.1`
  reports `0.0.1`), injected at build time through
  `-X github.com/nereidai/nereidlink/sdk/northbound/go.Version=$(VERSION)`.

Pin the module by repository commit or platform release tag (Go resolves
nested modules to a pseudo-version when no module-specific tag exists):

```bash
go get github.com/nereidai/nereidlink/sdk/northbound/go@<commit-or-repo-tag>
```

The module is independent from the server module and never imports
`internal/`. Runtime dependencies are limited to `oapi-codegen/runtime`
(generated layer), `google/uuid` (id handling) and `coder/websocket`
(realtime package).

## Layers

| Layer | Package | Role |
|---|---|---|
| Core | `nlk` | Client, credentials, `APIError`, page iterator, retry/idempotency |
| Generated | `nlk/gen` | One method per OpenAPI operation, committed generated code, drift-checked in CI |
| Facades | `nlk` | Scenario methods for devices, profiles, telemetry, commands, alarms, shadow, attributes |
| Realtime | `nlk/realtime` | Single `/ws` connection, reconnect, subscription replay, bounded delivery |

For operations without a curated facade, call `client.API()` to reach the
full generated surface (225 paths).

## REST quickstart

```go
client, err := nlk.NewClient("https://platform.example",
    nlk.WithTenant("0d5..."),
    nlk.WithCredentials(nlk.NewServiceAccountCredential(
        "https://platform.example", "sa_...", "secret")),
)
if err != nil { panic(err) }

page, err := client.ListDevices(ctx, nlk.DeviceListFilter{Page: 1, PageSize: 50})
if err != nil {
    var apiErr *nlk.APIError
    if errors.As(err, &apiErr) {
        // Branch on the stable machine code, never on Message.
        _ = apiErr.Code
    }
    panic(err)
}
```

Runnable examples:

- [`examples/client-overview`](examples/client-overview) — auth + paged iteration
- [`examples/bulk-register-devices`](examples/bulk-register-devices) — idempotent registration
- [`examples/dispatch-command`](examples/dispatch-command) — command/control with error-code branching
- [`examples/alarm-lifecycle`](examples/alarm-lifecycle) — alarm paging, ack, comments

## Realtime quickstart

GA servers process only the `subscribe` frame, so delivery is at-most-once
per connection; use the `OnConnect` hook to REST-reconcile after every
(re)connect. The WebSocket handshake accepts bearer tokens only — use a
service account, not an API key.

```go
rt, err := realtime.NewClient(baseURL, serviceAccountCreds,
    realtime.WithOnConnect(func(ctx context.Context) {
        // gap-fill via REST here; runs on every dial and redial
    }),
)
if err != nil { panic(err) }
go func() { _ = rt.Run(ctx) }()

frames, err := rt.Subscribe("telemetry-main", realtime.Resource{
    Type: realtime.ResourceTelemetry, Tenant: tenantID, Devices: []string{deviceID},
})
for frame := range frames {
    var point realtime.TelemetryPoint
    if err := frame.Decode(&point); err != nil { continue }
    _ = point
}
```

See [`examples/watch-telemetry`](examples/watch-telemetry) for the full
pattern including the gap-fill call. Slow-consumer behavior defaults to
`DropNewest` with a per-subscription drop counter (`Dropped(id)`);
`Block` and `Disconnect` policies are available.

## Conventions

- **Errors:** every non-2xx response decodes to `*nlk.APIError`
  (`Code`, `Message`, `TraceID`, `Details`), accepting the envelope, flat
  and OAuth error-body shapes. Use `nlk.IsCode(err, "DEVICE_NOT_FOUND")`.
- **Pagination:** `nlk.Iterator[T]` walks `PaginationEnvelope` collections
  page by page; empty collections are non-nil slices.
- **Retries:** safe methods (GET/HEAD/OPTIONS) retry on 429/5xx with
  capped jittered backoff and honor `Retry-After` when present; writes are
  attempted once. The platform currently emits no rate-limit headers, so
  lockout codes (`*_LOCKED`) should be treated as terminal by callers.
- **Idempotency:** core write requests send an auto-generated RFC 4122 v4
  `Idempotency-Key`; pin your own with `nlk.WithIdempotencyKey`.
- **Auth:** `BearerCredential`, `APIKeyCredential` (REST only at GA) and
  `ServiceAccountCredential`, which performs the `client_credentials`
  exchange and renews lazily at 80% TTL with no background goroutine.

## Development

```bash
make sdk-northbound-gen     # regenerate gen/ from docs/api/openapi.yaml
make sdk-northbound-check   # fail on spec/generated-code drift
make sdk-northbound         # vet + lint + tests (race) + examples
```

The black-box contract suite runs against a live deployment and skips
without environment variables, so it is safe to run anywhere:

```bash
NL_TEST_BASE_URL=http://127.0.0.1:8080 \
NL_TEST_TENANT=<tenant-uuid> \
NL_TEST_CLIENT_ID=sa_... \
NL_TEST_CLIENT_SECRET=... \
make sdk-northbound-contract
```

Wire-level reference documents live outside the module:
`docs/protocols/northbound/integration-spec.md` (auth, error model,
WebSocket GA semantics, gap-fill recipes) and the generated
`docs/protocols/northbound/error-codes.md` (every server-emitted code
with HTTP status and transport).

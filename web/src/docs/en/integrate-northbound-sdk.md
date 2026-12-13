<!-- Copyright (C) 2026 YIQISOFT; SPDX-License-Identifier: Apache-2.0 -->

# Integrate applications with the northbound Go SDK

The northbound Go SDK lets an external application call the NereidLink
REST API and subscribe to the real-time WebSocket channel without
touching internal transports such as NATS. It lives in the platform
repository at `sdk/northbound/go` as an independent Go module and never
imports internal packages.

## Choose a credential

| Credential | REST | WebSocket | Use for |
|---|---|---|---|
| Service account (`client_credentials`) | yes | yes | Unattended machine integrations; the recommended choice |
| User API key (`X-Api-Key`) | yes | no at GA | Scripts acting as a specific human user; see [user API keys](help:page/integrate-api-keys) |

The WebSocket handshake accepts only a bearer token. An application that
holds an API key and needs real-time data must use a service account.

## Install and versioning

The SDK has no independent release tag. Its version follows the
repository: `0.0.0-dev` on ordinary commits, or the repository tag minus
its leading `v` on a tagged commit, reported by `nlk.Version`. Pin the
module by commit or repository tag; Go resolves the nested module to a
pseudo-version.

```bash
go get github.com/nereidai/nereidlink/sdk/northbound/go@<commit-or-repo-tag>
```

## REST quickstart

```go
client, err := nlk.NewClient(baseURL,
    nlk.WithTenant(tenantID),
    nlk.WithCredentials(nlk.NewServiceAccountCredential(
        baseURL, clientID, clientSecret)),
)
if err != nil {
    return err
}

page, err := client.ListDevices(ctx, nlk.DeviceListFilter{Page: 1, PageSize: 50})
```

Facades cover devices, profiles, telemetry history, commands, alarms,
device shadow and attributes. `client.API()` exposes the full generated
operation surface for everything else.

Conventions:

- every non-2xx response decodes to `*nlk.APIError`; branch on the stable
  `Code`, never on the message text, and quote `TraceID` in support
  requests;
- list endpoints return a pagination envelope; `nlk.Iterator[T]` walks
  the pages and empty collections are non-nil slices;
- write requests carry an `Idempotency-Key`; pin your own when retrying a
  logical operation;
- only safe methods (GET/HEAD/OPTIONS) are retried automatically, with
  capped jittered backoff.

## Real-time quickstart

GA servers process only the `subscribe` control frame, so delivery is
at-most-once per connection: frames missed while disconnected are not
replayed. Reconcile through REST on every (re)connect using the
`OnConnect` hook.

```go
rt, err := realtime.NewClient(baseURL, serviceAccountCreds,
    realtime.WithOnConnect(func(ctx context.Context) {
        // REST gap-fill: snapshot presence, recent telemetry, alarms.
    }),
)
go func() { _ = rt.Run(ctx) }()

frames, err := rt.Subscribe("telemetry-main", realtime.Resource{
    Type: realtime.ResourceTelemetry, Tenant: tenantID,
    Devices: []string{deviceID},
})
for frame := range frames {
    var point realtime.TelemetryPoint
    if err := frame.Decode(&point); err != nil {
        continue
    }
    _ = point
}
```

One connection multiplexes all 14 subscribable resources. Each
subscription has a bounded channel; the default slow-consumer policy
drops the newest frame and counts it in `Dropped(id)`, with `Block` and
`Disconnect` policies available. The client reconnects automatically
with capped exponential backoff and re-dials proactively before the
service-account token expires.

## Further reading

The full wire-level rules — error code vocabulary, WebSocket frame
shapes, quota and rate-limit behavior — are in the repository document
`docs/protocols/northbound/integration-spec.md`, and the SDK plan is in
`docs/2026-12-12-northbound-sdk-plan.md`. For credential creation and
scopes, see (help:page/integrate-api-keys).

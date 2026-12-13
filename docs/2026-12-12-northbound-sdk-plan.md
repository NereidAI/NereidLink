<!--
 Copyright (C) 2026 YIQISOFT
 SPDX-License-Identifier: Apache-2.0
-->

# Northbound Application SDK — Plan

- Date: 2026-12-12
- Status: Proposed; scope decisions locked 2026-12-12 (Go first, in-repo,
  service-account-only WebSocket at GA)
- Owner: NereidLink gateway-api plane
- Related: ADR-0017 (open API governance, §9 commits the Third-Party
  Integration Specification *with the SDK*), ADR-0018 (data forwarding),
  ADR-0020/0030 (single WebSocket, frontend conventions),
  ADR-0021 (identity), ADR-0022 (RBAC), ADR-0041 (user API keys),
  `docs/roadmap/ga.md` (API freeze 2026-12-15; GA week of 2026-12-28),
  `docs/api/openapi.yaml`, `docs/protocols/rest-api.md`

## 1. Background

### 1.1 What exists today

- `sdk/` — southbound **Adapter SDK** (Go, main module): NATS/JetStream
  protocol-adapter framework. `sdk/device/go/` — southbound **device
  firmware SDK** (independent Go module, MQTT/HTTP). There is no
  northbound/application SDK of any kind.
- Northbound surface that an application SDK must wrap:
  - REST: 221 paths (~200 under `/v1`), 35 tags, OpenAPI 3.1.0 in
    `docs/api/openapi.yaml` (14.3k lines), hand-maintained with a parse
    guard (`docs/api/apidocs_test.go`) and a same-change sync rule.
  - WebSocket: a single `/ws` connection, 14 subscribable resource types,
    JSON control/data frames, per-connection monotonic `seq`, error frames
    reusing the REST error-code table.
  - Auth: interactive bearer JWT, user API key (`X-Api-Key`, REST only),
    service-account OAuth2 `client_credentials` at `POST /v1/auth/token`
    (short-lived JWT, no refresh token).
- The web console (`web/src/api/*.ts`, ~45 hand-written modules, and
  `web/src/store/wsStore.ts`) is a de facto TypeScript reference client,
  including reconnect/backoff/resume-replay behavior, but it is React/
  Zustand-coupled and is not published as a package.

### 1.2 Commitment and window

ADR-0017 §9 promises the Third-Party Integration Specification delivered
together with the SDK. The API freezes 2026-12-15 and GA is the week of
2026-12-28: ten working days. The plan therefore optimizes for one complete,
honest, contract-tested SDK rather than four shallow ones.

## 2. Goals and non-goals

### Goals

1. A public Go northbound SDK as an independent module under
   `sdk/northbound/go/`, covering the ADR-0017 frozen MVP use cases with
   typed, ergonomic calls plus full low-level REST surface.
2. A realtime client over `/ws` with single-connection multiplexing,
   automatic reconnect, typed per-resource streams, and a documented
   gap-recovery story.
3. The Third-Party Integration Specification (bilingual help-center entry
   plus a protocol-level doc), closing the ADR-0017 §9 commitment.
4. Contract tests that run against the real server, and CI drift guards so
   the SDK cannot silently diverge from `openapi.yaml`.
5. Every limitation honestly documented; no API behavior the server does
   not actually provide.

### Non-goals at GA

- TypeScript/Python/Java SDKs (generator-based REST clients are a post-GA
  track; the console TS client stays internal).
- Any direct NATS exposure (ADR-0017 §5: applications use only REST/WS).
- Polling helpers for real-time state (architecture rule: server push only).
- Replacing forwarders (ADR-0018): forwarders remain the no-code,
  server-configured egress path. The SDK targets teams building
  applications, not data pipelines.
- Physical-delete or raw-table operations (none exist on the API; the SDK
  invents none).
- Browser/JavaScript support (the Go SDK targets server-side integrations).

## 3. Locked decisions

| # | Decision | Rationale |
|---|---|---|
| D1 | Go is the first and only hand-crafted GA SDK language | Same toolchain and review skills as both existing SDKs; natural fit for service-account machine integrations; zero new CI/release infrastructure language |
| D2 | Code lives in-repo at `sdk/northbound/go/` as an independent Go module (`github.com/nereidai/nereidlink/sdk/northbound/go`) | Mirrors `sdk/device/go`; spec and SDK change land in one PR across the freeze; no cross-repo sync risk during GA crunch |
| D3 | At GA, WebSocket is available only to bearer-JWT principals; service accounts (`client_credentials`) are the supported machine path. User API keys remain REST-only | Avoids changing the authentication surface three days before freeze; the SDK hides token exchange, renewal and reconnect mechanics |
| D4 | OpenAPI is the single source of truth; generated low-level operations + hand-written high-level facades and realtime layer | 200+ endpoints cannot be hand-maintained in ten days; ergonomics and WS still need curated code |
| D5 | The SDK has no independent tag or semver line. Its version follows the repository VERSION derivation (no exact tag → `0.0.0-dev`; tagged commit → tag minus leading `v`), injected into `nlk.Version` via ldflags; consumers pin a commit or repository tag (Go pseudo-version for the nested module) | One version source per repository (Makefile/treaty §19); avoids a second release train during GA and keeps SDK and platform claims identical |

## 4. Contract findings that shape the SDK

### 4.1 Conventions the client must encode

- Error model (ADR-0017): every non-2xx is
  `{"code","message","trace_id","details"}`; codes are upper-snake,
  domain-prefixed, append-only. The SDK exposes a typed `APIError` so
  callers branch on `Code`, never on message strings or HTTP status alone.
- List envelope: `PaginationEnvelope{items,total,page,page_size,total_pages}`
  — page-based, not cursor-based. The SDK provides an `Iterate` helper that
  walks pages and always returns an empty (non-nil) slice on empty results
  (contract invariant: arrays are never `null`).
- Writes accept `Idempotency-Key`; the SDK generates one per logical
  operation by default and lets callers pin their own for safe retries.
- Guardrails: limits are rejected, not clamped (e.g.
  `ACCOUNTING_BAD_LIMIT`); time-range/cursor constraints return typed error
  codes. The SDK validates obvious bounds client-side and surfaces server
  rejections verbatim.
- Auth header matrix: bearer JWT and `X-Api-Key` on ordinary tenant REST;
  bearer-only on credential management and on the WS upgrade.
- Service-account tokens are short-lived with no refresh token: the SDK
  re-runs `client_credentials` before expiry (refresh at 80% of TTL with
  jitter), and never logs the client secret or token.

### 4.2 WebSocket gaps discovered during this plan (blocking items)

The OpenAPI `/ws` description and `wsStore.ts` assume four control ops, but
`internal/gatewayapi/server.go` `serveWS` accepts **only `subscribe`**. The
constants exist (`constants.go`) yet no production code handles them:

| Op (documented) | Server reality | Consequence |
|---|---|---|
| `unsubscribe` | Not implemented; no `Client.unsubscribe` exists; frame answers `WS_UNSUPPORTED_SUBSCRIPTION` | Subscriptions can only be removed by dropping the whole connection. The console currently sends these routinely and swallows the error frame |
| `resume` | Not implemented; `seq` is per-connection and restarts at 1 on every new connection (code comment: JetStream replay "is added with the resume protocol") | No server-side replay after reconnect; missed frames must be recovered through REST |
| `reauth` | Not implemented; the principal is never re-validated after upgrade | A connection outliving its JWT is not forcibly refreshed; SDK must reconnect proactively before token expiry |
| WS + `X-Api-Key` | Upgrade reads only `?access_token=` (`serveWS`) | D3 limitation; documented, not changed at GA |

Additionally, the `/ws` OpenAPI description enumerates 13 resource types but
omits `model_inventory`, which the server already implements and the console
subscribes to — a fifth spec/implementation drift.

**M0 freeze-audit task (must close by 2026-12-15):** for each row, choose
(a) implement before freeze, or (b) correct the spec to match reality and
open a tracked post-GA server ticket. Recommendation: (b) for
`unsubscribe`/`resume`/`reauth` (the clustering P1 calendar cannot absorb
WS protocol work), spec-correct now and make the SDK forward-compatible —
it sends the documented frames when available, tolerates
`WS_UNSUPPORTED_SUBSCRIPTION`, and falls back to REST gap-fill. Implement
all three server-side post-GA without a wire break because the frames are
already specced.

### 4.3 Realtime delivery semantics at GA (to be documented honestly)

- Live frames are **at-most-once per connection**: a dropped connection may
  lose frames between the last observed `seq` and reconnect.
- Recovery is application-level via REST: presence snapshot
  (`listPresence` equivalent), telemetry historical range, alarm/
  notification queries. The SDK ships per-resource `Synchronize()` helpers
  implementing the same snapshot-merge pattern as `wsStore.seedPresenceSnapshot`.
- Slow consumers are evicted server-side: each connection has a bounded
  non-blocking send queue (L-073); a full queue disconnects the client. The
  SDK therefore uses bounded per-subscription channels with an explicit
  slow-handler callback (block / drop-newest / disconnect policy chosen by
  the caller; default drop-newest with a counter), never an unbounded buffer.
- One connection per `Client`, many subscriptions; subscription ids are
  caller-named and stable across reconnects so replay is deterministic.
- Wildcard semantics differ by principal: tenant-wide members get a true
  server wildcard; customer/group-scoped members have it materialized to
  visible devices. The SDK never assumes a wildcard means "all tenants".

## 5. SDK architecture

### 5.1 Module layout

```
sdk/northbound/go/
├── go.mod                      # module github.com/nereidai/nereidlink/sdk/northbound/go
├── doc.go                      # package nlk: overview, semantics, versioning
├── client.go                   # Client, options, HTTP transport, base URL/tenant
├── auth.go                     # CredentialProvider: Bearer, APIKey, ServiceAccount
├── auth_serviceaccount.go      # client_credentials exchange, cached renewal
├── errors.go                   # APIError, code constants generated/derived from spec
├── page.go                     # PaginationEnvelope, page iterator
├── idempotency.go              # Idempotency-Key generation and pinning
├── retry.go                    # safe-verb retry: 429/5xx, Retry-After, backoff caps
├── gen/                        # generated low-level operations/types (oapi-codegen)
├── devices.go profiles.go commands.go telemetry.go alarms.go
├── shadow.go attributes.go rules.go audit.go admin.go   # hand-written facades
├── realtime/
│   ├── client.go               # WS dial, single reader/writer, ping handling
│   ├── subscribe.go            # subscription registry, replay-on-reconnect
│   ├── frames.go               # typed frame unions for all 14 resources
│   ├── gapfill.go              # REST snapshot/backfill helpers
│   └── options.go              # buffer sizes, backoff, slow-consumer policy
├── examples/
│   ├── bulk-register-devices/
│   ├── watch-telemetry/
│   ├── dispatch-command/
│   └── alarm-lifecycle/
└── README.md
```

Dependency rules (CI-enforced): no dependency on `internal/` or the root
module; the hand-written core and facades use only the Go standard
library; the generated `gen/` package adds the single
`github.com/oapi-codegen/runtime` dependency (spike-verified), and the
M1 realtime package adds `github.com/coder/websocket` (already vetted in
this repository); no code generation at build time (generated code is
committed and reviewed).

### 5.2 Layered design

1. **Transport core** — `http.Client` wrapping, request logging hooks,
   `trace_id` propagation into a caller-supplied logger, context-first
   cancellation, TLS and proxy defaults.
2. **Auth layer** — `CredentialProvider` interface; service-account
   implementation owns the token cache and exposes a "token about to expire"
   channel used by the realtime client.
3. **Generated layer (`gen/`)** — one method per OpenAPI operation, request/
   response structs, enum and error-code constants. No hand edits; generated
   with a pinned tool version under `tools/`.
4. **Facade layer** — ADR-0017 MVP use cases as scenario methods (bulk
   register, claim/transfer/decommission, telemetry range/latest/aggregate,
   command dispatch/batch/results, alarm ack/assign/comment, shadow desired
   patch, rule-chain test injection, audit query, member/role admin,
   diagnostics). Facades compose generated calls; they never re-declare wire
   types.
5. **Realtime package** — the only component owning goroutines (one reader,
   one writer, one reconnect timer), mirroring the device-SDK rule that
   everything else is loop-free.

### 5.3 Generation strategy and fallback

- M0 spike (run 2026-12-12, **GO**): oapi-codegen v2.9.0 against
  `openapi.yaml` generates all 225 paths — 423 client methods and 666
  struct types in ~73k lines — and the output compiles with a single
  runtime dependency (`github.com/oapi-codegen/runtime`). The run also
  surfaced and fixed three pre-existing strict-spec defects that lenient
  tooling had tolerated: a string-valued `description` property under
  `quarantine-reasons`, nine paths with undeclared path parameters
  (including the whole `dashboards` collection), and a
  `responses/Error` vs `schemas/Error` typename collision resolved with
  `x-go-name: ErrorResponse`.
- Determinism and drift guard remain required in M1: regeneration is
  pinned to v2.9.0 and `make sdk-northbound-check` diffs committed output.
- The hand-written fallback is no longer the planned path; it stays only
  as a contingency if a post-freeze spec change breaks generation.
- CI drift guard: `make sdk-northbound-check` regenerates into a temp dir
  and diffs; a spec change without regenerated code fails CI, extending the
  existing OpenAPI same-change rule.

## 6. Realtime client behavior

```text
dial (bearer from active CredentialProvider)
  └─> on open: replay all named subscriptions (subscribe frames)
        └─> if server supports resume (future): send resume with last seq
        └─> today: invoke per-subscription REST gap-fill, merge by timestamp/id
reader loop: typed frame dispatch → bounded per-subscription channels
writer loop: control frames only; non-blocking enqueue (L-073 client rule)
on close (non-manual): capped exponential backoff (500ms → 15s, jittered)
on token TTL 80%: service-account refresh; proactively reconnect before
                  expiry because reauth is unimplemented (4.2)
on manual Close: no reconnect, drain channels
```

- All 14 resource types get typed channels and frame structs sourced from
  the same field sets documented in the spec and exercised in `wsStore.ts`.
- `model_inventory` support follows the server regardless of the current
  spec omission (4.2).
- Error frames are not fatal: typed `ErrorFrame` values reach an
  `OnError` hook; subscription-level errors keep the connection alive,
  matching server behavior.
- Quota rejection (`QUOTA_EXCEEDED`, per `constants.go`) surfaces as a
  typed error with the subscription id so callers can reduce subscription
  count.

## 7. Testing strategy

1. **Unit tests (no server)** — `httptest` HTTP stubs and an in-process
   coder/websocket server for frame routing, reconnect/backoff (controllable
   clock), token renewal, idempotency retries, pagination walking, error
   decoding. Pattern follows `ws_slow_client_test.go` and the device SDK's
   in-process mochi tests.
2. **Contract tests (opt-in, compose backend)** — new
   `sdk/northbound/go/contract/` package gated on an env var
   (`NL_TEST_BASE_URL` + service-account credentials), run against the
   docker-compose backend the way `NL_TEST_DATABASE_URL` gates DB tests.
   Every ADR-0017 MVP use case and every WS resource type gets at least one
   happy-path and one authorization-failure case; assertions are derived
   from OpenAPI examples so spec drift fails the suite.
3. **Spec integrity** — extend the API docs test area with assertions for
   the 4.2 reconciliation (every documented WS op is either implemented or
   explicitly marked planned; every implemented resource is documented).
4. **Examples compile in CI** (`go build ./examples/...`), exactly like the
   device SDK.

## 8. Documentation deliverables

- `docs/protocols/northbound/integration-spec.md` — the Third-Party
  Integration Specification: authentication matrix and token lifecycle,
  error model with the full code table reference, pagination/idempotency/
  guardrails, WS lifecycle with the honest 4.3 semantics, quota/rate-limit
  behavior, versioning policy, and the forwarder-vs-SDK decision guide.
- Bilingual help-center docs under
  `web/src/docs/{en,zh}/integrate-northbound-sdk.md` (quickstart, service
  account setup, examples), registered in `src/help/docs.ts` with a wired
  help entry point; `npm run check:i18n` and `npm run check:help` must pass
  and the entry must be verified in the running UI.
- `sdk/northbound/go/README.md` — install, five-minute example, link to the
  spec, versioning and support statement.
- The WS contract drift lesson (documented control ops silently rejected;
  rule: wire frames shipped in specs require a handler-or-planned-marker
  test) is enforced directly by
  `internal/gatewayapi/ws_contract_spec_test.go`; this repository has no
  separate LESSONS_LEARNED inventory.

## 9. Build, CI and release wiring

- Makefile targets mirroring the device SDK:
  `sdk-northbound-test`, `-vet`, `-lint`, `-examples`, `-check`
  (generation drift) and an aggregate `sdk-northbound`; plus the opt-in
  `sdk-northbound-contract` live-deployment suite and
  `northbound-error-codes`/`-check` for the generated error catalog.
- CI: the SDK gates run in `.github/workflows/ci.yml` as a third
  independent job (backend / frontend / northbound SDK); the backend job
  additionally runs `northbound-error-codes-check`. Contract tests stay
  opt-in through the make target — no CI workflow currently provides the
  required compose infrastructure, so they are run manually against a
  live deployment and must never enter the per-PR gate.
- Release: no submodule tag handling is needed because the SDK carries
  no independent tag — the Makefile example build injects the same
  git-derived VERSION as the platform binary. `release.yml` runs an
  `sdk-sbom` job that attaches a CycloneDX source SBOM of
  `sdk/northbound/go` to the GitHub release, since the reusable
  workflow's image SBOMs describe container contents only and the SDK
  ships as source. Apache-2.0 headers and DCO apply to every file.

## 10. Milestones

| Milestone | Dates | Deliverables |
|---|---|---|
| M0 — freeze readiness | 12/12 → 12/15 | WS contract reconciliation decisions and spec corrections (4.2); generator spike with go/no-go; module skeleton, auth/errors/pagination/retry core; Makefile + CI job; integration-spec outline |
| M1 — feature complete | 12/16 → 12/21 | Generated REST layer (or MVP fallback); all ADR-0017 facades; realtime package with reconnect, gap-fill, proactive token reconnect; four examples; unit tests |
| M2 — GA readiness | 12/22 → 12/27 (closed 2026-12-13) | Compose contract tests green; integration spec final; bilingual help docs wired; README; VERSION/ldflags verification and repo-level SBOM coverage; soak-style reconnect test (72h-style disconnect/reconnect cycles at small scale) |
| GA | week of 12/28 | Ships inside the platform release; `nlk.Version` reports the repository tag-derived VERSION, no SDK-specific tag |

### M0 outcome (closed 2026-12-12, ahead of the 12/15 freeze)

- WS contract reconciled in `openapi.yaml`: GA implementation status stated
  explicitly (only `subscribe` processed; the other three ops are reserved
  and answer `WS_UNSUPPORTED_SUBSCRIPTION`), `model_inventory` documented,
  per-connection seq/at-most-once semantics stated, `QUOTA_EXCEEDED`
  documented. Drift is now CI-guarded by
  `internal/gatewayapi/ws_contract_spec_test.go`.
- Generator spike **GO** (oapi-codegen v2.9.0; 225 paths, 423 methods,
  666 types; compiles; single runtime dep). Spike also fixed three strict-
  spec defect classes that lenient tooling had tolerated (malformed
  `description` property, nine paths with undeclared path parameters,
  Error component name collision via `x-go-name`).
- Module `sdk/northbound/go/` created (independent Go 1.24 module, stdlib-
  only): client transport, three credential providers incl. lazy
  service-account renewal, dual-shape error decoder, generic page
  iterator, idempotency-key generator, jittered safe-verb retry; full
  unit-test suite and one compiling example; vet/golangci/tests/examples
  green via `make sdk-northbound`; third CI job added.
- Integration spec outline at `docs/protocols/northbound/integration-spec.md`
  with M1/M2 open items; SDK README published.
- Open question 1 (nested-submodule tagging) resolved 2026-12-13 by
  decision D5-revised: no SDK-specific tag; the module follows the
  repository VERSION via ldflags, so `release.yml` needs no submodule
  tag handling.

### M1 outcome (closed 2026-12-12)

- Generated layer committed at `sdk/northbound/go/gen/` (oapi-codegen
  v2.9.0, pinned; 73k lines, all 225 paths); `make sdk-northbound-gen`
  regenerates and `make sdk-northbound-check` fails CI on spec/code drift
  by diffing a temp regeneration. The generator pulls
  `oapi-codegen/runtime`, `google/uuid` and (via the realtime package)
  `coder/websocket`; module `go` directive moved to 1.26.0.
- Core Client now constructs the generated client with a shared HTTP
  transport and credential request editor; `Client.API()` exposes the
  full operation surface. Facade layer added for the ADR-0017 core use
  cases: devices (list/filter/iterate/get/register/decommission/bulk),
  profiles, telemetry history, command dispatch + batch tasks, alarms
  (list/ack/assign/comments), shadow (get/desired/report), attributes
  (list/put/delete). All IDs accepted as strings and validated as UUIDs
  at the boundary; non-2xx translates to `*APIError`.
- `realtime` package: single multiplexed WS, jittered capped reconnect
  (500ms→15s), subscription replay on redial, proactive reconnection at
  80% token TTL (reauth is unimplemented server-side), 14 resource
  constants and typed frame models, per-subscription bounded channels
  with DropNewest/Block/Disconnect policies and drop counters, error
  frames via hook, `OnConnect` gap-fill hook, unsubscribe local cleanup
  with forward-compatible frame. Race-tested with an in-process WS
  server: auth, routing, error frames, replay, slow consumer, renewal.
- Five examples (client-overview plus the four planned: bulk-register,
  watch-telemetry, dispatch-command, alarm-lifecycle), all compiling in
  CI.
- Integration spec §6 completed via header audit: no
  Retry-After/RateLimit headers exist; 429 always carries a domain code
  (`QUOTA_EXCEEDED`, `PROBE_*`, `*_LOCKED`) and lockout codes are
  effectively terminal.
- Tooling note: local golangci-lint could not type-check any nested
  module with dependencies because the workstation sets GOROOT and
  GOPATH to the same directory while GOTOOLCHAIN redirects to a
  module-cache toolchain; a standalone Go under /tmp/opencode/go
  restores correct linting. CI's setup-go layout is unaffected; no
  repository change needed.

### M2 outcome (closed 2026-12-13, ahead of the 12/27 window)

- **Versioning corrected (D5-revised):** the SDK carries no independent
  tag. `nlk.Version` defaults to `0.0.0-dev` and is overridable via
  `-ldflags -X ...nlk.Version=$(VERSION)` with the same git-derived
  Makefile VERSION as the platform binary; asserted by
  `version_test.go` (fails under an injected value, passes by default);
  the example build target injects VERSION. The single-version-source rule
  applies to every future SDK in this repository.
- **Soak test:** `realtime/soak_test.go` drives 8 redial/replay cycles
  against a flaky in-process WS server, asserting subscription replay on
  every reconnect, frame delivery on the stabilized final connection,
  clean Run/Close shutdown and goroutine reclamation. Runs under -race.
- **Contract suite:** `sdk/northbound/go/contract/` (opt-in, gated on
  `NL_TEST_BASE_URL`/`NL_TEST_CLIENT_ID`/`NL_TEST_CLIENT_SECRET`,
  `make sdk-northbound-contract`, never in per-PR CI). All five tests
  executed green against the local compose-backed backend on 2026-12-13
  with a provisioned `contract-suite` service account: token exchange
  (incl. wrong-secret `invalid_client`), public healthz, typed APIError
  envelope, pagination/no-null-arrays, and the WS upgrade/subscription
  contract. 403/`WS_UNSUPPORTED_SUBSCRIPTION` remain accepted contract
  outcomes for scope-limited accounts.
- **Bilingual help center:** `integrate-northbound-sdk` EN/ZH quickstart
  registered in `src/help/docs.ts` (integration group, order 22) and
  cross-linked from both API-keys guides. `check:help` (45 documents),
  `check:i18n`, tsc, ESLint and the production build all green; verified
  in the running Vite dev server (raw module transform, glob
  registration) with the backend on :8080 reporting `0.0.0-dev`.
- **Error-code catalog:** `tools/error-codes-gen` AST generator produces
  `docs/protocols/northbound/error-codes.md` — 317 distinct codes
  (312 REST, 3 OAuth, 3 WebSocket) with observed HTTP statuses,
  transport and source handlers. `make northbound-error-codes-check`
  runs in the backend CI job; catalogs of literals scattered across call
  sites must be generated, never hand-maintained.
- **Integration spec finalized:** status moved to Final; §3 links the
  generated catalog; §9 records M2 closure; new §10 gives per-resource
  REST gap-fill recipes (all 14 WS resources mapped to facade/generated
  calls and REST paths) plus five reconciliation rules.
- **Release/SBOM:** `release.yml` gains an `sdk-sbom` job attaching a
  CycloneDX source SBOM of `sdk/northbound/go` to the GitHub release —
  image SBOMs cannot cover the source-only nested module. No submodule
  tag handling is needed (open question 1 closed).
- **Inventory:** the help-center catalog gained the bilingual
  `integrate-northbound-sdk` topic (cross-linked from the API-keys guides),
  and `docs/product/FEATURE-HIGHLIGHTS.{en,zh}.md` gained a Northbound
  application SDK bullet in the Developer Ecosystem section. This
  repository has no FEATURES.md or LESSONS_LEARNED.md; the governing
  rules from those records are kept in this plan and enforced by tests.
- **Gates:** `make sdk-northbound` (vet/golangci/test -race/examples
  with ldflags), root `gofmt`/`go vet`/`make lint` (0 issues)/`go build`
  (full embedded binary)/66-package test suite, `sdk-northbound-check`
  and `northbound-error-codes-check` drift checks, web
  lint/tsc/build/check:help/check:i18n — all green. The generator itself
  is lint-clean under the root config (no deprecated parser/GOROOT APIs,
  no new module dependencies).

## 11. Risks

| Risk | Mitigation |
|---|---|
| Freeze-day spec/implementation drift (4.2) lands undocumented | M0 freeze audit is the first blocking task; spec integrity test (§7.3) makes recurrence fail CI |
| oapi-codegen OpenAPI 3.1 gaps | Time-boxed spike with explicit exit criteria; hand-written MVP fallback preserves the facade/realtime schedule |
| GA "no data loss" expectation vs at-most-once WS reality | §4.3 semantics stated in the spec and README; `Synchronize()` gap-fill shipped; server replay remains a named post-GA deliverable, not an implied behavior |
| Ten-day capacity collision with P0/P1 clustering work | Scope is one language and the frozen MVP use-case list; generated layer absorbs surface area; no server protocol work is scheduled inside the GA window |
| Independent-module dependency leakage | CI check forbids `internal/` imports and audits the dependency list; coder/websocket is the only allowed third-party runtime dep |
| Service-account secret handling in customer environments | Examples read credentials from env/config, never args or logs; security-sprint checklist review of the SDK auth code |

## 12. Post-GA backlog (tracked, not promised for GA)

1. Server-side `resume` (JetStream cursor replay), `unsubscribe`, `reauth`,
   then SDK activation of the already forward-compatible paths.
2. WebSocket authentication for user API keys (short-lived WS ticket
   exchange preferred over sending long-lived keys on the upgrade line).
3. TypeScript, Python and Java SDKs on the shared generator pipeline, each
   with a hand-written realtime layer; console TS client evaluated for
   extraction into the published TS SDK.
4. Observability hooks (OpenTelemetry spans, metrics, structured logging
   interface) and quota/rate-limit header contract formalization.
5. ADR-0017 §9 observation-mode → enforcement-mode tooling for third-party
   integration governance.

## 13. Open questions

1. ~~Confirm `release.yml` publishes nested Go submodule tags~~ Resolved
   2026-12-13: no submodule tags; D5-revised pins the SDK to repository
   VERSION via ldflags.
2. ~~Quota/rate-limit response headers~~ Closed 2026-12-12: none exist;
   see integration spec §6.
3. Whether a later ADR (next number: 0042) should ratify D1–D5, or this
   document plus ADR-0017 amendment is sufficient.

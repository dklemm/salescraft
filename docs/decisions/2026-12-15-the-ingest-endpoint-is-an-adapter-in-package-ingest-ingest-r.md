---
title: 'The ingest endpoint is an adapter in package ingest; ingest.record''s contract comes before its handler'
date: 2026-12-15
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [inbound]              # one or two of the spec's areas, e.g. invoicing
spec: [§3.10, §4.1]          # the docs/SPEC.md section(s)
tests: [server/internal/ingest/endpoint_test.go, server/internal/httpapi/exposed_test.go, server/internal/app/ingest_test.go]
superseded-by:               # set later: the file of the decision that replaced it
from: inbound/06             # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Task inbound/06 builds the ingest endpoint (`POST /ingest/v1/events`) and the key verification, but
the command each event runs as, `ingest.record`, is built by inbound/07. The acceptance test of 06 is
`server/internal/ingest/endpoint_test.go`, and the task may not touch `server/cmd/crmd`.

## Decision

- The endpoint lives in `server/internal/ingest` (`ingest.Endpoint`), an adapter like REST (§4.1:
  "REST / MCP / ingest ─▶ command layer"): it authenticates the request as the key's integration actor
  and calls the command layer's `Run` for each event; it writes nothing itself but the key's last use
  (as sign-in touches sessions). It answers errors through `httpapi.WriteProblem`/`httpapi.WriteError`,
  so its problems are the API's. Its OpenAPI operation is added by `ingest.Describe` through
  `httpapi.SpecWith`.
- The contract of `ingest.record` is fixed in step 06: input `ingest.RecordInput` (`productId`,
  `businessLineId`, `event`), output `ingest.RecordOutput` (`personId`, `leadId`), and
  `ingest.ErrDuplicateEvent` (`409 ingest_event_duplicate`, which rolls the run back) for an event id
  sent before, which the endpoint answers as `duplicate`. Any other `*command.Error` is the event's
  `invalid` result with its code; any other error fails the request with 500. Step 07 defines the
  handler with exactly these types; until a registry holds `ingest.record`, the endpoint answers
  `503 ingest_unavailable`.
- REST never routes a command needing `ingest` or `operator` (`httpapi.Exposed`), and the contract does
  not list them.
- The server is given ingest through `app.WithIngest(store, secrets)`, an option of `app.Commands` and
  `App.MountAPI`, so their existing callers keep compiling. Without it ingest is off. `crmd serve`
  passes it once a task that owns `server/cmd/crmd` wires `config.IngestKey` (step 07 or its own task).
- HKDF is the standard library's `crypto/hkdf` (Go 1.24+); no new dependency.

## Alternatives turned down

- **The endpoint in `httpapi`**: its tests would be `httpapi`'s, not the acceptance file of the task,
  and `httpapi` would import the ingest types and the key store.
- **A placeholder `ingest.record` in step 06** (one that records nothing): it would answer `created`
  for events that are not recorded, which is a claim the code does not keep.
- **New required parameters on `app.Commands` and `App.MountAPI`**: they would break `crmd`'s
  `main.go`, outside the task's paths.
- **`golang.org/x/crypto/hkdf`**: an extra module where the standard library has the same function.

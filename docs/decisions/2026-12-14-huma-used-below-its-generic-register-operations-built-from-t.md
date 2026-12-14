---
title: 'huma used below its generic Register: operations built from the command registry, schema validation in the adapter, OpenAPI 3.1 committed'
date: 2026-12-14
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [architecture]         # one or two of the spec's areas, e.g. invoicing
spec: ["4.2", "5.3"]         # the docs/SPEC.md section(s)
tests: [server/internal/httpapi/openapi_test.go, server/internal/httpapi/commands_test.go]  # the tests that pin it
superseded-by:               # set later: the file of the decision that replaced it
from: foundation/03          # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Task foundation/03: "every registered command is exposed under `/v1` automatically from the registry",
with huma on chi (spec §4.2), and `make gen` exporting `api/openapi.yaml` from the registry.

## Decision

- **huma v2.41.0 (MIT) with its chi adapter (`humachi`).** huma's `Register[I, O]` needs the input and
  output types at compile time, which a registry of erased commands cannot supply. So `httpapi`
  builds each `huma.Operation` itself from the command's `reflect.Type`s (schemas from huma's
  registry, so huma's struct tags apply: `minLength`, `doc`, ...), adds it with
  `OpenAPI().AddOperation`, and serves it with `Adapter().Handle`. One function (`describe`) builds the
  operation for both `httpapi.Spec` (the committed document) and `httpapi.Mount` (the routes); a test
  checks the mounted routes equal the document's operations.
- **The adapter validates the body against the input schema** (`huma.Validate`, unknown properties
  refused) and answers 422 `invalid_input` with every reason (`errors: [{location, message}]`);
  malformed JSON or headers are 400, bodies over 1 MiB 413. Then it decodes into the input type and
  calls `command.Layer.Run`; it holds no rules of its own.
- **No huma routes of its own** (docs, `/openapi.json`, `/schemas`) and no `$schema` link transformer:
  the document is committed as `api/openapi.yaml`, and bodies are exactly the schemas.
- **OpenAPI 3.1** (huma's native output), checked to work with oasdiff and supported by
  openapi-typescript. `uuid.UUID` is described as `type: string, format: uuid` (a type alias in the
  schema registry).
- **Shape:** `POST /v1/commands/<name>`; headers `Idempotency-Key` and `If-Match` (the expected
  version as an entity tag); response header `Idempotent-Replayed: true` on a replay; `x-permission`
  on each operation names its permission; tag = the command's area.
- `server/cmd/openapi` writes the document (`make gen`); `make lint-server` fails when the committed one
  differs, and so does `TestCommittedSpecIsCurrent`.

## Alternatives turned down

- **`huma.Register` per command, with the registration closure captured in `command.Define`:** puts
  HTTP shape (paths, headers, status codes) into the command package, which MCP must not depend on.
- **Hand-written per-command HTTP handlers:** contradicts "exposed automatically from the registry"
  and E11 parity.
- **Spec-first generation (ogen, oapi-codegen):** spec §4.2 makes the Go definitions the source of truth.
- **OpenAPI 3.0.3 via huma's `DowngradeYAML`:** lossy (nullable types, examples); not needed by the
  tools in use.

## Conventions taken during the build

- Request body limit 1 MiB.
- Schema validation happens before authorisation, so an actor without the permission who sends an
  invalid body gets 422 rather than 403; authentication still comes first (401).

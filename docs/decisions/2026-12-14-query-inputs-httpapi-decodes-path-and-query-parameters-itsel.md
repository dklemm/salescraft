---
title: 'Query inputs: httpapi decodes path and query parameters itself from huma tags'
date: 2026-12-14
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [api]                  # one or two of the spec's areas, e.g. invoicing
spec: ["§5.3"]               # the docs/SPEC.md section(s)
tests: [server/internal/httpapi/queries_test.go, server/internal/httpapi/paging_test.go]
superseded-by:               # set later: the file of the decision that replaced it
from: crm-core/01            # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

docs/proposals/crm-core.md §3.4: "`httpapi.DefineQuery` learns a typed input (path ids and query
parameters as a struct with huma tags), so list and detail routes are defined like commands (step 1)",
with keyset paging (`cursor`, `limit` 1–200, default 50; answers `{<items>, nextCursor}`).

## Decision

`httpapi.DefineQuery[In, Out]` takes an input struct whose fields are tagged `path:"id"` or
`query:"name"` plus huma's validation tags. httpapi reads the fields with reflection, describes them as
OpenAPI parameters with `huma.SchemaFromField`, and on each request decodes and validates them with
`huma.Validate` itself, after authentication, answering every reason at once as `422 invalid_input`
(`query.<name>`, `path.<name>`). An input it cannot serve (an untagged field, a float, a map, a path
segment without its field) panics when the query is defined. Paging is `httpapi.Page` (embedded in the
input), `httpapi.NextPage` (embedded in the answer), and `EncodeCursor` / `DecodeCursor` / `Paginate`:
the cursor is the last item's sort key as JSON, base64url, opaque to clients; readers take typed keys and
fetch limit+1 rows.

## Alternatives turned down

- **`huma.Register` with huma's own input handling:** huma would parse and validate the parameters, but
  validates before our authenticator runs (an anonymous request would learn the schema's refusals before
  being told to sign in), answers its own error shape rather than our problem body, and the query adapter
  already serves through `Adapter().Handle` like the commands do. Matching both would mean replacing
  huma's error and middleware plumbing per operation.
- **chi URL parameters and hand-written parsing per query:** no schema in the OpenAPI document, so the
  generated client would not know the parameters (E2).
- **Signed (HMAC) cursors:** a cursor is only a position in a listing the reader filters by scope in SQL;
  a forged one shows nothing the reader may not see, so signing adds a key to manage for no protection.

## Conventions taken during the build

- Query parameters the input does not name are ignored, as HTTP APIs usually do.
- A path id that is not a UUID is `422 invalid_input` at `path.id`, like any other invalid parameter.
- `nextCursor` is absent (not null) on the last page.

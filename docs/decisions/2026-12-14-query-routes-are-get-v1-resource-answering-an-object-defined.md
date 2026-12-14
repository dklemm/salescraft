---
title: 'Query routes are GET /v1/<resource> answering an object, defined beside the commands'
date: 2026-12-14
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [architecture]         # one or two of the spec's areas, e.g. invoicing
spec: ['2', '5.3']           # the docs/SPEC.md section(s)
tests: [server/internal/httpapi/queries_test.go, server/internal/app/commands_test.go, server/internal/auth/account_test.go]
superseded-by:               # set later: the file of the decision that replaced it
from: foundation/06          # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

The members page (task foundation/06) needs the members, the business lines and the open invites over
REST; §2 had the Go queries (`workspace.Reader`) and §5.3 said queries "will be resource-style GET
routes under /v1", but none was exposed, and nothing listed invites. The locale switch in the user
menu needs a way to keep the person's choice (`users.locale` existed, no command changed it).

## Decision

- **`httpapi.Query`**: an operation id (`<resource>.list`), a path below `/v1/`, an optional
  permission (published as `x-permission`), a summary and an answer type; `DefineQuery` binds the
  function that reads for the actor. `MountQueries` serves them with the same authenticator as the
  commands; refusals are the reader's `*command.Error`, answered as problem+json like commands'.
  `app.Queries(store, auth)` lists the server's queries and `app.OpenAPI()` generates the contract
  from the commands and queries together.
- **Answers are objects** (`{members}`, `{businessLines}`, `{invites}`), so fields such as paging can be
  added compatibly, with `Cache-Control: no-store` (names and emails).
- **Who may read is the reader's rule**: members and lines for every member (as §2 already said);
  open invites for permission `members` (`auth.Service.OpenInvites` asks `command.Allowed`, the one
  permission table).
- **`user.set_locale`** is a command of the auth package's public set (permission `account`, so never
  an agent), updating the global `users` row in the request's tenant transaction, with its event in
  that workspace.

## Alternatives turned down

- Queries as huma's typed `huma.Register` handlers: the commands already use huma below its generic
  registration (decision "huma used below its generic register"); one style for both.
- Bare arrays as answers: no room to add paging or totals without a breaking change.
- Keeping the language only in the browser (localStorage): the choice would not follow the person to
  another device, and the emails sent to them (R-4.5.10) use `users.locale`.

---
title: 'Client error reports go to POST /v1/client-errors, without a session, limited per address'
date: 2026-12-14
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [api, observability]   # one or two of the spec's areas, e.g. invoicing
spec: ['§5.3']                # the docs/SPEC.md section(s)
tests: [server/internal/httpapi/clienterrors_test.go, web/src/api/report.test.ts, web/src/app/App.test.tsx]
superseded-by:               # set later: the file of the decision that replaced it
from:                        # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

The review loop (finding web#3) found that the web app neither reported its own failures nor showed
the trace id, and had no error boundary, while CLAUDE.md ("Observable, with quiet logs", E9) requires
client errors to be reported through our own endpoint.

## Decision

- `POST /v1/client-errors` (operation `client_errors.report`, `server/internal/httpapi/clienterrors.go`)
  takes `{kind: render|unhandled|network, name, message, path, status, traceId}` and logs it once at
  error level as `client error`, with the path cut before any query or fragment (links carry tokens
  after `#`). It writes nothing to the database, so it is no command.
- It needs the workspace host (ResolveWorkspace) but no session, so failures on the sign-in pages are
  reported too. It is limited per client address (`auth.ClientErrorsPerIP`, 30 per 15 minutes;
  `429 too_many_attempts` beyond).
- The web app reports: render errors (an error boundary around the routes, which shows the generic
  message), errors nothing caught (`error`, `unhandledrejection`), and `network` errors that had an
  answer (a status, e.g. a 502 page of the proxy). It does not report API problems with a trace id
  (the server logged its 500s already: logged once) nor requests that got no answer at all (the
  report would not arrive either, and an offline laptop is no failure of ours).
- The generic error text shows the trace id of the answer when there is one ("Reference: …"), so a
  person can quote it.

## Alternatives turned down

- A command (`client_error.report`): commands write the database and an event; a report only logs.
- Needing a session: the sign-in pages could not report, and those are where a broken release shows
  first.
- Reporting every ApiError, 5xx included: the server logs its own failures once already.
- Sending reports to an external service: one more moving part and a processor of our users' data.

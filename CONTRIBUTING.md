# Contributing

Thank you for helping. Bug reports, ideas and pull requests are all welcome; for anything larger than a
fix, open an issue first so we can agree on the approach before you build it.

## Getting set up

The tool versions are pinned in `mise.toml` (Go, Node, golangci-lint, govulncheck, uv); install them
with [mise](https://mise.jdx.dev): `mise install`. You also need Docker for the tests that run against
a real Postgres and for the browser suite.

- `scripts/try.sh` runs the whole app with demo data on <http://localhost:8080>.
- For work on the web app, run crmd on port 8080 (`scripts/try.sh` will do) and `npm run dev` in
  `web/`: Vite serves the app and proxies the API to it.
- `make gen` regenerates the generated code (sqlc, the OpenAPI spec in `api/openapi.yaml`, the
  TypeScript client). Never edit generated code by hand.

## The gate

`make check` must pass before a change is merged; CI runs it on every pull request. It runs the
linters, the Go and web unit tests (with coverage thresholds), duplication and vulnerability checks,
the deployment checks and the browser journeys in Chromium, Firefox and WebKit (`make e2e`).
`make check-static` is all but the browser journeys.

## How we build

The full rules are in [CLAUDE.md](CLAUDE.md), which human and AI contributors both follow. The ones
that matter most:

- **The spec comes first.** [docs/SPEC.md](docs/SPEC.md) says how the product behaves; a change of
  behaviour changes the spec in the same pull request. Decisions that someone could revisit (a
  dependency, a pattern, a product choice) are written down in [docs/decisions/](docs/decisions/).
- **Tests come with the code.** Every function and endpoint gets tests in the same change; property
  tests for anything with an invariant; code that touches the database is tested against a real
  Postgres, never a mock; every bug fix gets a test that fails without it.
- **Every change is a command.** All writes go through the server's command layer, which authorises,
  applies the agent policy and the outreach rules, validates and writes the event. The REST API, MCP and
  the web app are thin adapters over it.
- **Tenancy is enforced by Postgres.** Every tenant table has `workspace_id` and row-level security,
  and a test that one workspace cannot see another's rows.
- **Quiet logs, no personal data.** Errors are logged once, where handled, and only for real failures;
  no secrets or personal data in logs, traces or metrics.
- **Every language reads as written for its market.** The app ships in twelve locales; new text needs
  all twelve, written idiomatically, not translated word for word.
- **No country-specific rules in code.** Rules that differ by country (such as outreach rules) are data.

The repository also holds the working files of the method the project is built with: `.agents/` (the
handover between working sessions), `.claude/review/` (the review loop's state), `docs/proposals/`,
`docs/tasks/` and `docs/assumptions/` (behaviour built on an assumption, waiting to be confirmed).

## Licence

By contributing you agree that your contribution is licensed under the project's [MIT licence](LICENSE).

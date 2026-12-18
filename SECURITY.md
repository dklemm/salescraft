# Security

## Reporting a vulnerability

Please report security problems privately, through GitHub's
[private vulnerability reporting](../../security/advisories/new) for this repository ("Report a
vulnerability" on the Security tab), not in a public issue. Include what you found, how to reproduce it
and what it affects. We will acknowledge your report, keep you informed while we fix it, and credit you
in the advisory if you wish.

## Supported versions

Fixes are made on the main branch and released in the next version. Run the latest release.

## What the CRM does to stay safe

The design is in [docs/SPEC.md](docs/SPEC.md), §4.5 "Security". In short:

- every workspace's data is isolated by Postgres row-level security, checked by a test for every table;
- passwords are hashed with Argon2id; sessions are server-side, with CSRF protection and rate limits;
- agents are untrusted: their policies and the outreach rules are enforced on the server, and text
  stored in the CRM is handed to them marked as data;
- secrets are never logged, and API tokens, OAuth tokens and links are stored only as hashes;
- the container image runs as a non-root user, its base images and every CI action are pinned, and
  dependencies are checked for known vulnerabilities on every change.

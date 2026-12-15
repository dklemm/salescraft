---
title: 'Notes rendered with react-markdown, without raw HTML or images'
date: 2026-12-15
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [web]                  # one or two of the spec's areas, e.g. invoicing
spec: [R-3.7.5, R-5.1.11]    # the docs/SPEC.md section(s)
tests: [web/src/features/timeline/Timeline.test.tsx]
superseded-by:               # set later: the file of the decision that replaced it
from: crm-core/10
---

## Trigger

Task crm-core/10 shows notes on the timeline. R-3.7.5 stores a note's body as Markdown, and a note can
be written by an agent or copied from an email, so its text is untrusted.

## Decision

The web app renders note bodies with `react-markdown` 10.1.0 (MIT, pinned in `web/package.json`), in
`web/src/features/timeline/Markdown.tsx`:

- no `rehype-raw`: raw HTML in a note is shown as text, never parsed;
- links keep only `http:`, `https:` and `mailto:` addresses (`noteUrl`); others become plain text;
  links open in a new tab with `rel="noopener noreferrer nofollow"`;
- images are dropped (their alt text stays), so a note cannot load a tracking pixel or an outside
  picture when someone opens a record.

## Alternatives turned down

- An in-house Markdown renderer: less code to ship, but CommonMark has many edge cases, and a parser
  of our own would need its own fuzzing and upkeep.
- `marked` or `markdown-it` with `dangerouslySetInnerHTML` and a sanitiser (DOMPurify): two
  dependencies and an HTML string to trust; react-markdown builds React elements and never parses HTML.
- `rehype-raw` with `rehype-sanitize`: lets notes carry HTML, which nothing needs and which widens what
  untrusted text can do.
- Plain text only: notes are Markdown by the spec (R-3.7.5), and lists and links are what people
  write.

---
title: FormField wires its control through React context
date: 2026-12-15
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [ux]                   # one or two of the spec's areas, e.g. invoicing
spec: [docs/SPEC.md §4.2]    # the docs/SPEC.md section(s)
tests: [web/src/ui/base/FormField.test.tsx, web/src/ui/base/Select.test.tsx] # the tests that pin it
superseded-by:               # set later: the file of the decision that replaced it
from: design-system/03       # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Building the base components (task design-system/03). docs/proposals/design-system.md §3.2 asks for a
`FormField` (label, hint, error wired with `aria-describedby` and `aria-invalid`) that replaces
`ui/Field.tsx`, and for separate `TextInput`, `PasswordInput`, `Textarea` and `Select` components. It
does not say how the field reaches the control it wraps.

## Decision

`FormField` takes one control as its child and gives it its wiring through a React context: the control
calls `useFieldControl(props)` (`web/src/ui/base/FormField.tsx`), which, inside a field, sets the id the
label points to (the field's, always, so the label names the control), joins the caller's
`aria-describedby` with the field's hint and error ids, and sets `aria-invalid` while the field has an
error. Outside a field the control keeps exactly what the caller passed. `TextInput`, `PasswordInput`,
`Textarea` and `Select` (on the Radix trigger button) use it. Checkbox, Switch and RadioGroup carry their
own label, since their label sits beside the control.

## Alternatives turned down

- **A render prop** (`<FormField label>{(props) => <TextInput {...props} />}</FormField>`): explicit, but
  every form repeats the spread, and forgetting it loses the label silently.
- **`cloneElement` on the child:** React discourages it; it breaks when the child is wrapped (a
  fragment, a component of the feature's own) and hides where the props come from.
- **One `Field` component per control kind** (`TextField`, `SelectField`, …), as `ui/Field.tsx` does
  for inputs: doubles the components and their props for each control.

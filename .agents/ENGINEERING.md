# This project's engineering principles

The generic principles E1–E10 (how we build, whatever the stack) come from the discipline plugin:
/discipline:engineering in Claude Code, or `discipline doc engineering`. Cite them by number in
decisions, proposals and review findings. The short, binding form is in `CLAUDE.md`.

This file holds the principles specific to this product, numbered on after the generic ones, each with
the reason. A rule here that would hold in any project belongs in the plugin instead.

**E11. Parity between people and agents.** Every command a person can run in the UI exists over REST
and MCP with the same validation, authorisation and event, except the small denylist in docs/SPEC.md
(admin and security commands). A test checks that every command is exposed on every adapter.
Reason: the product's promise is that an agent can do what a human can.

**E12. Policy lives on the server.** What an agent may do (auto / propose / deny) and whom anyone may
contact (outreach rules) is decided in the command layer from data, and its refusals name the rule.
Reason: we don't control the agents that call us; prompts and clients can't be trusted to hold a rule.

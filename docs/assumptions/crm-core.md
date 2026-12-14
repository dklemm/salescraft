# Assumptions: CRM core (lines, pipelines, people, organisations, deals and board, activities, notes, Today, custom fields, audit trail, search)

Proposal: [docs/proposals/crm-core.md](../proposals/crm-core.md) · its tasks: `discipline tasks list --proposal crm-core`

<!-- Questions the spec didn't settle while the proposal was built. Each was built on the recommended option
(ticked), unless it is marked blocking. To answer, tick the question: with the ticked option unchanged it
confirms what was built; tick another option instead (and untick the built one), or "Other:" with a few
words, to have it changed. Agents process answered questions into decisions and move them to Settled.
Reference: /discipline:working, "Deciding, assuming, asking". -->

## Open

- [ ] **A1. When does a deal rot?** — built (docs/proposals/crm-core.md §Q1)
  Answered with the recommendation when the proposal was accepted (build all of v0.1.0, accept with recommendations).
  - [x] when nothing has touched it (a stage change or a completed activity) for its stage's rotting threshold in days, like Pipedrive _(recommended, built)_
  - [ ] when it has been in its current stage longer than the threshold, whatever happened meanwhile
  - [ ] Other:

- [ ] **A2. Lost reasons:** — built (docs/proposals/crm-core.md §Q2)
  Answered with the recommendation when the proposal was accepted (build all of v0.1.0, accept with recommendations).
  - [x] a list per workspace kept in settings (seeded with "Price", "Timing", "Chose a competitor", "No budget", "No response", "Other"), required when marking a deal lost, with an optional comment _(recommended, built)_
  - [ ] free text only
  - [ ] Other:

- [ ] **A3. Does creating a business line create its first pipeline?** — built (docs/proposals/crm-core.md §Q3)
  Answered with the recommendation when the proposal was accepted (build all of v0.1.0, accept with recommendations).
  - [x] yes, the dialog offers a template (consulting, SaaS sales, generic, or none) and creates both in one step _(recommended, built)_
  - [ ] no, pipelines are always created separately
  - [ ] Other:

- [ ] **A4. Custom fields for one business line:** — built (docs/proposals/crm-core.md §Q4)
  Answered with the recommendation when the proposal was accepted (build all of v0.1.0, accept with recommendations).
  - [x] only on records that belong to a line (relationships, deals, leads); person and organisation fields are workspace-wide, and line-specific facts about a person go on their relationship _(recommended, built)_
  - [ ] also on people and organisations, shown only to people who can see that line
  - [ ] Other:

- [ ] **A5. When merging two people or organisations that both have a relationship with the same line, which wins?** — built (docs/proposals/crm-core.md §Q5)
  Answered with the recommendation when the proposal was accepted (build all of v0.1.0, accept with recommendations).
  - [x] the survivor's status, basis and owner; tags united; `do_not_contact` from either side always wins _(recommended, built)_
  - [ ] the person merging chooses per line in the dialog
  - [ ] Other:

- [ ] **A6. How are deals ordered in a board column?** — built (docs/proposals/crm-core.md §Q6)
  Answered with the recommendation when the proposal was accepted (build all of v0.1.0, accept with recommendations).
  - [x] by hand (drag), new deals at the top _(recommended, built)_
  - [ ] a fixed sort (expected close date, then value); dragging only changes stage
  - [ ] Other:

- [ ] **A7. Who can own a deal or be assigned an activity?** — built (docs/proposals/crm-core.md §Q7)
  Answered with the recommendation when the proposal was accepted (build all of v0.1.0, accept with recommendations).
  - [x] members with access to the record's line; agents are never owners in v0.1 _(recommended, built)_
  - [ ] members and agents
  - [ ] Other:

- [ ] **A8. Demo data:** — built (docs/proposals/crm-core.md §Q8)
  Answered with the recommendation when the proposal was accepted (build all of v0.1.0, accept with recommendations).
  - [x] only through `crmd admin seed-demo` into a workspace without CRM data, fictional names on reserved `.example` domains _(recommended, built)_
  - [ ] also a "Load sample data" button for new workspaces in the app
  - [ ] Other:

- [ ] **A9. What does global search cover?** — built (docs/proposals/crm-core.md §Q9)
  Answered with the recommendation when the proposal was accepted (build all of v0.1.0, accept with recommendations).
  - [x] names, emails, phones, domains and deal titles (leads join with `inbound`), typo-tolerant _(recommended, built)_
  - [ ] also the text of notes and activities
  - [ ] Other:

- [ ] **A10. Contact basis of a relationship created by hand:** — built (docs/proposals/crm-core.md §Q10)
  Answered with the recommendation when the proposal was accepted (build all of v0.1.0, accept with recommendations).
  - [x] `cold` unless the person chooses another, the safe default for the outreach rules _(recommended, built)_
  - [ ] a required choice every time
  - [ ] Other:

- [ ] **A11. Weighted value of a deal:** — built (docs/proposals/crm-core.md §Q11)
  Answered with the recommendation when the proposal was accepted (build all of v0.1.0, accept with recommendations).
  - [x] value × its stage's win probability _(recommended, built)_
  - [ ] as (a), but a deal may override the probability
  - [ ] Other:

- [ ] **A12. Which currencies are offered (GET /v1/currencies, and so the web's currency picker)?** — built (task crm-core/01 · server/internal/money/iso4217.go; docs/SPEC.md §4.4 (Money))
  The proposal only says 'the SIX List One table'. Funds codes (for example US Dollar next day, Chilean Unidad de Fomento) are not currencies people price deals in.
  - [x] ISO 4217 List One currencies with a numeric minor unit, without the funds codes (BOV, CHE, CHW, CLF, COU, MXV, USN, UYI, UYW, XAD): 155 codes _(recommended, built)_
  - [ ] Every List One code with a numeric minor unit, funds codes included (165 codes; adds exponent-4 units such as CLF and UYW)
  - [ ] A short curated list of common trading currencies
  - [ ] Other:

- [ ] **A13. What happens with query parameters a query does not name?** — built (task crm-core/01 · server/internal/httpapi/queries.go (decodeQuery); docs/SPEC.md §5.3)
  Ignoring them is the usual HTTP practice and lets clients send extra tracking parameters. Refusing them would catch typos such as ?stauts=.
  - [x] They are ignored _(recommended, built)_
  - [ ] They are refused with 422 invalid_input
  - [ ] Other:

- [ ] **A14. What does a path id that is not a UUID answer (for example /v1/people/abc)?** — built (task crm-core/01 · server/internal/httpapi/queries.go; docs/SPEC.md §5.3)
  No spec rule covers malformed ids. 422 tells the client the mistake is theirs, and it shows nothing a 404 wouldn't.
  - [x] 422 invalid_input at path.id, like any other invalid parameter _(recommended, built)_
  - [ ] 404 <thing>_not_found, as if no such record existed
  - [ ] Other:

- [ ] **A15. A query reader's own invalid_input refusal is answered as a body error of a command** — built (server/internal/httpapi/commands.go:382)
  Review (behaviour): SPEC §5.3 puts a query's schema refusals at path.<name>/query.<name>. It does not say where a reader's own refusal goes (command.Invalid(invalid_input, ...), a rule no schema can express), or what detail it carries.
  - [x] Report it at location "query" with the detail "the path or query parameters break the query's rules" _(recommended, built)_
  - [ ] Have readers name the exact parameter (query.<name>), which needs a field on command.Error
  - [ ] Keep location "body" and the command detail (current behaviour)
  - [ ] Other:
  <!-- review: {"file": "server/internal/httpapi/commands.go", "lens": "behaviour", "title": "A query reader's own invalid_input refusal is answered as a body error of a command", "unit": "server-core"} -->

- [ ] **A16. What are the twelve named line colours?** — built (task crm-core/02 · server/internal/workspace/business_line.go (Colours); server/migrations/00005_pipelines.sql CHECK; docs/SPEC.md R-3.2.1)
  The proposal says 'one of the design system's 12 named line colours', but the design-system proposal names none.
  - [x] indigo, blue, cyan, teal, green, lime, amber, orange, tomato, pink, violet, brown (Radix-style names that avoid plain red, so lines don't read as errors) _(recommended, built)_
  - [ ] Let the design system define the names first and change the data here to match
  - [ ] Free hex colours chosen per line
  - [ ] Other:

- [ ] **A17. Which colour and currency does a new line get when none is chosen?** — built (task crm-core/02 · server/internal/workspace/business_line.go (defaultColour, DefaultCurrency, lineDefaults); docs/SPEC.md R-3.2.1)
  The new fields have to be optional, because adding a required request field would be a breaking API change.
  - [x] Colour: the first one no line in use has, then the colours in turn. Currency: the usual one for the workspace's default locale (USD for en-US, GBP for en-GB, CHF for de-CH, SEK, NOK, DKK; EUR for the others) _(recommended, built)_
  - [ ] Make both required on business_line.create
  - [ ] Always EUR and indigo
  - [ ] Other:

- [ ] **A18. Can an archived line, product, pipeline or lost reason be changed?** — built (task crm-core/02 · server/internal/pipeline/*.go, server/internal/workspace/business_line.go; docs/SPEC.md §3.2)
  The spec says archived records stay but does not say whether they can still be edited.
  - [x] No: 409 <thing>_archived until it is restored. Archiving something already archived (or restoring a line in use) succeeds and changes nothing _(recommended, built)_
  - [ ] Yes: archiving only hides it from lists
  - [ ] Other:

- [ ] **A19. What is the pipeline created together with a business line called?** — built (task crm-core/02 · server/internal/workspace/business_line.go createBusinessLine; docs/SPEC.md R-3.2.2)
  Answer A3 creates both in one step but does not name the pipeline.
  - [x] The line's own name _(recommended, built)_
  - [ ] The template's name, localised (for example 'Consulting pipeline')
  - [ ] A name the person types in the dialog
  - [ ] Other:

- [ ] **A20. Which stages, win probabilities and rotting thresholds do the templates have?** — built (task crm-core/02 · server/internal/pipeline/templates.go; server/internal/i18n/locales/*.json; docs/SPEC.md R-3.2.5)
  The proposal names the templates but not their stages. A test pins the code to the spec table.
  - [x] consulting: Lead in 10%/14d, Discovery 20/14, Proposal sent 50/21, Negotiation 70/14, Contract sent 90/7. saas_sales: Qualified 10/14, Demo 25/14, Trial 40/21, Proposal 60/14, Negotiation 80/14. generic: Qualified 10/14, Contact made 20/14, Meeting scheduled 40/14, Proposal made 60/21, Negotiation 80/14 _(recommended, built)_
  - [ ] Pipedrive's default stages for every template
  - [ ] Other:

- [ ] **A21. When does a workspace get its six standard lost reasons, and in which language?** — built (task crm-core/02 · server/internal/pipeline/templates.go seedLostReasons; docs/SPEC.md R-3.2.7)
  Answer A2 says the list is seeded but not when. Doing it with the first pipeline also covers workspaces created before this step.
  - [x] With its first pipeline, if it has no lost reasons yet, in the language of the person creating it _(recommended, built)_
  - [ ] When the workspace is created, in its default locale (workspaces that already exist would need a migration)
  - [ ] Other:

- [ ] **A22. How does the API say a stage never rots?** — built (task crm-core/02 · server/internal/pipeline/pipeline.go Stage, stages.go; docs/SPEC.md R-3.2.6)
  stage.update changes only the fields given, so null cannot both mean 'unchanged' and 'never rots'.
  - [x] rottingDays 0 means never (stored as NULL in the database) _(recommended, built)_
  - [ ] A nullable rottingDays, which would need a separate 'clear' flag on stage.update
  - [ ] Other:

- [ ] **A23. In which language are template stage names written when an agent or crmd creates the pipeline?** — built (task crm-core/02 · server/internal/pipeline/templates.go localeOf; docs/SPEC.md R-3.2.5)
  The proposal says 'the creating person's locale' but agents and crmd have no locale.
  - [x] The workspace's default locale (people get their own locale) _(recommended, built)_
  - [ ] Always en-US
  - [ ] Other:

- [ ] **A24. Do products, pipelines and lost reasons get a restore command?** — built (task crm-core/02 · server/internal/pipeline; docs/tasks/crm-core/02-lines-products-pipelines-stages.md (Built))
  Only business lines have restore in the design, so something archived by mistake cannot be brought back.
  - [x] No, only archive, as the proposal's command table lists _(recommended, built)_
  - [ ] Add product.restore, pipeline.restore and lost_reason.restore
  - [ ] Other:

- [ ] **A25. Does a member with only some lines see the products and pipelines of the other lines?** — built (task crm-core/02 · server/internal/pipeline/queries.go; docs/SPEC.md §3.2 (Queries))
  R-2.6 hides deals, leads and relationships of other lines but says nothing about the catalogue.
  - [x] No, they see only their own lines' products and pipelines; lost reasons belong to the whole workspace _(recommended, built)_
  - [ ] Yes, the catalogue is workspace-wide
  - [ ] Other:

- [ ] **A26. What are the twelve named line colours?** — built (task crm-core/02 · server/internal/workspace/business_line.go (Colours); server/migrations/00005_pipelines.sql CHECK; docs/SPEC.md R-3.2.1)
  The proposal says 'one of the design system's 12 named line colours', but the design-system proposal names none.
  - [x] indigo, blue, cyan, teal, green, lime, amber, orange, tomato, pink, violet, brown (Radix-style names that avoid plain red, so lines don't read as errors) _(recommended, built)_
  - [ ] Let the design system define the names first and change the data here to match
  - [ ] Free hex colours chosen per line
  - [ ] Other:

- [ ] **A27. Which colour and currency does a new line get when none is chosen?** — built (task crm-core/02 · server/internal/workspace/business_line.go (defaultColour, DefaultCurrency, lineDefaults); docs/SPEC.md R-3.2.1)
  The new fields have to be optional, because adding a required request field would be a breaking API change.
  - [x] Colour: the first one no line in use has, then the colours in turn. Currency: the usual one for the workspace's default locale (USD for en-US, GBP for en-GB, CHF for de-CH, SEK, NOK, DKK; EUR for the others) _(recommended, built)_
  - [ ] Make both required on business_line.create
  - [ ] Always EUR and indigo
  - [ ] Other:

- [ ] **A28. Can an archived line, product, pipeline or lost reason be changed?** — built (task crm-core/02 · server/internal/pipeline/*.go, server/internal/workspace/business_line.go; docs/SPEC.md §3.2)
  The spec says archived records stay but does not say whether they can still be edited.
  - [x] No: 409 <thing>_archived until it is restored. Archiving something already archived (or restoring a line in use) succeeds and changes nothing _(recommended, built)_
  - [ ] Yes: archiving only hides it from lists
  - [ ] Other:

- [ ] **A29. What is the pipeline created together with a business line called?** — built (task crm-core/02 · server/internal/workspace/business_line.go createBusinessLine; docs/SPEC.md R-3.2.2)
  Answer A3 creates both in one step but does not name the pipeline.
  - [x] The line's own name _(recommended, built)_
  - [ ] The template's name, localised (for example 'Consulting pipeline')
  - [ ] A name the person types in the dialog
  - [ ] Other:

- [ ] **A30. Which stages, win probabilities and rotting thresholds do the templates have?** — built (task crm-core/02 · server/internal/pipeline/templates.go; server/internal/i18n/locales/*.json; docs/SPEC.md R-3.2.5)
  The proposal names the templates but not their stages. A test pins the code to the spec table.
  - [x] consulting: Lead in 10%/14d, Discovery 20/14, Proposal sent 50/21, Negotiation 70/14, Contract sent 90/7. saas_sales: Qualified 10/14, Demo 25/14, Trial 40/21, Proposal 60/14, Negotiation 80/14. generic: Qualified 10/14, Contact made 20/14, Meeting scheduled 40/14, Proposal made 60/21, Negotiation 80/14 _(recommended, built)_
  - [ ] Pipedrive's default stages for every template
  - [ ] Other:

- [ ] **A31. When does a workspace get its six standard lost reasons, and in which language?** — built (task crm-core/02 · server/internal/pipeline/templates.go seedLostReasons; docs/SPEC.md R-3.2.7)
  Answer A2 says the list is seeded but not when. Doing it with the first pipeline also covers workspaces created before this step.
  - [x] With its first pipeline, if it has no lost reasons yet, in the language of the person creating it _(recommended, built)_
  - [ ] When the workspace is created, in its default locale (workspaces that already exist would need a migration)
  - [ ] Other:

- [ ] **A32. How does the API say a stage never rots?** — built (task crm-core/02 · server/internal/pipeline/pipeline.go Stage, stages.go; docs/SPEC.md R-3.2.6)
  stage.update changes only the fields given, so null cannot both mean 'unchanged' and 'never rots'.
  - [x] rottingDays 0 means never (stored as NULL in the database) _(recommended, built)_
  - [ ] A nullable rottingDays, which would need a separate 'clear' flag on stage.update
  - [ ] Other:

- [ ] **A33. In which language are template stage names written when an agent or crmd creates the pipeline?** — built (task crm-core/02 · server/internal/pipeline/templates.go localeOf; docs/SPEC.md R-3.2.5)
  The proposal says 'the creating person's locale' but agents and crmd have no locale.
  - [x] The workspace's default locale (people get their own locale) _(recommended, built)_
  - [ ] Always en-US
  - [ ] Other:

- [ ] **A34. Do products, pipelines and lost reasons get a restore command?** — built (task crm-core/02 · server/internal/pipeline; docs/tasks/crm-core/02-lines-products-pipelines-stages.md (Built))
  Only business lines have restore in the design, so something archived by mistake cannot be brought back.
  - [x] No, only archive, as the proposal's command table lists _(recommended, built)_
  - [ ] Add product.restore, pipeline.restore and lost_reason.restore
  - [ ] Other:

- [ ] **A35. Does a member with only some lines see the products and pipelines of the other lines?** — built (task crm-core/02 · server/internal/pipeline/queries.go; docs/SPEC.md §3.2 (Queries))
  R-2.6 hides deals, leads and relationships of other lines but says nothing about the catalogue.
  - [x] No, they see only their own lines' products and pipelines; lost reasons belong to the whole workspace _(recommended, built)_
  - [ ] Yes, the catalogue is workspace-wide
  - [ ] Other:

- [ ] **A36. Pipelines, stages and products of an archived business line can still be changed and added to** — built (server/internal/pipeline/pipelines.go:475)
  Review (behaviour): R-3.2.1 says an archived line has nothing added to it and is not changed until business_line.restore. The code only refuses product.create and pipeline.create, because LockLine checks the line's archivedAt. lockOpenPipeline (pipelines.go:475), lockStage (stages.go:291) and lockProduct (products.go:328) never look at the line. Example: an owner archives line L. stage.create on one of L's pipelines still adds a stage (createStage -> lockOpenPipeline only checks the pipeline's own archivedAt). stage.update, stage.reorder, stage.delete, pipeline.update, pipeline.archive, product.update and product.archive also succeed on L's records. Assumption A28 covers archived products, pipelines and lost reasons themselves. It does not say whether the records of an archived line are frozen too, so a user may see changes in a line they took out of use.
  - [x] Freeze the line's whole catalogue. Lock the line (LockLine, which already returns ErrBusinessLineArchived) in lockOpenPipeline, lockStage and lockProduct for the commands that change records, add one test per command that asserts 409 business_line_archived after business_line.archive, and list the choice under A28 in docs/assumptions/crm-core.md. _(recommended, built)_
  - [ ] Current: only new products and pipelines are refused in an archived line; its existing pipelines, stages and products can still be changed, and stages can be added
  - [ ] Freeze the line's whole catalogue: every product, pipeline and stage command on a record of an archived line answers 409 business_line_archived until the line is restored
  - [ ] Refuse additions only (stage.create, product.create, pipeline.create) and allow renames and archiving
  - [ ] Other:
  <!-- review: {"file": "server/internal/pipeline/pipelines.go", "lens": "behaviour", "title": "Pipelines, stages and products of an archived business line can still be changed and added to", "unit": "server-crm"} -->

- [ ] **A37. stage.update does not raise the pipeline's version, but R-3.2.6 says every change to its stages does** — built (server/internal/pipeline/stages.go:129)
  Review (behaviour): R-3.2.6 says the pipeline's version is raised by 'every change to its stages'. updateStage writes only the stage and never calls touched(), so renaming a stage or changing its win probability or rotting threshold leaves Pipeline.version unchanged. The field's doc in pipeline.go:114 narrows this to 'added, removed or reordered'. Example: a client caches GET /v1/pipelines by pipeline version (stages are embedded in Pipeline). After another admin renames a stage, the client keeps the old stage name because the pipeline still reports the same version. A stage.reorder sent with the old pipeline version also succeeds.
  - [x] In updateStage, call TouchPipeline when changes is not empty, so the pipeline's version changes whenever its embedded stages do. Test that stage.update raises Pipeline.version, and keep the spec wording as it is. _(recommended, built)_
  - [ ] Current: only stage create, delete and reorder raise the pipeline's version, and the spec wording is narrowed to match
  - [ ] stage.update also raises the pipeline's version (call touched() in updateStage), so the version of the Pipeline object, which embeds its stages, is a reliable freshness marker
  - [ ] Other:
  <!-- review: {"file": "server/internal/pipeline/stages.go", "lens": "behaviour", "title": "stage.update does not raise the pipeline's version, but R-3.2.6 says every change to its stages does", "unit": "server-crm"} -->

- [ ] **A38. With archived lines now left out of GET /v1/business-lines, the members page cannot name or show archived lines in a member's access** — built (web/src/api/queries.ts:98)
  Review (behaviour): This change makes GET /v1/business-lines leave out archived lines unless ?archived=true is set (R-3.2.1). useBusinessLines calls it without the flag. On the members page, a member whose chosen access includes an archived line falls back in labels.ts to the count wording ('2 lines') even for an owner who can see every line. The comment there explains the fallback as 'lines the reader may not see', which is no longer the only cause. In the member editor, AccessPicker shows no checkbox for the archived line, but toggle() keeps its id, so a save silently grants access to it again and nobody can remove it. The spec does not say how archived lines appear in a member's access, or whether they can be granted or removed there.
  - [x] Option 2: name archived lines in labels and let the editor untick them, but never offer them to grant. This needs a separate query key for the archived=true list so the line switcher keeps showing only lines in use. Add a Members test with a member whose access includes an archived line. _(recommended, built)_
  - [ ] Current: the members page lists only lines in use; archived lines in a member's access are unnamed and cannot be seen or removed in the editor
  - [ ] The members page fetches lines with archived=true (under its own query key) to name them in labels. AccessPicker shows an archived line the member already has, marked archived, so it can be unticked, but does not offer it to members who lack it
  - [ ] Archiving a line removes it from every member's chosen access on the server
  - [ ] Other:
  <!-- review: {"file": "web/src/api/queries.ts", "lens": "behaviour", "title": "With archived lines now left out of GET /v1/business-lines, the members page cannot name or show archived lines in a member's access", "unit": "web"} -->

- [ ] **A39. How are several refused custom values reported?** — built (task crm-core/03 · server/internal/customfield/validate.go (InvalidValuesError); docs/SPEC.md R-3.8.6)
  The proposal says 'every reason', but command.Error carries one reason and httpapi is outside this task's paths.
  - [x] One 422 invalid_input whose single reason lists every refusal by key ('custom.<key>: message; ...', at most 20, then a count) _(recommended, built)_
  - [ ] One errors[] entry per value at body.custom.<key>, which needs a location field on command.Error (in server/internal/command, which this task does not own)
  - [ ] Other:

- [ ] **A40. What clears a custom value, and can a required field be cleared?** — built (task crm-core/03 · server/internal/customfield/validate.go (Normalise, Validate); docs/SPEC.md R-3.8.6)
  The proposal says 'required fields are required on create' and nothing about clearing a value.
  - [x] null, a blank text or URL, or an empty multi_select clears a field on update; clearing a required field is 422; on create a cleared optional field is left out _(recommended, built)_
  - [ ] Only null clears; a blank string is refused
  - [ ] A required field can be cleared on update; only create checks it
  - [ ] Other:

- [ ] **A41. Where must a field's label be unique?** — built (task crm-core/03 · server/migrations/00006_custom_fields.sql (custom_field_defs_label); docs/SPEC.md R-3.8.2)
  The spec says nothing. Two lines may each want a 'Contract type' field.
  - [x] Among fields in use of the same entity type and scope (the workspace, or one line), whatever its case: 409 custom_field_label_taken _(recommended, built)_
  - [ ] Among all fields in use of the entity type, across scopes
  - [ ] No label uniqueness
  - [ ] Other:

- [ ] **A42. How are custom fields ordered and reordered?** — built (task crm-core/03 · server/internal/customfield/commands.go (ReorderCustomFields); docs/SPEC.md R-3.8.5)
  The proposal has a position and a reorder command but no scope for them.
  - [x] Per entity type and scope; custom_field.reorder names every field in use of one scope; a record shows the workspace's fields before its line's _(recommended, built)_
  - [ ] One order per entity type across the workspace and every line
  - [ ] Other:

- [ ] **A43. How does custom_field.update change a select field's options?** — built (task crm-core/03 · server/internal/customfield/commands.go (checkOptionsUpdate, checkOptions); docs/SPEC.md R-3.8.3)
  The proposal says options have stable keys, and records may hold them.
  - [x] The whole new list in order: new keys add options, an option is archived rather than dropped, and leaving one out is 422; at least one option stays in use _(recommended, built)_
  - [ ] Separate commands to add, rename and archive options
  - [ ] Options may be removed freely
  - [ ] Other:

- [ ] **A44. Can the key of an archived field be used again?** — built (task crm-core/03 · server/migrations/00006_custom_fields.sql (custom_field_defs_key); docs/SPEC.md R-3.8.2, R-3.8.4)
  Archived fields' values stay in the records' custom JSON. Reusing a key would mix the old and new meanings.
  - [x] No: keys are unique per entity type including archived fields (409 custom_field_key_taken), and an archived field's values cannot be written _(recommended, built)_
  - [ ] Yes, once the field is archived
  - [ ] Other:

- [ ] **A45. What does businessLine on GET /v1/custom-fields filter to?** — built (task crm-core/03 · server/internal/store/queries/custom_fields.sql (ListCustomFields); docs/SPEC.md §3.8 Query)
  A deal form needs both sets. The settings screen can still filter by businessLineId on the client.
  - [x] The fields a record of that line has: the workspace-wide fields and the line's own _(recommended, built)_
  - [ ] Only the fields defined for that line
  - [ ] Other:

## Settled

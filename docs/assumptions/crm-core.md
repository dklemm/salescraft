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

- [ ] **A46. What does relationship.delete do, and can a deleted relationship come back?** — built (task crm-core/04 · server/internal/contact/relationships.go (DeleteRelationship); migrations/00007 (unique indexes only on relationships in use); docs/SPEC.md R-3.3.4)
  The proposal lists relationship.delete with no restore, while SPEC §3.12 soft-deletes user-facing records. Deleting a do_not_contact relationship removes that standing from the line.
  - [x] Soft delete: the relationship leaves every list and page and stays in the database for the record. There is no restore; relationship.create can add the subject to the line again as a new relationship _(recommended, built)_
  - [ ] Hard delete (only the event keeps it)
  - [ ] Soft delete plus a relationship.restore command
  - [ ] Other:

- [ ] **A47. Which status does a relationship created without one get?** — built (task crm-core/04 · server/internal/contact/relationships.go createRelationship; docs/SPEC.md R-3.3.4)
  A10 settles the contact basis default (cold) but not the status.
  - [x] prospect _(recommended, built)_
  - [ ] A required choice every time
  - [ ] Other:

- [ ] **A48. Who owns a person, organisation or relationship created without ownerId?** — built (task crm-core/04 · server/internal/contact/contact.go ownerOf; docs/SPEC.md R-3.3.5)
  A7 says who may own a record, not who owns one by default. Pipedrive defaults to the creator.
  - [x] The person who created it, when they are a member (with access to the line, for a relationship); agents and crmd own nothing _(recommended, built)_
  - [ ] Nobody until someone is chosen
  - [ ] Other:

- [ ] **A49. How does an update clear a field?** — built (task crm-core/04 · server/internal/contact/people.go, organisations.go, relationships.go (Update*Input); docs/SPEC.md R-3.3.1, R-3.3.5)
  The update commands change only the fields given, so null cannot mean both 'unchanged' and 'clear'. Same problem as A22 (rottingDays 0).
  - [x] "" clears a text field or country; the nil UUID (00000000-0000-0000-0000-000000000000) removes the owner; [] empties a list; null clears a custom value _(recommended, built)_
  - [ ] A separate clear list on each update command
  - [ ] Nullable fields that distinguish absent from null
  - [ ] Other:

- [ ] **A50. What does person.update answer when the new emails include one another person has (organisation.update likewise for a domain)?** — built (task crm-core/04 · server/internal/contact/people.go replaceEmails; organisations.go replaceDomains; docs/SPEC.md R-3.3.2, R-3.3.3)
  The spec covers create (answer the existing record), not update.
  - [x] 409 person_email_taken (organisation_domain_taken), whose message names the other record so the user can merge _(recommended, built)_
  - [ ] Move the address to this person
  - [ ] Silently drop that address
  - [ ] Other:

- [ ] **A51. Are the relationships of an archived business line frozen?** — built (task crm-core/04 · server/internal/contact/contact.go lockLine; relationships.go; docs/SPEC.md R-3.3.4)
  R-3.2.1 says an archived line is not changed and nothing is added to it. A36 froze the line's catalogue (pipelines, stages, products); relationships are the line's records.
  - [x] Yes: relationship.create, update and delete in an archived line are 409 business_line_archived until the line is restored _(recommended, built)_
  - [ ] Only new relationships are refused; existing ones can still change
  - [ ] Other:

- [ ] **A52. Which organisation size buckets are there?** — built (task crm-core/04 · server/internal/contact/contact.go Sizes; migration 00007 CHECK; docs/SPEC.md R-3.3.3)
  The proposal says 'size bucket' without naming the buckets.
  - [x] 1-10, 11-50, 51-200, 201-500, 501-1000, 1001-5000, 5001+ (or not known) _(recommended, built)_
  - [ ] Pipedrive's buckets
  - [ ] A free number of employees
  - [ ] Other:

- [ ] **A53. What limits apply to a contact record?** — built (task crm-core/04 · server/internal/contact/contact.go, normalise.go; migration 00007 CHECKs; docs/SPEC.md R-3.3.1, R-3.3.3, R-3.3.4)
  The spec names no limits.
  - [x] Names 1-200 characters; title, street, city and region up to 200; postal code up to 20; industry up to 100; up to 20 emails, 20 phones and 20 domains; up to 50 tags of 1-50 characters, repeats dropped whatever their case; phone numbers and labels up to 50, a number with at least one digit _(recommended, built)_
  - [ ] Other limits
  - [ ] Other:

- [ ] **A54. Is an email given with a display name ('Anna <anna@example.com>') accepted?** — built (task crm-core/04 · server/internal/contact/normalise.go NormaliseEmail; docs/SPEC.md R-3.3.2)
  The proposal says to refuse anything that is not a single address. Taking the address would silently lose the name.
  - [x] No: only a single bare address; anything else is 422 invalid_input _(recommended, built)_
  - [ ] Yes: take the address and drop the name
  - [ ] Other:

- [ ] **A55. How are a person's emails represented in the API?** — built (task crm-core/04 · server/internal/contact/people.go Person.Emails; migration 00007 person_emails.position)
  The proposal's table mentions a 'primary' column. An ordered list needs no 'exactly one primary' rule.
  - [x] An ordered list of strings; the first is the main one _(recommended, built)_
  - [ ] Objects with an email, a primary flag and a label
  - [ ] Other:

- [ ] **A56. What does deleted=true do on GET /v1/people and /v1/organisations?** — built (task crm-core/04 · server/internal/contact/queries.go; store/queries/contacts.sql ListPeople/ListOrganisations; docs/SPEC.md R-3.3.6)
  The proposal says 'lists leave deleted records out unless asked'.
  - [x] Adds the deleted ones to the list (like archived=true on the catalogue lists) _(recommended, built)_
  - [ ] Lists only the deleted ones
  - [ ] Other:

- [ ] **A57. Can the relationships of a deleted person or organisation be changed?** — built (task crm-core/04 · server/internal/contact/relationships.go lockRelationship; docs/SPEC.md R-3.3.4)
  The proposal says a deleted record cannot be changed; it doesn't say whether that covers its relationships.
  - [x] No: 409 person_deleted / organisation_deleted, like the record itself _(recommended, built)_
  - [ ] Yes
  - [ ] Other:

- [ ] **A58. What happens when an owner is not a member of the workspace (for people and organisations, which belong to no line)?** — built (task crm-core/04 · server/internal/contact/contact.go ErrOwnerNotMember; docs/SPEC.md §5.3, R-3.3.5)
  The proposal names only owner_no_line_access.
  - [x] 422 owner_not_member (a new code); owner_no_line_access stays for a relationship's owner without access to the line _(recommended, built)_
  - [ ] Use owner_no_line_access for both
  - [ ] Other:

- [ ] **A59. When a person's main organisation is unlinked, does another become the main one?** — built (task crm-core/04 · server/internal/contact/people.go unlinkOrganisation; docs/SPEC.md R-3.3.7)
  The spec only says the first link is the main one.
  - [x] No: none is marked as the main one until one is chosen (the list then shows the earliest link first) _(recommended, built)_
  - [ ] Yes: the earliest remaining link becomes the main one
  - [ ] Other:

- [ ] **A60. How many people does an organisation's page list?** — built (task crm-core/04 · server/internal/contact/queries.go Organisation (maxPeopleShown); docs/SPEC.md R-3.3.6)
  The proposal says the detail includes people and counts, without a bound.
  - [x] The first 100, by name, plus peopleCount _(recommended, built)_
  - [ ] All of them
  - [ ] A paged list of its own
  - [ ] Other:

- [ ] **A61. Should a link to a deleted organisation stop the person's next link from becoming their main one?** — built (server/internal/store/queries/contacts.sql:112)
  Review (behaviour): CountPersonOrganisations counts every link, including links to deleted organisations, and linkOrganisation (people.go:501) makes a new link the main one only when the count is 0. ListPersonOrganisations, which is what the person shows, hides deleted organisations. Scenario: Anna works for Acme (her main organisation). Acme is deleted, so Anna shows no organisations. Linking Anna to Beta gives Beta primary=false, and Anna then shows one organisation that is not her main one. R-3.3.7 says 'a person's first link is their main one'. It does not say whether a hidden link to a deleted organisation counts as a first link. If Beta became the main one, ClearPrimaryOrganisation would clear Acme's flag, so restoring Acme would not make it the main one again.
  - [x] Count only links to organisations that are not deleted (join organisations with deleted_at IS NULL in CountPersonOrganisations). The person then always has a main organisation among those they show, which matches 'a person's first link is their main one' as users see it. Record the choice in the spec. _(recommended, built)_
  - [ ] Current: count all links; Beta is not the main one and Acme stays the main one if restored
  - [ ] Count only links to organisations that are not deleted; Beta becomes the main one and a restored Acme is no longer the main one
  - [ ] Other:
  <!-- review: {"file": "server/internal/store/queries/contacts.sql", "lens": "behaviour", "title": "Should a link to a deleted organisation stop the person's next link from becoming their main one?", "unit": "server-store"} -->

- [ ] **A62. person.create/organisation.create validate owner and required custom values before the dedupe, so a create for an existing address can be refused instead of answering the existing record** — built (server/internal/contact/people.go:160)
  Review (behaviour): R-3.3.2 says person.create with an address a person already has answers that person, unchanged, with created:false. R-3.3.1 says create needs every required custom value. createPerson runs ownerOf (line 160), customValues in ModeCreate (164) and shareOrganisation (169) before lockKeys/emailHolder, and createOrganisation does the same (organisations.go:162-170). Once a workspace adds a required person field, an agent or import doing create-or-get with only name and email gets 422 invalid_input for a person who already exists. A stale ownerId or a deleted organisationId gives 422 or 409 the same way. This is the AI-native 'create returns the existing record' path the spec describes, and the spec does not say which rule wins.
  - [x] Dedupe first: move ownerOf, customValues and shareOrganisation after the holder lookup in createPerson and createOrganisation, so they run only when a record is actually created. Mark R-3.3.2/R-3.3.3 as assumed and add a test where a required person field exists and person.create with a known address answers created:false. _(recommended, built)_
  - [ ] Current: validate owner, custom values and organisation first; a create that would dedupe can still be refused
  - [ ] Dedupe first: after field-shape validation, lock the keys and look up the holder; when one exists, answer it (created:false) without checking owner, custom values or organisationId, since none of them are applied
  - [ ] Dedupe first, but still refuse values that are malformed by shape (bad types) while skipping required-value, owner and organisation checks
  - [ ] Other:
  <!-- review: {"file": "server/internal/contact/people.go", "lens": "behaviour", "title": "person.create/organisation.create validate owner and required custom values before the dedupe, so a create for an existing address can be refused instead of answering the existing record", "unit": "server-crm"} -->

- [ ] **A63. An agent can lift its own outreach denial by rewriting a relationship's contactBasis or status** — built (api/openapi.yaml:2057)
  Review (ai): relationship.create (CreateRelationshipInput.contactBasis, line 519) and relationship.update (UpdateRelationshipInput.contactBasis/status, lines 2057-2084) accept any basis and any status from every caller with the data permission, agents included (x-permission: data; server/internal/contact/relationships.go:223-226 applies in.ContactBasis and in.Status with no check on the actor's kind). SPEC §3.14 says agents are always refused on denied outreach 'whatever their policy', the §2 table says agents may 'never' override a denied outreach command, and the agents proposal (Q5) says do_not_contact is lifted only by changing the status first. Under an `auto` policy for relationship.update, an agent refused 'cold email to DE (rule DACH-cold-email)' can call relationship.update {contactBasis: "consent"} (or move status off do_not_contact) and retry, and the rule then allows it. Nothing in SPEC, the decisions or the proposals says whether an agent may raise a basis or clear do_not_contact; inbound A5 only settles that capture never weakens a basis and never changes do_not_contact. This matters because the outreach rules are meant to bind agents with no override.
  - [ ] Build the restrictive option, which can be loosened later. An agent that creates or updates a relationship with a contactBasis warmer than the current one (or than cold, on create), or moves its status off do_not_contact, gets 403 forbidden with a reason. Document this in the contactBasis/status descriptions and in SPEC R-3.3.4 / §3.14 as assumed, with an entry in docs/assumptions/crm-core.md. Add a test for the agent actor. _(recommended)_
  - [ ] Current behaviour: an agent may set any contactBasis and status, subject only to its per-command policy
  - [x] Agents may set only `cold` (the weakest basis) and may not move a relationship off do_not_contact; anything else is 403 forbidden with a reason naming the rule, and people are unaffected _(built: the fixer kept also the relationship's current basis; server/internal/contact/relationships.go agentMayWarm)_
  - [ ] Such changes by an agent always become a Proposal for a person to approve, whatever the agent's policy for relationship.update
  - [ ] Other:
  <!-- review: {"file": "api/openapi.yaml", "lens": "ai", "title": "An agent can lift its own outreach denial by rewriting a relationship's contactBasis or status", "unit": "api-contract"} -->

- [ ] **A64. An agent can still get a relationship off do_not_contact by deleting it and creating a new one** — built (server/internal/contact/relationships.go:279)
  Review (security): How to stop an agent from getting a relationship off do_not_contact by deleting it and creating it again. The spec and the proposal do not say whether an agent may delete a do_not_contact relationship.
  - [x] An agent may not delete a do_not_contact relationship (403 forbidden); a person removes it _(recommended, built)_
  - [ ] relationship.create carries over do_not_contact from the subject's last deleted relationship in that line
  - [ ] Allow it (current behaviour before the fix)
  - [ ] Other:
  <!-- review: {"file": "server/internal/contact/relationships.go", "lens": "security", "title": "An agent can still get a relationship off do_not_contact by deleting it and creating a new one", "unit": "server-crm"} -->

- [ ] **A65. How are a deal's motion fields sent, and what does deal.update with motion do?** — built (task crm-core/05 · server/internal/deal/value.go Motion, deals.go UpdateDealInput; docs/SPEC.md R-3.4.1, R-3.6.2)
  The proposal lists the fields per motion but not how they travel or how a partial update works.
  - [x] One nested `motion` object; update with `motion` replaces all motion fields; a field of another motion or fee type is refused with 422 invalid_input _(recommended, built)_
  - [ ] Flat fields on the deal, each updated on its own; fields of other motions ignored
  - [ ] Other:

- [ ] **A66. What value does a deal show when its motion fields are incomplete, and what are the limits?** — built (task crm-core/05 · server/internal/deal/value.go Value; docs/SPEC.md R-3.4.1)
  The spec says how values are computed, not what happens when inputs are missing or too large.
  - [x] Value 0, with `valueIncomplete` naming the missing fields; amounts at most 10^15 minor units, otherwise 422 amount_out_of_range _(recommended, built)_
  - [ ] Refuse the deal until the value can be computed
  - [ ] Value null
  - [ ] Other:

- [ ] **A67. What does deal.win or deal.lose answer for a deal that is already closed?** — built (task crm-core/05 · server/internal/deal/status.go; docs/SPEC.md R-3.6.5, R-3.6.6)
  The spec names the statuses but not the transitions between them.
  - [x] 409 deal_closed (reopen first); reopening an open deal, deleting a deleted one or restoring a live one changes nothing _(recommended, built)_
  - [ ] Win/lose of a closed deal switches it directly (won to lost and back)
  - [ ] Other:

- [ ] **A68. Where in its column does a reopened or restored deal go, and which wins when both afterDealId and beforeDealId are given?** — built (task crm-core/05 · server/internal/deal/move.go place, status.go; docs/SPEC.md R-3.6.3, R-3.6.5)
  A6 says new deals go to the top but says nothing about reopened or restored ones.
  - [x] Top of the column (like a new deal); afterDealId wins _(recommended, built)_
  - [ ] Its old rank; refuse input that names both
  - [ ] Other:

- [ ] **A69. Does deal.create write a stage-history row, and can deals in an archived pipeline change?** — built (task crm-core/05 · server/internal/deal/deals.go createDeal, move.go; docs/SPEC.md R-3.6.1, R-3.6.2)
  Conversion reports need entry times; R-3.2.x archives pipelines but says nothing about the deals in them.
  - [x] Yes: a change into the first stage, from none. Deals in an archived pipeline can be updated but not created or moved (409 pipeline_archived) _(recommended, built)_
  - [ ] No history row on create; deals of an archived pipeline are frozen entirely
  - [ ] Other:

- [ ] **A70. Which deals does stage.delete with moveDealsTo move, and where do they go?** — built (task crm-core/05 · server/internal/deal/move.go MoveStageDeals; docs/SPEC.md R-3.6.10)
  R-3.2.6 says the deals move but not which ones or in what order.
  - [x] All of the stage's deals (open, closed and deleted), placed after the target column's deals, with a stage change recorded for each _(recommended, built)_
  - [ ] Only open deals, placed at the top
  - [ ] Other:

- [ ] **A71. What order and filter rules does GET /v1/deals use?** — built (task crm-core/05 · server/internal/deal/queries.go, server/internal/app/commands.go; docs/SPEC.md R-3.6.8)
  The proposal names the filters but not the sort order or how several tags combine.
  - [x] Newest first, by id; several `tag` values mean all of them (any case); deleted deals only with deleted=true. Custom-field filters and next-activity/rotting flags are left for later steps _(recommended, built)_
  - [ ] Sorted by expected close date; tags mean any of them
  - [ ] Other:

- [ ] **A72. What does deal.update do when the currency changes to one with a different number of decimal places (EUR to JPY) while the deal holds amounts?** — built (task crm-core/05 · server/internal/deal/deals.go checkCurrencyChange; docs/SPEC.md R-3.6.2)
  Amounts are stored in minor units; kept as they are, EUR 1,000.00 would read as JPY 100,000. The spec does not say what a currency change does to the amounts held.
  - [x] Refuse it (422 invalid_input naming the amounts held) unless motion is given in the same command with the amounts in the new currency _(recommended, built)_
  - [ ] Keep the stored minor units as they are
  - [ ] Convert the minor units to the new scale (rounding where the new currency has fewer decimals)
  - [ ] Other:

- [ ] **A73. Can deal.update keep an archived product the deal already holds?** — built (task crm-core/05 · server/internal/deal/deals.go updateDeal; docs/SPEC.md R-3.6.1, R-3.6.2)
  R-3.6.1 refuses archived products on create. A deal.update with motion replaces all motion fields (A65), so a client resending the deal's current product after the product was archived would otherwise be refused.
  - [x] Yes: the product the deal already holds is kept even if archived; only a newly named product must not be archived _(recommended, built)_
  - [ ] No: every deal.update with motion naming an archived product is refused (409 product_archived)
  - [ ] Other:

- [ ] **A74. deal.update changes the currency but keeps the stored minor units, so amounts are reread at another currency's scale** — built (server/internal/deal/deals.go:353)
  Review (behaviour): R-3.6.2 lets deal.update change `currency`, and §3.4 stores every amount in minor units of the deal's currency. The spec does not say what happens to the existing amounts. applyFields sets next.Currency and keeps fixedFeeMinor, rateMinor, mrrMinor, amountMinor and valueMinor as they are. Example: a EUR deal with fixedFeeMinor 100000 (EUR 1,000.00) changed to JPY becomes JPY 100,000, and changed to BHD (exponent 3) it becomes BHD 100.000. The value, the board totals and later forecasts then shift by a factor of 100 or 10, and the event records no motion change. Same-exponent changes (EUR to CHF) keep the number, which is probably what the user means.
  - [x] Refuse a change between currencies of different exponent unless `motion` is given in the same command (422 invalid_input naming the fields). This is the restrictive option, it never changes money silently, and it can be relaxed later. _(recommended, built)_
  - [ ] Keep the minor units whatever the exponent (current behaviour)
  - [ ] Rescale every amount to keep the same major-unit figure, refusing it when rescaling would lose digits
  - [ ] Other:
  <!-- review: {"file": "server/internal/deal/deals.go", "lens": "behaviour", "title": "deal.update changes the currency but keeps the stored minor units, so amounts are reread at another currency's scale", "unit": "server-crm"} -->

- [ ] **A75. deal.update with `motion` refuses the product the deal already holds once that product is archived** — built (server/internal/deal/deals.go:291)
  Review (behaviour): A65 says a given `motion` replaces every motion field, so a client that edits only the seats has to send productId again. updateDeal then runs takes(), and liveProduct refuses an archived product (409 product_archived). Once a SaaS deal's product is archived, nobody can edit any of the deal's motion fields (MRR, seats, term) without also removing the product. R-3.6.1 refuses archived products only on create. Elsewhere the convention is that records keep what they hold: archived custom-field options say "records that hold it keep it".
  - [x] Accept the product the deal already holds even when archived; refuse only a newly named archived product. In updateDeal, call liveProduct only when motion.ProductID differs from d.ProductID. _(recommended, built)_
  - [ ] Refuse any archived product on update, the deal's own included (current behaviour)
  - [ ] Other:
  <!-- review: {"file": "server/internal/deal/deals.go", "lens": "behaviour", "title": "deal.update with `motion` refuses the product the deal already holds once that product is archived", "unit": "server-crm"} -->

- [ ] **A76. Does a replay of a person or organisation command answer without relationships?** — built (task crm-core/04 · docs/SPEC.md §3.3 (event and replay of person/organisation commands))
  Events of people and organisations record no business line (R-2.6), so their stored output cannot carry line-scoped relationships.
  - [x] Yes: such an event records no business line, so the stored answer leaves out the relationships, and a replay returns it without them _(recommended, built)_
  - [ ] Replay re-reads the record and adds the relationships the caller may see
  - [ ] Other:

- [ ] **A77. Must an activity or note be linked to at least one record?** — built (task crm-core/06 · docs/SPEC.md R-3.7.2; server/internal/activity/activity.go Links.checkLinked; migration CHECK activities_linked)
  The spec lists the links but does not say whether they are required.
  - [x] Yes: at least one of deal, person, organisation (422 otherwise) _(recommended, built)_
  - [ ] Free-standing activities allowed (personal to-dos)
  - [ ] Other:

- [ ] **A78. Can an activity's links change after it is created?** — built (task crm-core/06 · docs/SPEC.md R-3.7.3; server/internal/activity/activities.go UpdateActivityInput)
  Relinking would move an activity between lines and their visibility.
  - [x] No: links are fixed after create _(recommended, built)_
  - [ ] activity.update can relink to other records
  - [ ] Other:

- [ ] **A79. Who is the default assignee of the next activity created by activity.complete?** — built (task crm-core/06 · docs/SPEC.md R-3.7.4; server/internal/activity/activities.go completeActivity)
  The proposal only says that completing can schedule the next activity in the same command.
  - [x] The completed activity's assignee, else as on create (the person completing it) _(recommended, built)_
  - [ ] Always the person completing it
  - [ ] Other:

- [ ] **A80. What happens when activity.complete names an activity that is already done but carries a next activity?** — built (task crm-core/06 · docs/SPEC.md R-3.7.4)
  Makes retries and double clicks safe without losing the scheduled follow-up.
  - [x] Leave the done activity as it is and still create the next one _(recommended, built)_
  - [ ] Refuse with 409
  - [ ] Ignore next too
  - [ ] Other:

- [ ] **A81. Who may edit, delete and restore a note?** — built (task crm-core/06 · docs/SPEC.md R-3.7.5; server/internal/activity/notes.go)
  The proposal says note.update is author only but says nothing about delete.
  - [x] Only the author edits; author, owner, admin or system delete and restore (403 forbidden otherwise) _(recommended, built)_
  - [ ] Anyone with data permission
  - [ ] Other:

- [ ] **A82. When is a timed activity overdue?** — built (task crm-core/06 · docs/SPEC.md R-3.7.6; server/internal/deal/flags.go DueOf)
  Pipedrive marks timed activities overdue once their time has passed.
  - [x] As soon as its time has passed _(recommended, built)_
  - [ ] Only from the next day, like a dated activity
  - [ ] Other:

- [ ] **A83. How are idle days and rotting counted, and does completing an activity change the deal's version?** — built (task crm-core/06 · docs/SPEC.md R-3.6.11; server/internal/deal/flags.go; queries TouchDealByActivity)
  Bumping the version would break an edit open on the deal.
  - [x] Calendar days in the reader's zone; a deal rots when idle days >= the stage threshold (threshold 0 never rots); completing touches touched_at without a version bump _(recommended, built)_
  - [ ] 24-hour periods; the touch bumps the version
  - [ ] Other:

- [ ] **A84. Which time zone do flags and due states use?** — built (task crm-core/06 · docs/SPEC.md R-3.6.11; server/internal/app/commands.go ZoneInput)
  There is no member or workspace time zone setting yet.
  - [x] The queries' tz parameter (IANA name; Local refused), UTC when absent; command answers use UTC _(recommended, built)_
  - [ ] The member's stored profile zone
  - [ ] The workspace's zone
  - [ ] Other:

- [ ] **A85. How big are the Today lists, and does its businessLine filter keep activities linked to no deal?** — built (task crm-core/06 · docs/SPEC.md R-3.7.8, R-3.7.10; server/internal/activity/queries.go MaxToday)
  Activities linked only to people and organisations have no line.
  - [x] At most 100 per list; businessLine keeps activities linked to no deal (also on GET /v1/activities) _(recommended, built)_
  - [ ] Unlimited; businessLine drops activities with no line
  - [ ] Other:

- [ ] **A86. Should the timeline show the events of activity and note commands?** — built (task crm-core/06 · docs/SPEC.md R-3.7.9; queries TimelinePage)
  Showing both would make each activity appear twice on the timeline.
  - [x] No: the activity or note itself is shown instead _(recommended, built)_
  - [ ] Yes: show both the record and its events
  - [ ] Other:

- [ ] **A87. Which timeline actors get a name?** — built (task crm-core/06 · docs/SPEC.md R-3.7.9; server/internal/activity/timeline.go named)
  Agent principals do not exist yet.
  - [x] People only; agents and the system appear by kind (and id) until the agents proposal adds agent names _(recommended, built)_
  - [ ] Look up agent names now
  - [ ] Other:

- [ ] **A88. What happens to activities of an archived type, and to activities and notes of an archived line?** — built (task crm-core/06 · docs/SPEC.md R-3.7.1, R-3.7.7)
  Follows how deals and products treat archiving.
  - [x] Archived types stay on existing activities but are refused for new ones; activities and notes of an archived line are not changed (409 business_line_archived) _(recommended, built)_
  - [ ] Archiving a type converts its activities; archived lines' records stay editable
  - [ ] Other:

- [ ] **A89. What are the limits on activity fields and type icons?** — built (task crm-core/06 · docs/SPEC.md R-3.7.1, R-3.7.2; migration 00009)
  The proposal leaves the limits open; the icon set belongs to the web app.
  - [x] Subject 1-200 chars, body up to 20,000, duration 1-1,440 minutes; icon is a free icon name (lower-case letters, digits and hyphens, at most 50 chars) _(recommended, built)_
  - [ ] Icon restricted to a fixed list
  - [ ] Other:

- [ ] **A90. activity.complete with next is refused outright when the completed activity's assignee may no longer be assigned to the line** — built (server/internal/activity/activities.go:380)
  Review (behaviour): R-3.7.4 says the next activity's assignee is "by default the completed one's, else as on create". insertActivity passes a.AssigneeID as dflt, and that default goes through contact.OwnerOf exactly like an explicitly named assignee. Example: Bob was assigned a call on a Consulting deal, then lost access to Consulting but is still a member. Alice completes the call with a `next`, without naming an assignee. The whole command (completion and next) is refused with 422 owner_no_line_access, about an assignee Alice never chose. The spec does not say whether an ineligible default should fall back to the create default (Alice) or refuse.
  - [x] Fall back to the create default when the inherited assignee is not eligible. Only an explicitly named assignee should be refused. Record this in docs/assumptions/crm-core.md and add a test where the previous assignee has lost line access. _(recommended, built)_
  - [ ] Refuse the whole command with owner_no_line_access (current behaviour)
  - [ ] Fall back to the create default (the completer if they may be assigned, else none) when the completed one's assignee can no longer be assigned
  - [ ] Create the next activity with no assignee in that case
  - [ ] Other:
  <!-- review: {"file": "server/internal/activity/activities.go", "lens": "behaviour", "title": "activity.complete with next is refused outright when the completed activity's assignee may no longer be assigned to the line", "unit": "server-crm"} -->

- [ ] **A91. Can a member restricted to some business lines merge two people or organisations when the merge would change a record in a line they cannot see (a relationship, a deal, an activity or note of a deal, a deal's or relationship's reference value)?** — built (task crm-core/07 · server/internal/contact/merge.go checkMergeLines; docs/SPEC.md R-3.3.8)
  R-2.6 says a restricted member never changes a record of another line, but people and organisations belong to the whole workspace.
  - [x] No: 403 business_line_forbidden and nothing changes; someone who can see every line affected must do it _(recommended, built)_
  - [ ] Yes: the merge moves hidden records too, but the answer leaves them out
  - [ ] Yes, with no restriction
  - [ ] Other:

- [ ] **A92. Which field values does the survivor end up with?** — built (task crm-core/07 · server/internal/contact/merge_people.go mergedPersonFields, merge_organisations.go mergedOrganisationFields; docs/SPEC.md R-3.3.8)
  The proposal only says the dialog chooses the survivor and field values.
  - [x] Its own values; fields it has empty are filled from the merged record; `fields` picks the merged record's value per field (an organisation's address moves as one block); custom keys only the merged record has are added _(recommended, built)_
  - [ ] Always the survivor's values except the fields named in `fields`
  - [ ] Other:

- [ ] **A93. What happens to the merged record's other relationships, and to relationship custom values when two are combined?** — built (task crm-core/07 · server/internal/contact/merge.go moveRelationships, combineRelationship; docs/SPEC.md R-3.3.8)
  A5 settles status, contact basis, owner and tags, but not deleted relationships or custom values.
  - [x] All of its relationships, deleted ones too, move to the survivor; when both had one in a line, the merged one is deleted and the survivor's takes the merged one's custom values for keys it has none of _(recommended, built)_
  - [ ] Only relationships in use move; deleted ones stay pointing at the merged record
  - [ ] Other:

- [ ] **A94. Do the per-record limits cut a merge?** — built (task crm-core/07 · server/internal/store/queries/merge.sql MovePersonEmails etc.; contact.UniteTags; docs/SPEC.md R-3.3.8)
  Dropping an address would let a duplicate person be created later; the database allows at most 50 tags.
  - [x] No: every email, phone and domain is kept even past 20 (an address is a dedupe key); combined tags are capped at 50, the survivor's first _(recommended, built)_
  - [ ] Refuse the merge when the result would exceed a limit
  - [ ] Other:

- [ ] **A95. Can a merged record be restored?** — built (task crm-core/07 · server/internal/contact/people.go and organisations.go setPersonDeleted/setOrganisationDeleted; docs/SPEC.md R-3.3.8, §5.3)
  The data model only allows mergedInto on a deleted record, so restoring one would break that rule; nothing can be split back out after a merge.
  - [x] No: 409 person_merged or organisation_merged, naming the survivor _(recommended, built)_
  - [ ] Allow it, splitting the record back out
  - [ ] Other:

- [ ] **A96. What does a search hit contain, and who finds people and organisations?** — built (task crm-core/07 · server/internal/search/search.go; docs/SPEC.md R-3.3.9)
  People and organisations belong to the whole workspace (D2); the list endpoints already show them to every member.
  - [x] Person: id, name, main email. Organisation: id, name, main domain. Deal: id, title, line, pipeline, status. Every member finds every live person and organisation; deals only in their lines _(recommended, built)_
  - [ ] Also hide people and organisations whose only relationships are in lines the reader cannot see
  - [ ] Other:

- [ ] **A97. A 1–2 character term scans and scores every person, email and organisation; search has no benchmark against the 300 ms API budget** — built (server/internal/search/search.go:150)
  Review (performance): R-3.3.9 says a record matches when the term is part of a field. The new BenchmarkSearch (50,000 people with emails and phones, 10,000 organisations, 5,000 deals) measured 650 ms for the people query alone on the term 'a', which is over the 300 ms p95 API budget. With terms under 3 characters matched only at the start of a field, or by word similarity at the start of one of its words, each term takes 200-270 ms for all three kinds together. Neither the spec nor the decisions say whether a one- or two-character term may skip mid-word matches.
  - [x] A term under 3 characters (search.MinAnywhere) matches the start of a field or of one of its words, never the middle of a word; 3 or more characters match anywhere, as before _(recommended, built)_
  - [ ] Every term matches anywhere in a field, whatever its length (over the time budget for 1-2 characters at the expected sizes)
  - [ ] Refuse terms under 3 characters with 422 (the palette would show nothing for the first two keystrokes)
  - [ ] Other:
  <!-- review: {"file": "server/internal/search/search.go", "lens": "performance", "title": "A 1\u20132 character term scans and scores every person, email and organisation; search has no benchmark against the 300 ms API budget", "unit": "server-crm"} -->

- [ ] **A98. What language is the demo content written in?** — built (task crm-core/08 · server/internal/demo/names.go, generate.go; docs/SPEC.md §4.6 "Demo data")
  The proposal says realistic, fictional data but names no language. Translating 12 locales of demo content would be a large addition.
  - [x] English only, whatever the workspace's locale (stage names still follow the workspace's locale through the templates) _(recommended, built)_
  - [ ] The workspace's default locale (names, notes, subjects per locale)
  - [ ] Other:

- [ ] **A99. Who owns the seeded records and is assigned the activities?** — built (task crm-core/08 · server/internal/demo/seed.go allLineMembers/owner; docs/SPEC.md §4.6)
  Today only shows the reader's own activities and deals, so unowned data would leave Today empty. Restricted members cannot own records in lines they lack.
  - [x] Members who may work in every line (owners, admins, all-lines members), in turn; unowned and unassigned when there are none _(recommended, built)_
  - [ ] Always unowned and unassigned
  - [ ] Only the workspace's first owner
  - [ ] Other:

- [ ] **A100. What counts as 'CRM data' that makes seed-demo refuse a workspace?** — built (task crm-core/08 · server/internal/demo/seed.go crmData; docs/SPEC.md §4.6)
  Lost reasons, custom fields and activity types would clash with the demo's settings. Every other record hangs off a line, person or organisation.
  - [x] Any business line, person, organisation, custom field, own activity type or lost reason _(recommended, built)_
  - [ ] Only business lines, people, organisations and deals
  - [ ] Other:

- [ ] **A101. What seed does crmd admin seed-demo use without --seed?** — built (task crm-core/08 · server/cmd/crmd/seed_demo.go defaultDemoSeed)
  The proposal only says the output is deterministic for a given seed.
  - [x] 1, so a plain run always gives the same data _(recommended, built)_
  - [ ] A random seed, printed so it can be repeated
  - [ ] Other:

- [ ] **A102. What does make demo do when the workspace exists?** — built (task crm-core/08 · Makefile target demo)
  The proposal only says make demo documents the local-preview flow (create the workspace, then seed).
  - [x] Keeps it and seeds it (seed-demo still refuses one that has CRM data) _(recommended, built)_
  - [ ] Fails
  - [ ] Other:

- [ ] **A103. Is it acceptable that seeded deals' stage history (deal_stage_changes.changed_at) shows the seeding time rather than the backdated one?** — built (task crm-core/08 · docs/SPEC.md §3.12 "Dated runs"; docs/decisions/2026-12-15-demo-data-dated-runs-move-the-transaction-s-timestamps-after.md)
  The table is append-only for the app role, and its insert lives in server/internal/deal and store/queries, outside this task's paths. Nothing reads it yet except the reports proposal (later).
  - [x] Accept for now; a follow-up moves the deal handlers to Tx.Now() so the history is dated too _(recommended, built)_
  - [ ] Widen this task to change the deal handlers, queries and migration
  - [ ] Other:

- [ ] **A104. Which template does the new-business-line dialog start on?** — built (task crm-core/09 · web/src/features/settings/BusinessLines.tsx (LineDialog); docs/SPEC.md R-5.1.8)
  crm-core#a3 settles that the dialog offers a template, but not which one is chosen at first.
  - [x] generic (Generic sales) _(recommended, built)_
  - [ ] consulting
  - [ ] none (the line gets no pipeline)
  - [ ] Other:

- [ ] **A105. How is a date custom field typed in?** — built (task crm-core/09 · web/src/features/records/CustomFieldInput.tsx; docs/SPEC.md R-5.1.9)
  The design system's TextInput doesn't offer type=date, and web/src/ui/ is outside this task.
  - [x] a text field taking YYYY-MM-DD, checked as a real date _(recommended, built)_
  - [ ] the browser's own date picker (type=date)
  - [ ] Other:

- [ ] **A106. What does a member (not an owner or admin) see on a settings page?** — built (task crm-core/09 · web/src/features/settings/Settings.tsx; web/src/features/shell/nav.ts; docs/SPEC.md R-5.1.2, R-5.1.8)
  The server refuses members' configuration commands anyway (R-2.2).
  - [x] a 'Settings are for owners and admins' page, and Settings is left out of the menu and command palette _(recommended, built)_
  - [ ] the settings, read-only
  - [ ] Other:

- [ ] **A107. Are archived pipelines, products and activity types listed in settings?** — built (task crm-core/09 · web/src/features/settings/Pipelines.tsx, Products.tsx, ActivityTypes.tsx; docs/SPEC.md R-5.1.8)
  Archived business lines are listed, because lines can be restored.
  - [x] not listed, because no command restores them (crm-core#a24) _(recommended, built)_
  - [ ] listed with an Archived badge and no actions
  - [ ] Other:

- [ ] **A108. Do archiving and restoring a business line send the version read (If-Match)?** — built (task crm-core/09 · web/src/features/settings/BusinessLines.tsx; docs/SPEC.md R-5.1.8)
  Edits already send If-Match; archive and restore now do the same.
  - [x] yes _(recommended, built)_
  - [ ] no (the last write wins)
  - [ ] Other:

- [ ] **A109. Are lead custom fields offered in settings now?** — built (task crm-core/09 · web/src/features/settings/labels.ts ENTITY_TYPES; docs/SPEC.md R-5.1.8)
  There are no lead screens yet to show such fields.
  - [x] not yet; they come with the leads screens _(recommended, built)_
  - [ ] yes, as a fifth tab
  - [ ] Other:

- [ ] **A110. How are the keys of new custom fields and activity types chosen?** — built (task crm-core/09 · web/src/features/settings/parts.tsx keyFrom, LabelAndKey; docs/SPEC.md R-5.1.8)
  The server requires a unique key that is never reused.
  - [x] made from the label (lowercase, underscores) until the person edits the key; fixed once created _(recommended, built)_
  - [ ] always typed by hand
  - [ ] Other:

- [ ] **A111. Is '.' accepted as the decimal point in locales that use a comma?** — built (task crm-core/09 · web/src/features/records/money.ts parseDecimal; docs/SPEC.md R-5.2.3)
  Numeric keypads type '.' as the decimal; de-DE, es, it, nl and da group with '.', so there it still means thousands.
  - [x] yes, where the locale doesn't use '.' to group thousands (e.g. fr, sv, fi, nb, de-CH) _(recommended, built)_
  - [ ] no, only the locale's own decimal separator
  - [ ] Other:

- [ ] **A112. Can amounts be negative?** — built (task crm-core/09 · web/src/features/records/MoneyInput.tsx, CustomFieldInput.tsx; docs/SPEC.md R-5.1.9)
  Deal values are never negative; a custom money field could hold a refund or discount.
  - [x] refused by the money input, except in custom money fields _(recommended, built)_
  - [ ] allowed everywhere
  - [ ] Other:

- [ ] **A113. Does the owner picker keep a current owner who has since lost access to the record's line?** — built (task crm-core/09 · web/src/features/records/OwnerPicker.tsx; docs/SPEC.md R-5.1.9)
  crm-core#a7 settles who may be made owner, not what happens to an existing owner.
  - [x] yes, shown as the current choice so it isn't changed silently _(recommended, built)_
  - [ ] dropped from the choices
  - [ ] Other:

- [ ] **A114. Is each settings section its own page?** — built (task crm-core/09 · web/src/features/settings/routes.tsx; docs/SPEC.md R-5.1.8)
  Separate pages can be linked to directly and use the router's path matching.
  - [x] yes: /settings/{lines,pipelines,products,fields,activity-types,lost-reasons}, and /settings opens lines _(recommended, built)_
  - [ ] a single /settings page with tabs
  - [ ] Other:

- [ ] **A115. Is the Settings entry in the menu limited to owners and admins?** — built (task crm-core/09 · web/src/features/shell/nav.ts NAV; docs/SPEC.md R-5.1.2)
  Members would only reach the 'for owners and admins' page.
  - [x] yes _(recommended, built)_
  - [ ] shown to everyone
  - [ ] Other:

- [ ] **A116. Which business line does the people/organisations list filter by when the address names none?** — built (task crm-core/10 · web/src/features/contacts/ContactList.tsx filtersFrom; docs/SPEC.md R-5.1.10)
  The spec has a line switcher but does not say whether lists follow it.
  - [x] The line chosen in the switcher; ?line=all shows every line _(recommended, built)_
  - [ ] Always all lines
  - [ ] Other:

- [ ] **A117. Where does the country list come from?** — built (task crm-core/10 · web/src/features/contacts/labels.ts countries; docs/SPEC.md R-5.1.10)
  No server endpoint lists countries, and the server refuses unknown codes anyway.
  - [x] Every region code the browser can name in the reader's language (Intl.DisplayNames), sorted in that language _(recommended, built)_
  - [ ] A list served by the server
  - [ ] Other:

- [ ] **A118. How is a duplicate shown while creating a person or organisation?** — built (task crm-core/10 · web/src/features/contacts/NewContact.tsx; docs/SPEC.md R-5.1.10)
  The proposal asks for a duplicate hint, and the server's person_deleted refusal does not carry a link.
  - [x] Search the email or domain exactly (deleted records included) as it is typed and show the holder with a link; a deleted one links to its page to restore it _(recommended, built)_
  - [ ] Show only the server's refusal after submitting
  - [ ] Other:

- [ ] **A119. Which currency do custom money fields of people and organisations use?** — built (task crm-core/10 · web/src/features/contacts/useDefaultCurrency.ts)
  People and organisations belong to no single line.
  - [x] The switcher line's default currency, else the first line's, else EUR _(recommended, built)_
  - [ ] Always the workspace's first line
  - [ ] Other:

- [ ] **A120. What does a new relationship start as?** — built (task crm-core/10 · web/src/features/contacts/Relationships.tsx AddRelationship; docs/SPEC.md R-5.1.10)
  The spec does not set UI defaults for adding a person to a line.
  - [x] Prospect, cold contact basis, owned by the member adding it _(recommended, built)_
  - [ ] No defaults: the member must choose each
  - [ ] Other:

- [ ] **A121. In what order are a record's deals shown?** — built (task crm-core/10 · web/src/features/contacts/ContactDeals.tsx; docs/SPEC.md R-5.1.10)
  The deals panel's order is not specified.
  - [x] Open deals first, then won and lost _(recommended, built)_
  - [ ] As the server returns them
  - [ ] Other:

- [ ] **A122. What can be done on a deleted or merged record's page?** — built (task crm-core/10 · web/src/features/contacts/ContactPage.tsx; docs/SPEC.md R-5.1.10)
  The server refuses most changes to deleted records; the UI hides them instead.
  - [x] Nothing but Restore (deleted) or a link to the record it was merged into (merged); the timeline is read-only _(recommended, built)_
  - [ ] Editing stays possible while deleted
  - [ ] Other:

- [ ] **A123. How is an activity's time of day entered?** — built (task crm-core/10 · web/src/features/timeline/activityDraft.ts, ActivityForm.tsx; docs/SPEC.md R-5.1.11)
  The API takes either dueDate or dueAt; the UI form is not specified.
  - [x] Optional HH:MM text beside the day; with a time it is sent as dueAt (an instant in the reader's time zone), without one as dueDate _(recommended, built)_
  - [ ] Always a full date-time picker
  - [ ] Other:

- [ ] **A124. What is the next activity prefilled with when one is completed?** — built (task crm-core/10 · web/src/features/timeline/CompleteDialog.tsx; docs/SPEC.md R-5.1.11)
  R-3.7.4 asks for the next one to be offered, not what it starts with.
  - [x] The completed activity's type and assignee; subject empty, due today _(recommended, built)_
  - [ ] Nothing prefilled
  - [ ] Other:

- [ ] **A125. How are notes rendered?** — built (task crm-core/10 · web/src/features/timeline/Markdown.tsx; docs/SPEC.md R-5.1.11)
  Notes can come from agents or emails and are untrusted; images could be tracking pixels.
  - [x] Markdown without raw HTML (shown as text) and without images; links only to http, https and mailto addresses, opened in a new tab _(recommended, built)_
  - [ ] Markdown with sanitised HTML and images
  - [ ] Other:

- [ ] **A126. How are agents and the system shown in the timeline?** — built (task crm-core/10 · web/src/features/timeline/labels.ts useActorName, Timeline.tsx Who; docs/SPEC.md R-5.1.11)
  The timeline does not return agent names.
  - [x] As 'An agent' / 'The CRM' with an Agent / System badge; a removed member as 'A former member' _(recommended, built)_
  - [ ] By the agent's own name
  - [ ] Other:

- [ ] **A127. Can an activity be logged as already done from the composer?** — built (task crm-core/10 · web/src/features/timeline/Composer.tsx; docs/SPEC.md R-5.1.11)
  activity.create accepts done; the proposal mentions logging.
  - [x] Yes, an 'Already done (log it)' checkbox sends done: true _(recommended, built)_
  - [ ] Only planned activities can be added
  - [ ] Other:

- [ ] **A128. Where do the new screens' texts live?** — built (task crm-core/10 · web/src/i18n/locales/*/shell.json, common.json; docs/decisions/2026-12-15-contacts-and-timeline-texts-live-in-the-shell-and-common-cat.md)
  A technical choice forced by the task's paths; follows task crm-core/09.
  - [x] The contacts block in shell.json and the timeline block in common.json _(recommended, built)_
  - [ ] New contacts/timeline namespaces (needs web/src/i18n/index.ts, outside this task's paths)
  - [ ] Other:

- [ ] **A129. The deals panel shows only the 50 newest deals, so older open deals can be missing with no sign the list is cut** — built (web/src/features/contacts/ContactDeals.tsx:431)
  Review (behaviour): How the deals panel on a person's or organisation's page handles more deals than one page holds. A121 settles only the order (open first), not how many are loaded.
  - [x] Load every open deal (all pages), then the closed ones newest first, 50 at a time with "Show more" _(recommended, built)_
  - [ ] Page all deals together, newest first, with "Show more" (open deals can then sit behind "Show more")
  - [ ] Load every deal at once
  - [ ] Other:
  <!-- review: {"file": "web/src/features/contacts/ContactDeals.tsx", "lens": "behaviour", "title": "The deals panel shows only the 50 newest deals, so older open deals can be missing with no sign the list is cut", "unit": "web-crm"} -->

- [ ] **A130. On an organisation's page, linking and unlinking people send no If-Match, but R-5.1.10 says every change sends the version read** — built (web/src/features/contacts/Links.tsx:279)
  Review (behaviour): R-5.1.10 says 'Each change sends the version read (If-Match)', and R-3.3.7 says link and unlink take If-Match with the person's version. On an organisation's page, Links gets version undefined (OrganisationDetail.tsx:479-485), because OrganisationPerson (schema.ts:3238) carries no person version. So person.link_organisation and person.unlink_organisation are sent without If-Match, and PersonDetail.test.tsx:506 and :515 pin that. Two people editing the same person's main organisation from the two pages can overwrite each other without a conflict. Since If-Match is optional on the server, this is a lost-update window that the person page closes and the organisation page leaves open. The spec does not mention this exception.
  - [x] Add the person's version to OrganisationPerson and send it as If-Match from the organisation's page, so the spec's rule holds on both pages. _(recommended, built)_
  - [ ] Keep it as it is: no If-Match from the organisation's page, and write the exception into R-5.1.10 (current behaviour)
  - [ ] Other:
  <!-- review: {"file": "web/src/features/contacts/Links.tsx", "lens": "behaviour", "title": "On an organisation's page, linking and unlinking people send no If-Match, but R-5.1.10 says every change sends the version read", "unit": "web-crm"} -->

- [ ] **A131. The timeline shows at most 100 planned activities and 100 pinned notes, with no sign that the list is cut** — built (web/src/features/timeline/Timeline.tsx:60)
  Review (behaviour): The TimelineOutput contract caps planned and pinned at 100 each ('GET /v1/activities with the deal, person or organisation lists them all'), but R-3.7.9 and R-5.1.11 don't mention a limit. Timeline renders first.planned and first.pinned as they come, with no 'more' link and no count. Example: an organisation with 130 open activities shows 100. The 30 due last are missing from the record's page, and nothing tells the reader. This is the same kind of gap as the deals panel finding that was resolved as an assumption.
  - [x] When a list holds 100, say so and link to the activities list filtered by the record (GET /v1/activities already lists them all). Record the 100 cap in R-3.7.9. _(recommended, built)_
  - [ ] Show what the server returns, with no indication (current behaviour)
  - [ ] Page the planned activities as the history is paged
  - [ ] Other:
  <!-- review: {"file": "web/src/features/timeline/Timeline.tsx", "lens": "behaviour", "title": "The timeline shows at most 100 planned activities and 100 pinned notes, with no sign that the list is cut", "unit": "web-crm"} -->

- [ ] **A132. Which exact shades should the twelve line colours use in light and dark?** — built (task crm-core/13 · web/src/ui/theme/tokens.css (the --line-* tokens))
  R-3.2.1 names the colours but not their values. Every pair passes the AA checks in contrast.test.ts.
  - [x] Close to Radix Colors (solid around step 9, text around step 11, pale background step 3), with the light-theme dots for cyan, teal, green, lime, amber, orange and brown darkened to reach 3:1 against the page _(recommended, built)_
  - [ ] Pure Radix step-9 values (several fail 3:1 on white in light mode)
  - [ ] A palette designed separately
  - [ ] Other:

- [ ] **A133. Where is a line shown as a coloured pill, and where as a dot inline with the text?** — built (task crm-core/13 · web/src/features/records/dialogs.tsx (LineName, default variant), web/src/features/settings/Products.tsx)
  The brief asks for a line badge but not where it is a pill. A pill inside an h3 would shrink the heading, so the shared default is inline.
  - [x] Inline dot by default (line switcher, headings such as a person's relationship panels, the settings colour column and picker, the custom-field scope); pill in table cells that name a line (the products' line column) _(recommended, built)_
  - [ ] Pill everywhere
  - [ ] Inline everywhere
  - [ ] Other:

- [ ] **A134. Does the line switcher's button show the chosen line's dot too, or only its menu items?** — built (task crm-core/13 · web/src/features/shell/LineSwitcher.tsx)
  The brief asks for a dot in the switcher without saying whether the closed button shows it.
  - [x] Both the button (for a chosen line) and every menu item; "All lines" has no dot _(recommended, built)_
  - [ ] Only the menu items
  - [ ] Other:

- [ ] **A135. The people and organisations tables still show business lines without their colour** — built (web/src/features/contacts/ContactList.tsx:79)
  Review (behaviour): In the people and organisations lists, R-5.1.12 asks for a line pill in the line's colours, but a "Do not contact" relationship was shown as a danger badge. Nothing settles how the two combine.
  - [x] A pill in the line's colours for every status, but "Do not contact" stays a danger badge with the line's dot inside _(recommended, built)_
  - [ ] A pill in the line's colours for every status, which drops the danger signal
  - [ ] A line pill followed by a separate status badge
  - [ ] Other:
  <!-- review: {"file": "web/src/features/contacts/ContactList.tsx", "lens": "behaviour", "title": "The people and organisations tables still show business lines without their colour", "unit": "web-crm"} -->

- [ ] **A136. What does the deals list view show when no status is chosen?** — built (task crm-core/11 · web/src/features/deals/DealList.tsx (statusFrom); docs/SPEC.md R-5.1.13)
  The spec asks for a list view but says nothing about which deals it shows by default. Open deals match what the board shows.
  - [x] Open deals only; ?status=won|lost|all shows the others _(recommended, built)_
  - [ ] All statuses
  - [ ] No default: a status must be picked
  - [ ] Other:

- [ ] **A137. Which filters does the board offer, given that SPEC §5.1 also lists a custom-field filter?** — built (task crm-core/11 · web/src/features/deals/DealsPage.tsx; docs/SPEC.md R-5.1.13)
  The board query only filters by owner and tag. Adding a custom-field filter would need a server change outside this task.
  - [x] Owner and tags only; no custom-field filter, because the board query (GET /v1/pipelines/{id}/board) has no cf.<key> parameter _(recommended, built)_
  - [ ] Add a custom-field filter to the board query in a later server task and show it then
  - [ ] Other:

- [ ] **A138. How is a board move that the server refuses shown?** — built (task crm-core/11 · web/src/features/deals/BoardView.tsx)
  The spec asks for rollback on conflict but not for how it is announced. The design system has info notices but no error notice.
  - [x] A version conflict puts the card back, shows the server's board and says so in a notice; other refusals appear inline above the board _(recommended, built)_
  - [ ] Every refusal is shown as a notice
  - [ ] Every refusal is shown inline
  - [ ] Other:

- [ ] **A139. Where does a deal go in the target column when it is moved with the stage bar on its page?** — built (task crm-core/11 · web/src/features/deals/StageBar.tsx; docs/SPEC.md R-5.1.14)
  A6 puts new deals at the top. With no neighbour given, the server also puts a moved deal at the top.
  - [x] The top of the column (no afterDealId/beforeDealId) _(recommended, built)_
  - [ ] The bottom of the column
  - [ ] Other:

- [ ] **A140. What happens to typed amounts when a deal's currency is changed in the value editor?** — built (task crm-core/11 · web/src/features/deals/motionValue.ts (rescale), MotionForm.tsx; docs/SPEC.md R-5.1.14)
  The spec doesn't say. Converting at a rate would need rate data the CRM doesn't have.
  - [x] They are kept in the major unit and rounded half even to the new currency's decimals _(recommended, built)_
  - [ ] They are cleared
  - [ ] They are converted at an exchange rate
  - [ ] Other:

- [ ] **A141. What does the Add deal form ask for, and what are its defaults?** — built (task crm-core/11 · web/src/features/deals/NewDeal.tsx; docs/SPEC.md R-5.1.13)
  A7 says who may own a deal but not who owns it by default. Pipedrive defaults to the creator.
  - [x] Title, organisation, owner (default: the reader), expected close, tags, stage (default: first), currency (default: the line's) and the motion's value fields, with a live value _(recommended, built)_
  - [ ] Title, stage and value only; everything else on the deal page
  - [ ] Other:

- [ ] **A142. Are Won and Lost offered other than through the drop zones?** — built (task crm-core/11 · web/src/features/deals/BoardView.tsx)
  The spec names the drop zones. The menu items make winning and losing reachable without dragging.
  - [x] Yes, in each card's menu as well (a keyboard route that needs no dragging) _(recommended, built)_
  - [ ] Only through the drop zones and the deal page
  - [ ] Other:

- [ ] **A143. How many cards does a column show, and what does "Show more" load?** — built (task crm-core/11 · web/src/features/deals/api.ts (COLUMN_PAGE, useBoard); docs/SPEC.md R-5.1.13)
  The board query pages each column. The spec gives no page size for the board.
  - [x] 100 per column; "Show more in <stage>" loads the next 100, and a refresh re-reads every page loaded _(recommended, built)_
  - [ ] 50 per column
  - [ ] All cards at once
  - [ ] Other:

- [ ] **A144. How does the tags filter combine several tags?** — built (task crm-core/11 · web/src/features/deals/DealsPage.tsx; docs/SPEC.md R-5.1.13)
  The board query takes repeated tag parameters and the server requires all of them. The text field says so.
  - [x] Comma-separated; a deal must have all of them _(recommended, built)_
  - [ ] A deal matches any of them
  - [ ] Other:

- [ ] **A145. Which `g` letter goes to Today, now that it replaces Home in the navigation?** — built (task crm-core/12 · web/src/features/shell/nav.ts; docs/SPEC.md R-5.1.5)
  The proposal renames the nav entry to Today but says nothing about its shortcut letter.
  - [x] Keep `g h` (Today is the home page; existing journeys and habits keep working) _(recommended, built)_
  - [ ] `g t` for Today
  - [ ] Other:

- [ ] **A146. What is Today's page heading?** — built (task crm-core/12 · web/src/features/today/Today.tsx; web/src/i18n/locales/*/today.json (title))
  The proposal doesn't say. Keeping the greeting also keeps the existing journeys that look for /^Welcome/ working.
  - [x] Keep "Welcome, <name>" as the heading, with a line about the day below it _(recommended, built)_
  - [ ] "Today" as the heading
  - [ ] Other:

- [ ] **A147. When does the first-run checklist show?** — built (task crm-core/12 · web/src/features/today/Today.tsx (FirstRun); docs/SPEC.md R-5.1.15)
  The proposal says "an empty workspace's Today shows a short checklist". A member who can't create lines is told that an owner or admin sets them up.
  - [x] Until the reader can see at least one pipeline, one person and one deal; each step is marked Done as it is met _(recommended, built)_
  - [ ] Only while the workspace has no CRM data at all
  - [ ] Until the reader dismisses it
  - [ ] Other:

- [ ] **A148. How does Today show a list with nothing in it?** — built (task crm-core/12 · web/src/features/today/Today.tsx (Section))
  The proposal lists the four lists but not their empty states.
  - [x] All four lists always show, each with a count or a sentence saying it is empty _(recommended, built)_
  - [ ] Hide empty lists and show one empty state when all four are empty
  - [ ] Other:

- [ ] **A149. How do palette search results get past the palette's own matching?** — built (task crm-core/12 · web/src/features/search/SearchPalette.tsx; docs/SPEC.md R-5.1.16)
  Without this, the palette's own matching hides the server's typo, email, phone and domain matches.
  - [x] Each result counts as matching whatever is typed, so typo matches the server finds still show; a closed deal is labelled "<title> (Won)" _(recommended, built)_
  - [ ] Let the palette's matching filter results by their label
  - [ ] Other:

- [ ] **A150. Which pipeline does quick-add "New deal" use?** — built (task crm-core/12 · web/src/features/search/QuickDeal.tsx; docs/SPEC.md R-5.1.16)
  The board's New deal form needs a pipeline, and quick add can be opened from anywhere.
  - [x] A pipeline of the line the switcher shows (any line under "All lines"): with one it opens straight away, with several the reader picks one, with none it says a pipeline is needed (owners and admins get a link to settings) _(recommended, built)_
  - [ ] Always ask for the pipeline first
  - [ ] Go to the board instead
  - [ ] Other:

- [ ] **A151. What can a quick-add "New activity" be linked to?** — built (task crm-core/12 · web/src/features/search/QuickActivity.tsx; docs/SPEC.md R-5.1.16)
  activity.create needs at least one link (R-3.7.2), and there is no deal picker yet.
  - [x] A person, an organisation or both (at least one); a deal's activities are added on the deal's page _(recommended, built)_
  - [ ] Also a deal, which would need a deal picker
  - [ ] Other:

- [ ] **A152. How does the contacts list name a relationship's line that the reader can't see?** — built (task crm-core/12 · web/src/features/contacts/ContactList.tsx (RelationshipBadges))
  The brief asked for the line column to use LineName. The line colour was already shown since crm-core/13, so the remaining gap was this fallback.
  - [x] "Not available: <status>", as LineName says it _(recommended, built)_
  - [ ] "…: <status>" as before
  - [ ] Other:

## Settled

-- Notes and activities of a lead, and merges that move leads (docs/SPEC.md R-3.3.8, R-3.5.6, R-3.7.2,
-- R-3.7.5; docs/proposals/inbound.md §3 "Leads"). An activity or a note may be linked to a lead, as to a
-- deal: it then belongs to the lead's business line (business_line_id), so only those who may see the
-- line see it; one linked to a deal and a lead belongs to the line both are of. A person merge folds the
-- merged person's lead of a product into the survivor's lead of it: the merged lead's signals then name
-- the survivor's lead, the only other change a signal ever gets.

-- +goose Up

-- An activity's or a note's lead is of its line: the composite foreign keys below refer to this.
ALTER TABLE leads ADD CONSTRAINT leads_line_id UNIQUE (workspace_id, business_line_id, id);

ALTER TABLE activities ADD COLUMN lead_id uuid;
ALTER TABLE activities ADD CONSTRAINT activities_lead_fkey
    FOREIGN KEY (workspace_id, business_line_id, lead_id) REFERENCES leads (workspace_id, business_line_id, id);
ALTER TABLE activities DROP CONSTRAINT activities_linked;
ALTER TABLE activities ADD CONSTRAINT activities_linked CHECK (num_nonnulls(deal_id, lead_id, person_id, organisation_id) >= 1);
ALTER TABLE activities DROP CONSTRAINT activities_line;
ALTER TABLE activities ADD CONSTRAINT activities_line CHECK ((deal_id IS NULL AND lead_id IS NULL) = (business_line_id IS NULL));
CREATE INDEX activities_lead ON activities (workspace_id, lead_id) WHERE lead_id IS NOT NULL;

ALTER TABLE notes ADD COLUMN lead_id uuid;
ALTER TABLE notes ADD CONSTRAINT notes_lead_fkey
    FOREIGN KEY (workspace_id, business_line_id, lead_id) REFERENCES leads (workspace_id, business_line_id, id);
ALTER TABLE notes DROP CONSTRAINT notes_linked;
ALTER TABLE notes ADD CONSTRAINT notes_linked CHECK (num_nonnulls(deal_id, lead_id, person_id, organisation_id) >= 1);
ALTER TABLE notes DROP CONSTRAINT notes_line;
ALTER TABLE notes ADD CONSTRAINT notes_line CHECK ((deal_id IS NULL AND lead_id IS NULL) = (business_line_id IS NULL));
CREATE INDEX notes_lead ON notes (workspace_id, lead_id, created_at) WHERE lead_id IS NOT NULL;

-- A merge re-points the merged person's product signals at the survivor's lead of the product.
GRANT UPDATE (lead_id) ON signals TO crm_app;

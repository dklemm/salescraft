package csvimport

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/contact"
	"github.com/chaordic-io/crm/server/internal/customfield"
	"github.com/chaordic-io/crm/server/internal/pipeline"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// The commands' names.
const (
	UploadCommand  = "import.upload"
	RunCommand     = "import.run"
	DiscardCommand = "import.discard"
)

// UploadImportInput is the input of import.upload.
type UploadImportInput struct {
	Kind           Kind       `json:"kind" enum:"people,organisations,leads" doc:"What each row creates: a person, an organisation or a lead"`
	BusinessLineID *uuid.UUID `json:"businessLineId,omitempty" doc:"A line you may work in, not archived: the line of the relationships the rows get, and of a leads import's leads (required for leads). Absent: no relationships"`
	FileName       string     `json:"fileName" minLength:"1" maxLength:"255" doc:"The file's name, as shown in the list of imports"`
	Content        []byte     `json:"content" doc:"The CSV file, base64-encoded: at most 5 MiB (5242880 bytes) and 10000 rows. UTF-8 (with or without a byte-order mark), UTF-16 with one, or Windows-1252; a comma, a semicolon or a tab between cells; the first row names the columns"`
}

// BusinessLines is the import's line, if it has one.
func (in UploadImportInput) BusinessLines() []uuid.UUID {
	if in.BusinessLineID == nil {
		return nil
	}
	return []uuid.UUID{*in.BusinessLineID}
}

// VersionOf says an upload checks no version.
func (UploadImportInput) VersionOf() string { return command.NoVersion }

// Validate refuses a kind that is not one, a leads import without a line, a file name that is not one
// line of 1 to 255 characters, and an empty file or one over 5 MiB.
func (in UploadImportInput) Validate() error {
	switch {
	case !in.Kind.Valid():
		return command.Invalid(command.CodeInvalidInput, "kind is people, organisations or leads")
	case in.Kind == KindLeads && (in.BusinessLineID == nil || *in.BusinessLineID == uuid.Nil):
		return command.Invalid(command.CodeInvalidInput, "an import of leads needs businessLineId")
	case len(in.Content) == 0:
		return ErrFileInvalid.WithDetail("the file is empty")
	case len(in.Content) > MaxFileBytes:
		return ErrFileInvalid.WithDetail("the file is larger than 5 MiB")
	}
	if err := command.CheckLine("fileName", in.FileName, MaxFileName); err != nil {
		return fmt.Errorf("check the file name: %w", err)
	}
	return nil
}

// uploadArguments are what the event keeps of an upload: never the file's content, which holds
// personal data the event log could not erase (docs/SPEC.md §3.15).
type uploadArguments struct {
	Kind           Kind       `json:"kind"`
	BusinessLineID *uuid.UUID `json:"businessLineId,omitempty"`
	FileName       string     `json:"fileName"`
	SizeBytes      int        `json:"sizeBytes"`
	ContentSHA256  string     `json:"contentSha256"`
}

// EventArguments are the upload without its content: its name, size and SHA-256.
func (in UploadImportInput) EventArguments() any {
	sum := sha256.Sum256(in.Content)
	return uploadArguments{
		Kind: in.Kind, BusinessLineID: in.BusinessLineID, FileName: strings.TrimSpace(in.FileName), SizeBytes: len(in.Content),
		ContentSHA256: hex.EncodeToString(sum[:]),
	}
}

// UploadedImport is the answer of import.upload: the import and the mapping its header suggests.
type UploadedImport struct {
	Import
	SuggestedMapping Mapping `json:"suggestedMapping" nullable:"false" doc:"A target per column of the header, recognised from its name in the 12 locales' languages or a custom field's key; \"\" for a column not recognised. Kept off the event log"`
}

// EventResult is the answer without the header and the mapping, which name the file's columns.
func (u UploadedImport) EventResult() any { //nolint:gocritic // hugeParam: the command layer finds this method on the output value
	u.Header, u.SuggestedMapping = []string{}, Mapping{}
	return u
}

// RunImportInput is the input of import.run, and the preview's choices.
type RunImportInput struct {
	ImportID uuid.UUID `json:"importId"`
	// Mapping is a target per column of the header.
	Mapping            Mapping        `json:"mapping" maxItems:"200" nullable:"false" doc:"A target per column of the header, in order: person.email, person.name, person.first_name, person.last_name, person.phone, person.title, person.country, organisation.name, organisation.domain, organisation.country, lead.title, lead.score, relationship.status, relationship.tags, relationship.contact_basis, person.custom.<key>, organisation.custom.<key>, lead.custom.<key>, or \"\" to leave the column out"`
	ContactBasis       contact.Basis  `json:"contactBasis,omitempty" enum:"cold,inbound,consent,existing_customer,referral" doc:"The contact basis of the relationships the rows create, unless a column mapped to relationship.contact_basis says otherwise; absent: cold. An agent may give only cold, and map no column to relationship.contact_basis (403 forbidden)"`
	Duplicates         Duplicates     `json:"duplicates,omitempty" enum:"fill_empty,skip,overwrite" doc:"What a row does to the person or organisation its email address or domain matches: fill_empty (absent) fills its empty fields, skip leaves it, overwrite replaces its fields with the row's non-empty cells. An empty cell never clears a field"`
	RelationshipStatus contact.Status `json:"relationshipStatus,omitempty" enum:"prospect,active,customer,former,partner,do_not_contact" doc:"The status of the relationships the rows create, unless a column mapped to relationship.status says otherwise; absent: prospect"`
	Tags               []string       `json:"tags,omitempty" maxItems:"50" doc:"Tags for every row's relationships (and a leads import's leads)"`
}

// VersionOf says a run checks no version: an import runs once.
func (RunImportInput) VersionOf() string { return command.NoVersion }

// Validate refuses choices that are not ones, and tags that break their rules.
func (in RunImportInput) Validate() error { //nolint:gocritic // hugeParam: the command layer finds this method on the input value
	switch {
	case in.ContactBasis != "" && !in.ContactBasis.Valid():
		return command.Invalid(command.CodeInvalidInput, "contactBasis is not a contact basis")
	case in.Duplicates != "" && !in.Duplicates.Valid():
		return command.Invalid(command.CodeInvalidInput, "duplicates is fill_empty, skip or overwrite")
	case in.RelationshipStatus != "" && !in.RelationshipStatus.Valid():
		return command.Invalid(command.CodeInvalidInput, "relationshipStatus is not a relationship status")
	case len(in.Mapping) > MaxColumns:
		return command.Invalid(command.CodeInvalidInput, fmt.Sprintf("mapping has more than %d columns", MaxColumns))
	}
	if _, err := contact.NormaliseTags(in.Tags); err != nil {
		return command.Invalid(command.CodeInvalidInput, err.Error())
	}
	return nil
}

// options are the run's choices with their defaults, for an import of the kind and line.
func (in *RunImportInput) options(kind Kind, line *uuid.UUID) *Options {
	o := &Options{Kind: kind, Line: line, Duplicates: in.Duplicates, Status: in.RelationshipStatus, Basis: in.ContactBasis}
	if o.Duplicates == "" {
		o.Duplicates = DuplicatesFillEmpty
	}
	if o.Status == "" {
		o.Status = contact.StatusProspect
	}
	if o.Basis == "" {
		o.Basis = contact.BasisCold
	}
	o.Tags, _ = contact.NormaliseTags(in.Tags) // checked by Validate
	o.Tags = command.NonNil(o.Tags)
	return o
}

// checkAgent refuses an agent's run that would give relationships a basis other than cold: agents
// never warm a contact (docs/SPEC.md §2, R-3.9.4).
func (in *RunImportInput) checkAgent(actor *command.Actor) error {
	if actor.Kind != command.ActorAgent {
		return nil
	}
	if (in.ContactBasis != "" && in.ContactBasis != contact.BasisCold) || slices.Contains(in.Mapping, RelationshipBasis) {
		return contact.ErrAgentWarmsContact
	}
	return nil
}

// ImportTarget is the input of import.discard.
type ImportTarget struct {
	ImportID uuid.UUID `json:"importId"`
}

// VersionOf says a discard checks no version.
func (ImportTarget) VersionOf() string { return command.NoVersion }

// Commands are the import commands (permission data).
func Commands() []command.Command {
	return []command.Command{
		command.Define(command.Info{
			Name: UploadCommand, Permission: command.PermData, MaxBody: MaxBodyBytes,
			Summary: "Upload a CSV file to import",
			Description: "Keeps the file (at most 5 MiB and 10000 rows) for 7 days, or until it runs or is discarded, and answers what was found in it " +
				"(encoding, delimiter, header, rows) with a suggested column mapping. Nothing is imported yet: preview with GET /v1/imports/{id}/preview, " +
				"then run import.run. The event records the file's name, size and SHA-256, never its content. Uploads older than 7 days that never ran lose their file now. " +
				"A file that is empty, larger than 5 MiB or not a CSV file the import can read (the detail says why) is 422 import_file_invalid; a business line that is none, " +
				"or one you may not work in, is 404 business_line_not_found, and an archived one 409 business_line_archived.",
		}, upload),
		command.Define(command.Info{
			Name: RunCommand, Permission: command.PermData,
			Summary: "Import an uploaded CSV file",
			Description: "Applies the rows as the preview with the same choices shows them, in one transaction with one event: people matched by email " +
				"address and organisations by domain, or created; each given a relationship with the import's line; a leads import's leads opened. " +
				"Rows in error do nothing and are listed with their line, column and code, never their values. The file is deleted. " +
				"An import that is none, or of a line you may not work in, is 404 import_not_found; one that ran, was discarded or expired is 409 import_done, " +
				"import_discarded or import_expired; a mapping the import cannot run with is 422 import_mapping_invalid; an agent's contactBasis other than cold, " +
				"or a column mapped to relationship.contact_basis, is 403 forbidden.",
		}, run).MaxConcurrent(MaxConcurrentRuns),
		command.Define(command.Info{
			Name: DiscardCommand, Permission: command.PermData,
			Summary: "Discard an uploaded CSV file",
			Description: "Deletes an upload's file without importing it. Discarding an import that ran, or one discarded or expired, changes nothing. " +
				"An import that is none, or of a line you may not work in, is 404 import_not_found.",
		}, discard),
	}
}

func upload(ctx context.Context, tx command.Tx, actor *command.Actor, in UploadImportInput) (UploadedImport, []command.EntityRef, error) {
	if in.BusinessLineID != nil {
		if _, err := contact.ShareLine(ctx, tx, actor, *in.BusinessLineID, pipeline.ErrBusinessLineNotFound); err != nil {
			return UploadedImport{}, nil, err //nolint:wrapcheck // the line's refusal, as it is
		}
	}
	now := tx.Now()
	if _, err := tx.Q.ExpireImports(ctx, db.ExpireImportsParams{WorkspaceID: actor.Workspace, Now: now}); err != nil {
		return UploadedImport{}, nil, fmt.Errorf("expire the old uploads: %w", err)
	}
	f, err := Sniff(in.Content)
	if fe, ok := errors.AsType[*FileError](err); ok {
		return UploadedImport{}, nil, ErrFileInvalid.WithDetail(fe.Reason)
	}
	if err != nil {
		return UploadedImport{}, nil, err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return UploadedImport{}, nil, fmt.Errorf("import id: %w", err)
	}
	sum := sha256.Sum256(in.Content)
	kind, by := contact.Creator(actor)
	row, err := tx.Q.CreateImport(ctx, db.CreateImportParams{
		WorkspaceID: actor.Workspace, ID: id, Kind: string(in.Kind), BusinessLineID: in.BusinessLineID, FileName: strings.TrimSpace(in.FileName),
		Content: in.Content, ContentSha256: sum[:], SizeBytes: int32(len(in.Content)), Encoding: f.Encoding, Delimiter: DelimiterName(f.Delimiter), //nolint:gosec // G115: Validate keeps the size within 5 MiB
		Header: f.Header, RowCount: int32(len(f.Rows)), CreatedByKind: kind, CreatedByID: by, CreatedAt: tx.DatedAt(), ExpiresAt: now.Add(Lifetime), //nolint:gosec // G115: Sniff keeps the rows within 10000
	})
	if err != nil {
		return UploadedImport{}, nil, fmt.Errorf("create the import: %w", err)
	}
	r := importRow(row)
	imp, err := importFrom(&r, now)
	if err != nil {
		return UploadedImport{}, nil, err
	}
	defs, err := readDefs(ctx, tx.Q, actor)
	if err != nil {
		return UploadedImport{}, nil, err
	}
	return UploadedImport{Import: imp, SuggestedMapping: SuggestMapping(f.Header, in.Kind, in.BusinessLineID, actor.Kind == command.ActorAgent, applicable(defs, in.BusinessLineID))}, []command.EntityRef{ref(&r)}, nil
}

func run(ctx context.Context, tx command.Tx, actor *command.Actor, in RunImportInput) (Import, []command.EntityRef, error) { //nolint:gocritic // hugeParam: command.Handler takes the input by value
	if err := in.checkAgent(actor); err != nil {
		return Import{}, nil, err
	}
	row, content, err := openUpload(ctx, tx, actor, in.ImportID)
	if err != nil {
		return Import{}, nil, err
	}
	opts := in.options(Kind(row.Kind), row.BusinessLineID)
	pr, err := prepare(ctx, tx.Q, actor, &row, content, in.Mapping, opts)
	if err != nil {
		return Import{}, nil, err
	}
	refs, err := apply(ctx, tx, actor, opts, &pr)
	if err != nil {
		return Import{}, nil, err
	}
	res := resultOf(pr.plans, opts)
	raw, _ := json.Marshal(res)
	done, err := tx.Q.FinishImport(ctx, db.FinishImportParams{WorkspaceID: actor.Workspace, ID: row.ID, Result: raw})
	if err != nil {
		return Import{}, nil, fmt.Errorf("finish the import: %w", err)
	}
	r := importRow(done)
	imp, err := importFrom(&r, tx.Now())
	if err != nil {
		return Import{}, nil, err
	}
	return imp, command.DedupeRefs(append([]command.EntityRef{ref(&r)}, refs...)), nil
}

// resultOf is what a run keeps: the counts, and the rows' errors (the first MaxStoredErrors).
func resultOf(plans []ImportRowPlan, opts *Options) ImportResult {
	res := ImportResult{Counts: Count(plans), Errors: []ImportError{}, Duplicates: opts.Duplicates, ContactBasis: opts.Basis}
	for i := range plans {
		for _, e := range plans[i].Errors {
			if len(res.Errors) == MaxStoredErrors {
				res.ErrorsOmitted++
				continue
			}
			res.Errors = append(res.Errors, ImportError{Row: plans[i].Row, ImportRowError: e})
		}
	}
	return res
}

func discard(ctx context.Context, tx command.Tx, actor *command.Actor, in ImportTarget) (Import, []command.EntityRef, error) {
	row, err := lockImport(ctx, tx, actor, in.ImportID)
	if err != nil {
		return Import{}, nil, err
	}
	r := importRowOf(&row)
	if Status(row.Status) == StatusUploaded {
		closed, cerr := tx.Q.CloseImport(ctx, db.CloseImportParams{WorkspaceID: actor.Workspace, ID: row.ID, Status: string(StatusDiscarded)})
		if cerr != nil {
			return Import{}, nil, fmt.Errorf("discard the import: %w", cerr)
		}
		r = importRow(closed)
	}
	imp, err := importFrom(&r, tx.Now())
	if err != nil {
		return Import{}, nil, err
	}
	return imp, []command.EntityRef{ref(&r)}, nil
}

// lockImport is the import the actor may see (of no line, or of a line they may work in), locked.
func lockImport(ctx context.Context, tx command.Tx, actor *command.Actor, id uuid.UUID) (db.Import, error) {
	row, err := tx.Q.LockImport(ctx, db.LockImportParams{WorkspaceID: actor.Workspace, ID: id})
	switch {
	case errors.Is(err, pgx.ErrNoRows) || (err == nil && row.BusinessLineID != nil && !actor.CanAccessLine(*row.BusinessLineID)):
		return db.Import{}, ErrImportNotFound
	case err != nil:
		return db.Import{}, fmt.Errorf("read the import: %w", err)
	}
	return row, nil
}

// openUpload is an upload the actor may run, locked, with its file: its line shared (not archived
// meanwhile); one that ran, was discarded or has expired is refused.
func openUpload(ctx context.Context, tx command.Tx, actor *command.Actor, id uuid.UUID) (open importRow, content []byte, err error) {
	locked, err := lockImport(ctx, tx, actor, id)
	if err != nil {
		return importRow{}, nil, err
	}
	if locked.BusinessLineID != nil {
		if _, err = contact.ShareLine(ctx, tx, actor, *locked.BusinessLineID, ErrImportNotFound); err != nil {
			return importRow{}, nil, err //nolint:wrapcheck // the line's refusal, as it is
		}
	}
	if closed := openStatus(Status(locked.Status), locked.ExpiresAt.After(tx.Now())); closed != nil {
		return importRow{}, nil, closed
	}
	return importRowOf(&locked), locked.Content, nil
}

// openStatus refuses an import that is not an upload in time.
func openStatus(s Status, inTime bool) error {
	switch {
	case s == StatusDone:
		return ErrImportDone
	case s == StatusDiscarded:
		return ErrImportClosed
	case s == StatusExpired || !inTime:
		return ErrImportExpired
	}
	return nil
}

// importRowOf is a locked import without its content.
func importRowOf(r *db.Import) importRow {
	return importRow{
		WorkspaceID: r.WorkspaceID, ID: r.ID, Kind: r.Kind, BusinessLineID: r.BusinessLineID, FileName: r.FileName,
		ContentSha256: r.ContentSha256, SizeBytes: r.SizeBytes, Encoding: r.Encoding, Delimiter: r.Delimiter, Header: r.Header,
		RowCount: r.RowCount, Status: r.Status, Result: r.Result, CreatedByKind: r.CreatedByKind, CreatedByID: r.CreatedByID,
		CreatedAt: r.CreatedAt, ExpiresAt: r.ExpiresAt, UpdatedAt: r.UpdatedAt, Version: r.Version,
	}
}

// prepared is an upload's file and what each of its rows does.
type prepared struct {
	file  File
	plans []ImportRowPlan
	defs  []customfield.Def
}

// prepare reads the upload's file again, checks the mapping and plans its rows against the workspace
// as it is: what both the run and the preview do, so the preview is what the run does.
func prepare(ctx context.Context, q *db.Queries, actor *command.Actor, row *importRow, content []byte, m Mapping, opts *Options) (prepared, error) {
	f, err := Sniff(content)
	if err != nil {
		return prepared{}, fmt.Errorf("import %s: read its file again: %w", row.ID, err) // it was read when uploaded
	}
	defs, err := readDefs(ctx, q, actor)
	if err != nil {
		return prepared{}, err
	}
	defs = applicable(defs, row.BusinessLineID)
	if refused := CheckMapping(m, f.Header, opts.Kind, opts.Line, defs); refused != nil {
		return prepared{}, refused
	}
	lk, err := readLookups(ctx, q, actor, f.Rows, m, opts.Line)
	if err != nil {
		return prepared{}, err
	}
	lk.Defs = defs
	return prepared{file: f, plans: Plan(f.Rows, m, opts, lk), defs: defs}, nil
}

// importEntities are the entity types whose custom fields an import reads.
var importEntities = []customfield.EntityType{
	customfield.EntityPerson, customfield.EntityOrganisation, customfield.EntityRelationship, customfield.EntityLead,
}

// readDefs reads the custom fields an import maps to and checks.
func readDefs(ctx context.Context, q *db.Queries, actor *command.Actor) ([]customfield.Def, error) {
	var defs []customfield.Def
	for _, e := range importEntities {
		d, err := customfield.Defs(ctx, q, actor, e)
		if err != nil {
			return nil, fmt.Errorf("read the %s fields: %w", e, err)
		}
		defs = append(defs, d...)
	}
	return defs, nil
}

// applicable are the fields that apply to an import's records: those of the whole workspace, and those
// of its line.
func applicable(defs []customfield.Def, line *uuid.UUID) []customfield.Def {
	out := make([]customfield.Def, 0, len(defs))
	for i := range defs {
		if b := defs[i].BusinessLine; b == nil || (line != nil && *b == *line) {
			out = append(out, defs[i])
		}
	}
	return out
}

// readLookups reads the records the rows match: people by email address and organisations by domain,
// and, with a line, their relationships with it and their open leads in it.
func readLookups(ctx context.Context, q *db.Queries, actor *command.Actor, rows []Row, m Mapping, line *uuid.UUID) (*Lookups, error) {
	emails, domains := Keys(rows, m)
	lk := &Lookups{
		People: map[string]*ExistingPerson{}, Organisations: map[string]*ExistingOrganisation{},
		Relationships: map[uuid.UUID]ExistingRelationship{}, OpenLeadPeople: map[uuid.UUID]bool{}, OpenLeadOrgs: map[uuid.UUID]bool{},
	}
	people, orgs := []uuid.UUID{}, []uuid.UUID{}
	if len(emails) > 0 {
		rows, err := q.ImportPeopleByEmails(ctx, db.ImportPeopleByEmailsParams{WorkspaceID: actor.Workspace, Emails: emails})
		if err != nil {
			return nil, fmt.Errorf("read the people: %w", err)
		}
		for i := range rows {
			r := &rows[i]
			custom, err := decodeCustom(r.Custom)
			if err != nil {
				return nil, fmt.Errorf("person %s: %w", r.ID, err)
			}
			lk.People[r.Email] = &ExistingPerson{
				ID: r.ID, Name: r.Name, Title: r.Title, Country: r.Country, Custom: custom, Deleted: r.DeletedAt != nil,
				Phones: r.Phones, Organisations: r.OrganisationIds,
			}
			people = append(people, r.ID)
		}
	}
	if len(domains) > 0 {
		rows, err := q.ImportOrganisationsByDomains(ctx, db.ImportOrganisationsByDomainsParams{WorkspaceID: actor.Workspace, Domains: domains})
		if err != nil {
			return nil, fmt.Errorf("read the organisations: %w", err)
		}
		for i := range rows {
			r := &rows[i]
			custom, err := decodeCustom(r.Custom)
			if err != nil {
				return nil, fmt.Errorf("organisation %s: %w", r.ID, err)
			}
			lk.Organisations[r.Domain] = &ExistingOrganisation{ID: r.ID, Name: r.Name, Country: r.Country, Custom: custom, Deleted: r.DeletedAt != nil}
			orgs = append(orgs, r.ID)
		}
	}
	if line == nil || (len(people) == 0 && len(orgs) == 0) {
		return lk, nil
	}
	rels, err := q.ImportRelationships(ctx, db.ImportRelationshipsParams{WorkspaceID: actor.Workspace, BusinessLineID: *line, PersonIds: people, OrganisationIds: orgs})
	if err != nil {
		return nil, fmt.Errorf("read the relationships: %w", err)
	}
	for _, r := range rels {
		subject := r.PersonID
		if subject == nil {
			subject = r.OrganisationID
		}
		lk.Relationships[*subject] = ExistingRelationship{ID: r.ID, Tags: r.Tags}
	}
	open, err := q.ImportOpenLeads(ctx, db.ImportOpenLeadsParams{WorkspaceID: actor.Workspace, BusinessLineID: *line, PersonIds: people, OrganisationIds: orgs})
	if err != nil {
		return nil, fmt.Errorf("read the open leads: %w", err)
	}
	for _, l := range open {
		if l.PersonID != nil {
			lk.OpenLeadPeople[*l.PersonID] = true
		} else if l.OrganisationID != nil {
			lk.OpenLeadOrgs[*l.OrganisationID] = true
		}
	}
	return lk, nil
}

// decodeCustom reads a record's custom values.
func decodeCustom(raw []byte) (contact.Custom, error) {
	out := contact.Custom{}
	if len(raw) == 0 {
		return out, nil
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("read its custom values: %w", err)
	}
	return out, nil
}

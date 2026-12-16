// Package csvimport imports people, organisations or leads from a CSV file (docs/SPEC.md R-3.9.7 to
// R-3.9.11; docs/proposals/inbound.md §3 "CSV import"): import.upload keeps the file and what Sniff
// finds in it (its encoding, delimiter, header and rows); a dry run (the preview query) and import.run
// both turn the rows into row plans with the one pure function Plan, so the preview is what the run
// does; import.run applies the plans in one transaction with one event and deletes the file;
// import.discard deletes it unrun.
package csvimport

import (
	"slices"

	"github.com/chaordic-io/crm/server/internal/command"
)

// Kind is what an import creates: one record (person, organisation or lead) per row.
type Kind string

// The kinds of import.
const (
	KindPeople        Kind = "people"
	KindOrganisations Kind = "organisations"
	KindLeads         Kind = "leads"
)

// Kinds are every kind of import.
var Kinds = []Kind{KindPeople, KindOrganisations, KindLeads}

// Valid reports whether k is a kind of import.
func (k Kind) Valid() bool { return slices.Contains(Kinds, k) }

// Status is where an import stands.
type Status string

// The statuses of an import.
const (
	StatusUploaded  Status = "uploaded"
	StatusDone      Status = "done"
	StatusDiscarded Status = "discarded"
	StatusExpired   Status = "expired"
)

// Duplicates says what a row does to a record it matches (docs/assumptions/inbound.md#a12).
type Duplicates string

// The ways to treat a record a row matches.
const (
	// DuplicatesFillEmpty fills the record's empty fields from the row (the default).
	DuplicatesFillEmpty Duplicates = "fill_empty"
	// DuplicatesSkip leaves the record as it is.
	DuplicatesSkip Duplicates = "skip"
	// DuplicatesOverwrite replaces the record's fields with the row's non-empty cells.
	DuplicatesOverwrite Duplicates = "overwrite"
)

// Valid reports whether d is one of the ways.
func (d Duplicates) Valid() bool {
	return d == DuplicatesFillEmpty || d == DuplicatesSkip || d == DuplicatesOverwrite
}

// The limits of an import (docs/proposals/inbound.md §3, convention).
const (
	// MaxFileBytes is the largest file accepted: 5 MiB.
	MaxFileBytes = 5 << 20
	// MaxRows is the most data rows a file may have.
	MaxRows = 10000
	// MaxConcurrentRuns is the most import.run transactions at once in crmd: Postgres's shared lock
	// table (deploy/compose.yml's max_locks_per_transaction) has room for this many of the largest
	// import's advisory locks besides everything else, so a further run waits its turn rather than
	// filling the table for every tenant (decision 2026-12-15-postgres-runs-with-max-locks-per-transaction-1024).
	MaxConcurrentRuns = 2
	// MaxColumns is the most columns a file may have.
	MaxColumns = 200
	// MaxFileName is the longest file name, in characters.
	MaxFileName = 255
	// MaxBodyBytes is import.upload's body limit: the file base64-encoded (4/3 of 5 MiB) and the
	// input's other fields (command.Info.MaxBody).
	MaxBodyBytes = 7 << 20
	// PreviewRows is how many row plans the preview answers.
	PreviewRows = 200
	// SampleRows is how many of the file's rows an import's detail shows, for the mapping step.
	SampleRows = 5
	// MaxStoredErrors is how many row errors a run keeps; the rest are counted.
	MaxStoredErrors = 1000
	// ListLimit is how many imports the list answers: the newest.
	ListLimit = 20
)

// The expected outcomes of the import commands and queries.
var (
	ErrImportNotFound = command.NotFound("import_not_found", "no such import in this workspace")
	ErrImportDone     = &command.Error{Kind: command.KindConflict, Code: "import_done", Detail: "the import has run; its file is gone"}
	ErrImportClosed   = &command.Error{Kind: command.KindConflict, Code: "import_discarded", Detail: "the import was discarded; its file is gone"}
	ErrImportExpired  = &command.Error{Kind: command.KindConflict, Code: "import_expired", Detail: "the import expired 7 days after its upload; its file is gone. Upload it again"}
	// ErrFileInvalid is a file Sniff cannot read as CSV; the detail says why.
	ErrFileInvalid = command.Invalid("import_file_invalid", "the file is not a CSV file this import can read")
	// ErrMappingInvalid is a mapping the import cannot run with; the detail says why.
	ErrMappingInvalid = command.Invalid("import_mapping_invalid", "the column mapping is not one this import can run with")
)

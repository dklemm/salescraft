package ingest

import (
	"github.com/google/uuid"
)

// RecordCommand is the command each event of a signed batch runs as (permission ingest): it records the
// event for the key's product (docs/SPEC.md §3.10). It needs the permission ingest, which no role and
// no agent holds, so no REST command route exposes it: it runs from the ingest endpoint only, as the
// key's integration actor, whose scope is this command alone.
const RecordCommand = "ingest.record"

// RecordInput is the input of ingest.record: one event, for the product of the key that signed it.
type RecordInput struct {
	ProductID      uuid.UUID    `json:"productId"`
	BusinessLineID uuid.UUID    `json:"businessLineId" doc:"The product's business line"`
	Event          ProductEvent `json:"event"`
}

// BusinessLines is the product's line: the command layer refuses an actor without access to it.
func (in RecordInput) BusinessLines() []uuid.UUID { //nolint:gocritic // hugeParam: the command layer finds this method on the input value
	return []uuid.UUID{in.BusinessLineID}
}

// RecordOutput is the answer of ingest.record: the person the event is about and the lead it went to.
type RecordOutput struct {
	PersonID uuid.UUID `json:"personId"`
	LeadID   uuid.UUID `json:"leadId"`
}

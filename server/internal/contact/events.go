package contact

// A person's or an organisation's command answers with their relationships in the business lines the
// caller may see. The event of such a command records only the person or organisation, not a business
// line, so everyone who may see the person or organisation may see the event (docs/SPEC.md §3.12); the
// line data (status, contact basis, tags, a line's custom values) therefore stays out of it (R-2.6).
// The event and the idempotency key keep the answer with no relationships: a replay under the key
// answers the person or organisation without them (command.EventResult).

// EventResult is the answer without the person's relationships.
//
//nolint:gocritic // hugeParam: a value receiver, so the output value the layer holds implements EventResult.
func (o PersonCreated) EventResult() any {
	o.Person = o.withoutLines()
	return o
}

// EventResult is the answer without the person's relationships.
//
//nolint:gocritic // hugeParam: a value receiver, so the output value the layer holds implements EventResult.
func (o UpdatedPerson) EventResult() any {
	o.Person = o.withoutLines()
	return o
}

// EventResult is the answer without the organisation's relationships.
//
//nolint:gocritic // hugeParam: a value receiver, so the output value the layer holds implements EventResult.
func (o OrganisationCreated) EventResult() any {
	o.Organisation = o.withoutLines()
	return o
}

// EventResult is the answer without the organisation's relationships.
//
//nolint:gocritic // hugeParam: a value receiver, so the output value the layer holds implements EventResult.
func (o UpdatedOrganisation) EventResult() any {
	o.Organisation = o.withoutLines()
	return o
}

// withoutLines is the person with only what belongs to the whole workspace.
//
//nolint:gocritic // hugeParam: a copy is what it returns.
func (p Person) withoutLines() Person {
	p.Relationships = []Relationship{}
	return p
}

// withoutLines is the organisation with only what belongs to the whole workspace.
//
//nolint:gocritic // hugeParam: a copy is what it returns.
func (o Organisation) withoutLines() Organisation {
	o.Relationships = []Relationship{}
	return o
}

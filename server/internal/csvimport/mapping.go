package csvimport

import (
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/chaordic-io/crm/server/internal/customfield"
)

// Target is where a column's cells go: a field of the row's person, organisation, lead or relationship,
// a custom field by key (person.custom.<key>, organisation.custom.<key>, lead.custom.<key>), or nowhere
// (Ignore).
type Target = string

// The fields a column maps to.
const (
	Ignore Target = ""

	PersonEmail     Target = "person.email"
	PersonName      Target = "person.name"
	PersonFirstName Target = "person.first_name"
	PersonLastName  Target = "person.last_name"
	PersonPhone     Target = "person.phone"
	PersonTitle     Target = "person.title"
	PersonCountry   Target = "person.country"

	OrganisationName    Target = "organisation.name"
	OrganisationDomain  Target = "organisation.domain"
	OrganisationCountry Target = "organisation.country"

	LeadTitle Target = "lead.title"
	LeadScore Target = "lead.score"

	RelationshipStatus Target = "relationship.status"
	RelationshipTags   Target = "relationship.tags"
	RelationshipBasis  Target = "relationship.contact_basis"
)

// Targets are the fields a column maps to besides custom fields, in the order the API lists them.
var Targets = []Target{
	PersonEmail, PersonName, PersonFirstName, PersonLastName, PersonPhone, PersonTitle, PersonCountry,
	OrganisationName, OrganisationDomain, OrganisationCountry,
	LeadTitle, LeadScore,
	RelationshipStatus, RelationshipTags, RelationshipBasis,
}

// The entities a custom field target names, by its prefix.
var customPrefixes = map[string]customfield.EntityType{
	"person.custom.":       customfield.EntityPerson,
	"organisation.custom.": customfield.EntityOrganisation,
	"lead.custom.":         customfield.EntityLead,
}

// CustomTarget is the target of a custom field of the entity type (person, organisation or lead).
func CustomTarget(entity customfield.EntityType, key string) Target {
	return string(entity) + ".custom." + key
}

// customOf reads a custom field target: its entity type and key.
func customOf(t Target) (customfield.EntityType, string, bool) {
	for prefix, entity := range customPrefixes {
		if key, ok := strings.CutPrefix(t, prefix); ok {
			return entity, key, true
		}
	}
	return "", "", false
}

// entityOf is the record a target writes to: person, organisation, lead or relationship.
func entityOf(t Target) string {
	before, _, _ := strings.Cut(t, ".")
	return before
}

// allowed reports whether an import of the kind takes the entity's targets: an organisations import
// has no person and no lead; a people import no lead.
func allowed(kind Kind, entity string) bool {
	switch entity {
	case "person":
		return kind != KindOrganisations
	case "lead":
		return kind == KindLeads
	}
	return true
}

// Mapping is a target per column of the file's header, in order: Ignore for a column not imported.
// Columns past its end are not imported.
type Mapping []Target

// importable reports whether a custom field of the type takes values from a cell: money and references
// are not (a cell has no currency, and no file holds the CRM's ids).
func importable(t customfield.Type) bool {
	return t != customfield.TypeMoney && t != customfield.TypePersonRef && t != customfield.TypeOrgRef
}

// mappingError is the refusal of a mapping, with why.
func mappingError(format string, args ...any) error {
	return ErrMappingInvalid.WithDetail(fmt.Sprintf(format, args...))
}

// CheckMapping refuses (ErrMappingInvalid, saying why) a mapping with more targets than the header has
// columns, a target that is not one, one the kind does not take, one used twice, a relationship target
// without a line, a custom field that is not one of the record's (of its entity type, of the whole
// workspace or of the import's line, not archived) or whose type cannot be imported, and a mapping that
// maps nothing to say who a row is (a person's email or name, or an organisation's name or domain; for
// a people import, the person's).
func CheckMapping(m Mapping, header []string, kind Kind, line *uuid.UUID, defs []customfield.Def) error {
	if len(m) > len(header) {
		return mappingError("the mapping has %d columns; the file has %d", len(m), len(header))
	}
	seen := map[Target]bool{}
	for i, t := range m {
		if t == Ignore {
			continue
		}
		if seen[t] {
			return mappingError("column %d: %s is mapped twice", i+1, t)
		}
		seen[t] = true
		if err := checkTarget(t, kind, line, defs); err != nil {
			return mappingError("column %d: %s", i+1, err.Error())
		}
	}
	person := seen[PersonEmail] || seen[PersonName] || seen[PersonFirstName] || seen[PersonLastName]
	org := seen[OrganisationName] || seen[OrganisationDomain]
	switch {
	case kind == KindPeople && !person:
		return mappingError("map a column to the person's email address or name")
	case kind == KindOrganisations && !org:
		return mappingError("map a column to the organisation's name or domain")
	case kind == KindLeads && !person && !org:
		return mappingError("map a column to the person's email address or name, or to the organisation's name or domain")
	}
	return nil
}

// checkTarget is why the target is not one the import takes (nil: it is).
func checkTarget(t Target, kind Kind, line *uuid.UUID, defs []customfield.Def) error {
	entity := entityOf(t)
	if !allowed(kind, entity) {
		return fmt.Errorf("an import of %s takes no %s fields", kind, entity)
	}
	if entity == "relationship" && line == nil {
		return fmt.Errorf("%s needs the import's business line", t)
	}
	if slices.Contains(Targets, t) {
		return nil
	}
	ent, key, ok := customOf(t)
	if !ok {
		return fmt.Errorf("%q is not a field an import maps to", t)
	}
	d := defOf(defs, ent, key, line)
	switch {
	case d == nil:
		return fmt.Errorf("no %s custom field has the key %q", ent, key)
	case d.Archived:
		return fmt.Errorf("the custom field %q is archived", key)
	case !importable(d.Type):
		return fmt.Errorf("custom fields of type %s are not imported", d.Type)
	}
	return nil
}

// defOf is the field of the entity type with the key that applies to a record of the line: of the
// whole workspace, or of that line.
func defOf(defs []customfield.Def, entity customfield.EntityType, key string, line *uuid.UUID) *customfield.Def {
	for i := range defs {
		d := &defs[i]
		if d.EntityType == entity && d.Key == key && (d.BusinessLine == nil || (line != nil && *d.BusinessLine == *line)) {
			return d
		}
	}
	return nil
}

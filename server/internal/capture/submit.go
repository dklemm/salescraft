package capture

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/contact"
	"github.com/chaordic-io/crm/server/internal/customfield"
	"github.com/chaordic-io/crm/server/internal/deal"
	"github.com/chaordic-io/crm/server/internal/lead"
	"github.com/chaordic-io/crm/server/internal/money"
	"github.com/chaordic-io/crm/server/internal/pipeline"
	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// The limits of a capture's own fields.
const (
	// MaxAttributionBytes bounds a capture's attribution as JSON: below the leads table's CHECK of 4096
	// bytes, so the spaces Postgres adds when it prints jsonb as text (": " and ", ") always fit.
	MaxAttributionBytes = 4000
	// MaxWording is the longest consent wording, in characters.
	MaxWording = 2000
	// maxName is the longest name of a person or organisation, or a title, in characters.
	maxName = 200
	// maxNamePart is the longest first or last name of a person, in characters.
	maxNamePart = 100
	// maxPhone is the longest phone number of a person, in characters.
	maxPhone = 50
	// maxUTM is the longest UTM field of an attribution, in characters.
	maxUTM = 200
	// maxURL is the longest page, referrer or consent source, in characters.
	maxURL = 1000
	// futureSkew is how far ahead of the server's clock a consent may say it was given: clocks differ
	// (as touch.log's occurredAt, docs/assumptions/inbound.md#a30).
	futureSkew = 5 * time.Minute
)

// SubmitPerson is the person a capture matches by email, or creates.
type SubmitPerson struct {
	Email     string `json:"email,omitempty" maxLength:"254" doc:"One bare address. Required unless the capture names an organisation; a person who has it is the capture's, unchanged"`
	Name      string `json:"name,omitempty" maxLength:"200" doc:"Absent: firstName and lastName, else the email address"`
	FirstName string `json:"firstName,omitempty" maxLength:"100"`
	LastName  string `json:"lastName,omitempty" maxLength:"100"`
	Phone     string `json:"phone,omitempty" maxLength:"50"`
	Title     string `json:"title,omitempty" maxLength:"200" doc:"The person's job title"`
	Country   string `json:"country,omitempty" maxLength:"2" doc:"ISO 3166-1 alpha-2 code, in any case"`
}

// name is the person's name: the one given, else the first and last names, else the email address.
func (p *SubmitPerson) name() string {
	if n := strings.TrimSpace(p.Name); n != "" {
		return n
	}
	if n := strings.TrimSpace(strings.TrimSpace(p.FirstName) + " " + strings.TrimSpace(p.LastName)); n != "" {
		return n
	}
	return strings.TrimSpace(p.Email)
}

// SubmitOrganisation is the organisation a capture matches by domain, or creates.
type SubmitOrganisation struct {
	Name    string `json:"name,omitempty" maxLength:"200" doc:"Absent: the domain"`
	Domain  string `json:"domain,omitempty" maxLength:"253" doc:"A web domain or address; an organisation that has it is the capture's, unchanged"`
	Country string `json:"country,omitempty" maxLength:"2" doc:"ISO 3166-1 alpha-2 code, in any case"`
}

func (o *SubmitOrganisation) name() string {
	if n := strings.TrimSpace(o.Name); n != "" {
		return n
	}
	return strings.TrimSpace(o.Domain)
}

// SubmitLead is the lead a capture opens.
type SubmitLead struct {
	TargetPipelineID *uuid.UUID `json:"targetPipelineId,omitempty" doc:"A pipeline of the line, not archived: where a conversion opens the deal by default"`
	Title            string     `json:"title,omitempty" maxLength:"200" doc:"Absent: the person's name, else the organisation's"`
}

// SubmitDeal is the deal a capture opens instead of a lead (for a capture token, only one that allows
// deals; people and agents open deals as deal.create lets them).
type SubmitDeal struct {
	PipelineID        uuid.UUID   `json:"pipelineId" doc:"A pipeline of the line, not archived"`
	StageID           *uuid.UUID  `json:"stageId,omitempty" doc:"A stage of the pipeline; absent: its first stage"`
	Title             string      `json:"title,omitempty" maxLength:"200" doc:"Absent: the person's name, else the organisation's"`
	Currency          money.Code  `json:"currency,omitempty" doc:"An ISO 4217 code; absent: the line's default currency"`
	ExpectedCloseDate string      `json:"expectedCloseDate,omitempty" format:"date"`
	Motion            deal.Motion `json:"motion,omitempty" doc:"The fields of the pipeline's motion type, as deal.create takes them"`
}

// SubmitAttribution is where the capture came from on the web.
type SubmitAttribution struct {
	UTMSource   string `json:"utmSource,omitempty" maxLength:"200"`
	UTMMedium   string `json:"utmMedium,omitempty" maxLength:"200"`
	UTMCampaign string `json:"utmCampaign,omitempty" maxLength:"200"`
	UTMTerm     string `json:"utmTerm,omitempty" maxLength:"200"`
	UTMContent  string `json:"utmContent,omitempty" maxLength:"200"`
	PageURL     string `json:"pageUrl,omitempty" maxLength:"1000" doc:"The page the form was on"`
	Referrer    string `json:"referrer,omitempty" maxLength:"1000"`
}

func (a *SubmitAttribution) stored() lead.LeadAttribution {
	t := strings.TrimSpace
	return lead.LeadAttribution{
		UTMSource: t(a.UTMSource), UTMMedium: t(a.UTMMedium), UTMCampaign: t(a.UTMCampaign), UTMTerm: t(a.UTMTerm),
		UTMContent: t(a.UTMContent), PageURL: t(a.PageURL), Referrer: t(a.Referrer),
	}
}

// SubmitConsent is the consent the person gave: what they were shown, when and where (GDPR Art. 7(1):
// the controller can show that consent was given).
type SubmitConsent struct {
	Wording   string     `json:"wording" minLength:"1" maxLength:"2000" doc:"The wording the person agreed to, as shown"`
	GivenAt   *time.Time `json:"givenAt,omitempty" doc:"When they agreed; absent: now. At most 5 minutes ahead of the server's clock"`
	SourceURL string     `json:"sourceUrl,omitempty" maxLength:"1000" doc:"The page they agreed on"`
}

// SubmitCaptureInput is the input of capture.submit.
type SubmitCaptureInput struct {
	BusinessLineID uuid.UUID           `json:"businessLineId" doc:"The line (not archived) whose inbox the lead lands in; a capture token's own line"`
	Person         *SubmitPerson       `json:"person,omitempty" doc:"The person, matched by email or created; give a person, an organisation or both"`
	Organisation   *SubmitOrganisation `json:"organisation,omitempty" doc:"The organisation, matched by domain or created; a new person is linked to it"`
	Lead           *SubmitLead         `json:"lead,omitempty" doc:"The lead to open (the default when neither lead nor deal is given)"`
	Deal           *SubmitDeal         `json:"deal,omitempty" doc:"A deal to open instead of a lead: a capture token needs allowDeals (403 forbidden otherwise); people and agents open deals as deal.create lets them"`
	Tags           []string            `json:"tags,omitempty" maxItems:"50" doc:"The lead's or deal's tags"`
	OwnerEmail     string              `json:"ownerEmail,omitempty" maxLength:"254" doc:"The email address of a member with access to the line, who owns the lead or deal and new relationships"`
	CustomFields   contact.Custom      `json:"customFields,omitempty" doc:"Custom field values by key: the lead fields (or, with deal, the deal fields) of the workspace and the line"`
	Source         lead.Source         `json:"source,omitempty" enum:"api,manual,agent,import" doc:"The lead's source; absent: api"`
	Attribution    *SubmitAttribution  `json:"attribution,omitempty" doc:"UTM fields, page and referrer, at most 4000 bytes as JSON in all"`
	Consent        *SubmitConsent      `json:"consent,omitempty" doc:"The consent the person gave: it raises the person's cold or inbound basis with the line to consent, never one whose status is do_not_contact. An agent may not record consent (403 forbidden)"`
}

// BusinessLines is the line the capture goes to.
func (in SubmitCaptureInput) BusinessLines() []uuid.UUID { //nolint:gocritic // hugeParam: the command layer finds this method on the input value
	return []uuid.UUID{in.BusinessLineID}
}

// VersionOf is NoVersion: a capture checks no version.
func (SubmitCaptureInput) VersionOf() string { return command.NoVersion }

// Validate refuses a capture without a person or an organisation, a person without an email address
// when there is no organisation, a lead and a deal at once, and fields that break their rules.
func (in SubmitCaptureInput) Validate() error { //nolint:gocritic // hugeParam: the command layer finds this method on the input value
	switch {
	case in.Person == nil && in.Organisation == nil:
		return command.Invalid(command.CodeInvalidInput, "a capture names a person, an organisation or both")
	case in.Lead != nil && in.Deal != nil:
		return command.Invalid(command.CodeInvalidInput, "give lead or deal, not both")
	case in.Source == lead.SourceIngest || (in.Source != "" && !in.Source.Valid()):
		return command.Invalid(command.CodeInvalidInput, "source is one of api, manual, agent, import")
	}
	if err := in.validatePerson(); err != nil {
		return err
	}
	if err := in.validateOrganisation(); err != nil {
		return err
	}
	if err := in.validateRecord(); err != nil {
		return err
	}
	if in.OwnerEmail != "" {
		if _, err := contact.NormaliseEmail(in.OwnerEmail); err != nil {
			return command.Invalid(command.CodeInvalidInput, "ownerEmail is not one bare email address")
		}
	}
	if _, err := contact.NormaliseTags(in.Tags); err != nil {
		return command.Invalid(command.CodeInvalidInput, err.Error())
	}
	return in.validateWeb()
}

func (in *SubmitCaptureInput) validatePerson() error {
	p := in.Person
	if p == nil {
		return nil
	}
	if strings.TrimSpace(p.Email) == "" {
		if in.Organisation == nil {
			return command.Invalid(command.CodeInvalidInput, "person.email is required unless the capture names an organisation")
		}
		if p.name() == "" {
			return command.Invalid(command.CodeInvalidInput, "a person without an email address needs a name")
		}
	} else if _, err := contact.NormaliseEmail(p.Email); err != nil {
		return command.Invalid(command.CodeInvalidInput, "person.email is not one bare email address")
	}
	for _, f := range []field{
		{"person.name", p.Name, maxName},
		{"person.firstName", p.FirstName, maxNamePart},
		{"person.lastName", p.LastName, maxNamePart},
		{"person.title", p.Title, maxName},
		{"person.phone", p.Phone, maxPhone},
	} {
		if err := optionalLine(f.what, f.value, f.max); err != nil {
			return err
		}
	}
	if _, err := contact.NormaliseCountry(p.Country); err != nil {
		return command.Invalid(command.CodeInvalidInput, "person.country is not an ISO 3166-1 alpha-2 code")
	}
	return nil
}

func (in *SubmitCaptureInput) validateOrganisation() error {
	o := in.Organisation
	if o == nil {
		return nil
	}
	if strings.TrimSpace(o.Domain) == "" && strings.TrimSpace(o.Name) == "" {
		return command.Invalid(command.CodeInvalidInput, "organisation needs a name or a domain")
	}
	if strings.TrimSpace(o.Domain) != "" {
		if _, err := contact.NormaliseDomain(o.Domain); err != nil {
			return command.Invalid(command.CodeInvalidInput, "organisation.domain is not a web domain")
		}
	}
	if err := optionalLine("organisation.name", o.Name, maxName); err != nil {
		return err
	}
	if _, err := contact.NormaliseCountry(o.Country); err != nil {
		return command.Invalid(command.CodeInvalidInput, "organisation.country is not an ISO 3166-1 alpha-2 code")
	}
	return nil
}

func (in *SubmitCaptureInput) validateRecord() error {
	if in.Lead != nil {
		if err := optionalLine("lead.title", in.Lead.Title, lead.MaxTitle); err != nil {
			return err
		}
	}
	if in.Deal != nil {
		if err := optionalLine("deal.title", in.Deal.Title, lead.MaxTitle); err != nil {
			return err
		}
	}
	return nil
}

func (in *SubmitCaptureInput) validateWeb() error {
	if a := in.Attribution; a != nil {
		fields := []field{
			{"attribution.utmSource", a.UTMSource, maxUTM},
			{"attribution.utmMedium", a.UTMMedium, maxUTM},
			{"attribution.utmCampaign", a.UTMCampaign, maxUTM},
			{"attribution.utmTerm", a.UTMTerm, maxUTM},
			{"attribution.utmContent", a.UTMContent, maxUTM},
			{"attribution.pageUrl", a.PageURL, maxURL},
			{"attribution.referrer", a.Referrer, maxURL},
		}
		for _, f := range fields {
			if err := optionalLine(f.what, f.value, f.max); err != nil {
				return err
			}
		}
		raw, _ := json.Marshal(a.stored()) // strings only: encoding cannot fail
		if len(raw) > MaxAttributionBytes {
			return command.Invalid(command.CodeInvalidInput, "the attribution is larger than 4000 bytes as JSON")
		}
	}
	if c := in.Consent; c != nil {
		if strings.TrimSpace(c.Wording) == "" {
			return command.Invalid(command.CodeInvalidInput, "consent.wording is blank")
		}
		if err := command.CheckText("consent.wording", c.Wording, MaxWording); err != nil {
			return fmt.Errorf("check the consent: %w", err)
		}
		if err := optionalLine("consent.sourceUrl", c.SourceURL, maxURL); err != nil {
			return err
		}
	}
	return nil
}

// field is a text field of the input, where it is and its longest length in characters.
type field struct {
	what, value string
	max         int
}

// optionalLine refuses a one-line text that is given and breaks command.CheckLine.
func optionalLine(what, s string, maxLen int) error {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	if err := command.CheckLine(what, s, maxLen); err != nil {
		return fmt.Errorf("check %s: %w", what, err)
	}
	return nil
}

// Captured is the answer of capture.submit: ids only, so a capture token learns nothing of the records
// it matched.
type Captured struct {
	Created        bool             `json:"created" doc:"false: the person (or organisation) had an open lead in the line; that lead is answered, and the capture added to its timeline"`
	LeadID         *uuid.UUID       `json:"leadId,omitempty" doc:"The lead opened, or the open lead found"`
	DealID         *uuid.UUID       `json:"dealId,omitempty" doc:"The deal opened (a capture with deal)"`
	PersonID       *uuid.UUID       `json:"personId,omitempty"`
	OrganisationID *uuid.UUID       `json:"organisationId,omitempty"`
	Changes        []command.Change `json:"changes" nullable:"false" doc:"For an open lead found: the attribution and consent this capture brought, from null; for a deal opened: the consent it brought, from null"`
}

// Submit captures a person or organisation into a line's inbox (docs/SPEC.md R-3.9.3).
var Submit = command.Define(command.Info{
	Name: SubmitCommand, Permission: command.PermData,
	Summary: "Capture a lead (or a deal) with its person and organisation",
	Description: "In one call: matches the person by email and the organisation by domain, or creates them; gives each a relationship with the line " +
		"whose contact basis is never weakened (a new one inbound, or consent when consent is recorded; recorded consent raises cold and inbound to consent; " +
		"a relationship whose status is do_not_contact never changes; an agent's capture gives new relationships cold, changes no existing one and may not " +
		"record consent); and opens a lead in the line's inbox, or a deal (for a capture token, only when it allows deals). A person or organisation with an open lead in the line gets no second one: that lead is answered " +
		"with created false. Send the form submission's id as the Idempotency-Key.",
}, submit)

// subjects are the person and organisation a capture is about.
type subjects struct {
	person, org *uuid.UUID
	name        string // the default title: the person's name, else the organisation's
}

func submit(ctx context.Context, tx command.Tx, actor *command.Actor, in SubmitCaptureInput) (Captured, []command.EntityRef, error) { //nolint:gocritic // hugeParam: command.Handler takes the input by value
	line := in.BusinessLineID
	if in.Consent != nil {
		if actor.Kind == command.ActorAgent {
			return Captured{}, nil, ErrAgentConsent
		}
		if in.Consent.GivenAt != nil && in.Consent.GivenAt.After(tx.Now().Add(futureSkew)) {
			return Captured{}, nil, command.Invalid(command.CodeInvalidInput, "consent.givenAt is in the future")
		}
	}
	if _, err := contact.ShareLine(ctx, tx, actor, line, pipeline.ErrBusinessLineNotFound); err != nil {
		return Captured{}, nil, err //nolint:wrapcheck // the line's refusal, as it is
	}
	if in.Deal != nil {
		if err := mayOpenDeals(ctx, tx, actor); err != nil {
			return Captured{}, nil, err
		}
	}
	owner, err := ownerOf(ctx, tx, actor, line, in.OwnerEmail)
	if err != nil {
		return Captured{}, nil, err
	}
	s, refs, err := matchSubjects(ctx, tx, actor, &in)
	if err != nil {
		return Captured{}, nil, err
	}
	relRefs, err := relate(ctx, tx, actor, line, owner, &s, in.Consent != nil)
	if err != nil {
		return Captured{}, nil, err
	}
	refs = append(refs, relRefs...)
	out := Captured{PersonID: s.person, OrganisationID: s.org, Changes: []command.Change{}}
	if in.Deal != nil {
		d, dealRefs, derr := openDeal(ctx, tx, actor, &in, owner, &s)
		if derr != nil {
			return Captured{}, nil, derr
		}
		out.Created, out.DealID = true, &d.ID
		out.Changes = consentChange(nil, in.Consent, tx.Now())
		return out, command.DedupeRefs(append(dealRefs, refs...)), nil
	}
	l, created, err := openLead(ctx, tx, actor, &in, owner, &s)
	if err != nil {
		return Captured{}, nil, err
	}
	out.Created, out.LeadID = created, &l.ID
	if !created {
		out.Changes = repeatChanges(&in, tx.Now())
	}
	return out, command.DedupeRefs(append([]command.EntityRef{command.InLine("lead", l.ID, line)}, refs...)), nil
}

// mayOpenDeals refuses a capture token that was not created with allowDeals. People and agents may
// open deals as deal.create lets them.
func mayOpenDeals(ctx context.Context, tx command.Tx, actor *command.Actor) error {
	if actor.Kind != command.ActorIntegration {
		return nil
	}
	t, err := tx.Q.GetCaptureToken(ctx, db.GetCaptureTokenParams{WorkspaceID: actor.Workspace, ID: actor.ID})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return ErrDealsNotAllowed // an integration that is no capture token
	case err != nil:
		return fmt.Errorf("read the capture token: %w", err)
	case !t.AllowDeals:
		return ErrDealsNotAllowed
	}
	return nil
}

// ownerOf is the owner of what the capture opens: the member with ownerEmail, who must have access to
// the line; else, as lead.create does, a person running it.
func ownerOf(ctx context.Context, tx command.Tx, actor *command.Actor, line uuid.UUID, email string) (*uuid.UUID, error) {
	var asked *uuid.UUID
	if email != "" {
		normal, _ := contact.NormaliseEmail(email) // checked by Validate
		id, err := tx.Q.FindMemberByEmail(ctx, db.FindMemberByEmailParams{WorkspaceID: actor.Workspace, Email: normal})
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			return nil, contact.ErrOwnerNotMember.WithDetail("ownerEmail is not the email address of a member of this workspace")
		case err != nil:
			return nil, fmt.Errorf("find the owner: %w", err)
		}
		asked = &id
	}
	owner, err := contact.OwnerOf(ctx, tx, actor, asked, &line, true)
	if err != nil {
		return nil, err //nolint:wrapcheck // a refusal the caller answers as it is
	}
	return owner, nil
}

// matchSubjects matches or creates the organisation, then the person (a new one linked to the
// organisation), as organisation.create and person.create do.
func matchSubjects(ctx context.Context, tx command.Tx, actor *command.Actor, in *SubmitCaptureInput) (subjects, []command.EntityRef, error) {
	var (
		s    subjects
		refs []command.EntityRef
	)
	if o := in.Organisation; o != nil {
		var domains []string
		if strings.TrimSpace(o.Domain) != "" {
			domains = []string{o.Domain}
		}
		org, orgRefs, err := contact.MatchOrCreateOrganisation(ctx, tx, actor, contact.CreateOrganisationInput{Name: o.name(), Domains: domains, Country: o.Country})
		if err != nil {
			return subjects{}, nil, fmt.Errorf("organisation: %w", err)
		}
		s.org, s.name = &org.ID, org.Name
		refs = append(refs, orgRefs...)
	}
	if p := in.Person; p != nil {
		pin := contact.CreatePersonInput{Name: p.name(), Title: strings.TrimSpace(p.Title), Country: p.Country, OrganisationID: s.org}
		if strings.TrimSpace(p.Email) != "" {
			pin.Emails = []string{p.Email}
		}
		if strings.TrimSpace(p.Phone) != "" {
			pin.Phones = []contact.Phone{{Number: strings.TrimSpace(p.Phone)}}
		}
		person, personRefs, err := contact.MatchOrCreatePerson(ctx, tx, actor, pin)
		if err != nil {
			return subjects{}, nil, fmt.Errorf("person: %w", err)
		}
		s.person, s.name = &person.ID, person.Name
		refs = append(refs, personRefs...)
	}
	return s, refs, nil
}

// relate gives the person and the organisation each a relationship with the line, status prospect,
// with the contact basis MergeBasis gives (consent is the person's only), and raises the basis of one
// they have when MergeBasis says so. It answers the references of the relationships created or changed.
func relate(ctx context.Context, tx command.Tx, actor *command.Actor, line uuid.UUID, owner *uuid.UUID, s *subjects, consent bool) ([]command.EntityRef, error) {
	agent := actor.Kind == command.ActorAgent
	var refs []command.EntityRef
	for _, sub := range []struct {
		person, org *uuid.UUID
		consent     bool
	}{{person: s.person, consent: consent}, {org: s.org}} {
		if sub.person == nil && sub.org == nil {
			continue
		}
		basis, _ := MergeBasis(Standing{}, sub.consent, agent)
		ownerID := owner
		if ownerID == nil {
			ownerID = &uuid.Nil // no owner: OwnerOf would otherwise make a person running it the owner
		}
		r, created, err := contact.EnsureRelationship(ctx, tx, actor, contact.CreateRelationshipInput{
			BusinessLineID: line, PersonID: sub.person, OrganisationID: sub.org, Status: contact.StatusProspect,
			ContactBasis: basis, OwnerID: ownerID,
		})
		if err != nil {
			return nil, fmt.Errorf("the relationship with the line: %w", err)
		}
		if created {
			refs = append(refs, contact.RelationshipRefs(&r)...)
			continue
		}
		changed, err := raiseBasis(ctx, tx, actor, r.ID, sub.consent, agent)
		if err != nil {
			return nil, err
		}
		if changed {
			refs = append(refs, contact.RelationshipRefs(&r)...)
		}
	}
	return refs, nil
}

// raiseBasis gives an existing relationship the basis MergeBasis says, read again under its lock.
func raiseBasis(ctx context.Context, tx command.Tx, actor *command.Actor, id uuid.UUID, consent, agent bool) (bool, error) {
	r, err := tx.Q.LockRelationship(ctx, db.LockRelationshipParams{WorkspaceID: actor.Workspace, ID: id})
	if err != nil {
		return false, fmt.Errorf("lock the relationship: %w", err)
	}
	if r.DeletedAt != nil {
		return false, nil
	}
	basis, changed := MergeBasis(Standing{Exists: true, Basis: contact.Basis(r.ContactBasis), Status: contact.Status(r.Status)}, consent, agent)
	if !changed {
		return false, nil
	}
	if _, err := tx.Q.UpdateRelationship(ctx, db.UpdateRelationshipParams{
		WorkspaceID: actor.Workspace, ID: r.ID, Status: r.Status, ContactBasis: string(basis), OwnerID: r.OwnerID, Tags: r.Tags, Custom: r.Custom,
	}); err != nil {
		return false, fmt.Errorf("raise the relationship's contact basis: %w", err)
	}
	return true, nil
}

// openLead answers the open lead of the capture's person (or, without one, of its organisation) in the
// line, created false; or opens a new one.
func openLead(ctx context.Context, tx command.Tx, actor *command.Actor, in *SubmitCaptureInput, owner *uuid.UUID, s *subjects) (db.Lead, bool, error) {
	line := in.BusinessLineID
	existing, found, err := openLeadOf(ctx, tx, actor, line, s)
	if err != nil || found {
		return existing, false, err
	}
	var target *uuid.UUID
	title := s.name
	if in.Lead != nil {
		if t := strings.TrimSpace(in.Lead.Title); t != "" {
			title = t
		}
		if in.Lead.TargetPipelineID != nil && *in.Lead.TargetPipelineID != uuid.Nil {
			target = in.Lead.TargetPipelineID
			if perr := lead.PipelineOfLine(ctx, tx, actor, line, *target, ErrPipelineOtherLine); perr != nil {
				return db.Lead{}, false, perr //nolint:wrapcheck // the pipeline's refusal, as it is
			}
		}
	}
	vals, err := contact.CustomValues(ctx, tx, actor, customfield.EntityLead, &line, in.CustomFields, customfield.ModeCreate)
	if err != nil {
		return db.Lead{}, false, err //nolint:wrapcheck // wrapped by contact
	}
	custom, _, err := contact.MergeCustom(contact.Custom{}, vals)
	if err != nil {
		return db.Lead{}, false, err //nolint:wrapcheck // wrapped by contact
	}
	tags, _ := contact.NormaliseTags(in.Tags) // checked by Validate
	attribution := []byte("{}")
	if in.Attribution != nil {
		attribution, _ = json.Marshal(in.Attribution.stored()) // strings only: encoding cannot fail
	}
	consent, err := consentOf(in.Consent, tx.Now())
	if err != nil {
		return db.Lead{}, false, err
	}
	source := in.Source
	if source == "" {
		source = lead.SourceAPI
	}
	id, err := uuid.NewV7()
	if err != nil {
		return db.Lead{}, false, fmt.Errorf("lead id: %w", err)
	}
	kind, by := contact.Creator(actor)
	l, err := tx.Q.CreateCapturedLead(ctx, db.CreateCapturedLeadParams{
		WorkspaceID: actor.Workspace, ID: id, BusinessLineID: line, Title: title, Source: string(source), TargetPipelineID: target,
		PersonID: s.person, OrganisationID: s.org, OwnerID: owner, Attribution: attribution, Consent: consent,
		Tags: command.NonNil(tags), Custom: custom, CreatedByKind: kind, CreatedByID: by,
	})
	if store.ForeignKeyViolation(err, "") {
		return db.Lead{}, false, contact.ErrOwnerNotMember // the owner left the workspace meanwhile
	}
	if err != nil {
		return db.Lead{}, false, fmt.Errorf("create the lead: %w", err)
	}
	return l, true, nil
}

// openLeadOf is the subject's open lead in the line, taking the capture lock of the subject first so a
// capture running at the same time finds the lead this one opens.
func openLeadOf(ctx context.Context, tx command.Tx, actor *command.Actor, line uuid.UUID, s *subjects) (db.Lead, bool, error) {
	key := "organisation:" + uuidText(s.org)
	if s.person != nil {
		key = "person:" + s.person.String()
	}
	if err := tx.Q.LockCaptureKey(ctx, db.LockCaptureKeyParams{WorkspaceID: actor.Workspace, Key: key + ":" + line.String()}); err != nil {
		return db.Lead{}, false, fmt.Errorf("lock the capture: %w", err)
	}
	var (
		l   db.Lead
		err error
	)
	if s.person != nil {
		l, err = tx.Q.FindOpenLeadOfPerson(ctx, db.FindOpenLeadOfPersonParams{WorkspaceID: actor.Workspace, BusinessLineID: line, PersonID: s.person})
	} else {
		l, err = tx.Q.FindOpenLeadOfOrganisation(ctx, db.FindOpenLeadOfOrganisationParams{WorkspaceID: actor.Workspace, BusinessLineID: line, OrganisationID: s.org})
	}
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return db.Lead{}, false, nil
	case err != nil:
		return db.Lead{}, false, fmt.Errorf("look up the open lead: %w", err)
	}
	return l, true, nil
}

func uuidText(id *uuid.UUID) string {
	if id == nil {
		return ""
	}
	return id.String()
}

// consentRecord is the consent as the capture records it: its wording and source trimmed, given now
// unless it says when.
func consentRecord(c *SubmitConsent, now time.Time) lead.LeadConsent {
	given := now
	if c.GivenAt != nil {
		given = *c.GivenAt
	}
	return lead.LeadConsent{Wording: strings.TrimSpace(c.Wording), GivenAt: &given, SourceURL: strings.TrimSpace(c.SourceURL)}
}

// consentOf is the consent as the lead keeps it (consentRecord); nil for none.
func consentOf(c *SubmitConsent, now time.Time) ([]byte, error) {
	if c == nil {
		return nil, nil
	}
	raw, err := json.Marshal(consentRecord(c, now))
	if err != nil {
		return nil, fmt.Errorf("encode the consent: %w", err)
	}
	return raw, nil
}

// repeatChanges are what a capture that found an open lead brought: its attribution and consent, as
// changes from null, so the lead's timeline shows them on the capture's event.
func repeatChanges(in *SubmitCaptureInput, now time.Time) []command.Change {
	changes := []command.Change{}
	if in.Attribution != nil {
		changes = append(changes, command.Change{Field: "attribution", From: nil, To: in.Attribution.stored()})
	}
	return consentChange(changes, in.Consent, now)
}

// consentChange appends the consent c as a change from null, as consentRecord resolves it, so the
// timeline of the capture's event shows when and where it was given; nothing for no consent.
func consentChange(changes []command.Change, c *SubmitConsent, now time.Time) []command.Change {
	if changes == nil {
		changes = []command.Change{}
	}
	if c == nil {
		return changes
	}
	return append(changes, command.Change{Field: "consent", From: nil, To: consentRecord(c, now)})
}

// openDeal opens the capture's deal through deal creation (R-3.6.1), in a pipeline of the line.
func openDeal(ctx context.Context, tx command.Tx, actor *command.Actor, in *SubmitCaptureInput, owner *uuid.UUID, s *subjects) (deal.Deal, []command.EntityRef, error) {
	d := in.Deal
	if err := lead.PipelineOfLine(ctx, tx, actor, in.BusinessLineID, d.PipelineID, ErrPipelineOtherLine); err != nil {
		return deal.Deal{}, nil, err //nolint:wrapcheck // the pipeline's refusal, as it is
	}
	title := strings.TrimSpace(d.Title)
	if title == "" {
		title = s.name
	}
	var people []deal.PersonRole
	if s.person != nil {
		people = []deal.PersonRole{{PersonID: *s.person}}
	}
	created, refs, err := deal.Create(ctx, tx, actor, deal.CreateDealInput{
		PipelineID: d.PipelineID, StageID: d.StageID, Title: title, OrganisationID: s.org, OwnerID: owner, Currency: d.Currency,
		ExpectedCloseDate: d.ExpectedCloseDate, Motion: d.Motion, People: people, Tags: in.Tags, Custom: in.CustomFields,
	})
	if err != nil {
		return deal.Deal{}, nil, fmt.Errorf("the capture's deal: %w", err)
	}
	return created, refs, nil
}

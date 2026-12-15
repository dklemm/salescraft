package capture_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/capture"
	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/contact"
	"github.com/chaordic-io/crm/server/internal/deal"
	"github.com/chaordic-io/crm/server/internal/lead"
	"github.com/chaordic-io/crm/server/internal/pipeline"
	"github.com/chaordic-io/crm/server/internal/store/db"
	"github.com/chaordic-io/crm/server/internal/workspace"
)

// capture_token.create answers the token once: crmc_ and 43 characters, its hint its last 4. The
// database keeps its SHA-256, never the token, and neither the event nor the idempotency result keeps
// it, so a replay leaves it out (docs/SPEC.md R-3.9.1).
func TestCreateTokenShowsItOnce(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	opts := command.Options{IdempotencyKey: "create-token-1"}
	in := capture.CreateCaptureTokenInput{Name: "  Website form ", BusinessLineID: c.line, AllowDeals: true}
	res, err := e.run(c.owner, "capture_token.create", in, opts)
	if err != nil {
		t.Fatal(err)
	}
	tok, _ := res.Output.(capture.CreatedCaptureToken)
	if !strings.HasPrefix(tok.Secret, capture.TokenPrefix) || len(tok.Secret) != 48 {
		t.Fatalf("token %q is not crmc_ and 43 characters", tok.Secret)
	}
	if tok.Name != "Website form" || tok.BusinessLineID != c.line || !tok.AllowDeals || tok.TokenHint != tok.Secret[44:] ||
		tok.CreatedBy.Kind != command.ActorUser || tok.ExpiresAt != nil || tok.RevokedAt != nil || tok.LastUsedAt != nil {
		t.Errorf("token %+v", tok.CaptureToken)
	}
	hash, _ := capture.ParseToken(tok.Secret)
	if n := e.count(t, c.ws, "SELECT count(*) FROM capture_tokens WHERE id = $1 AND token_hash = $2", tok.ID, hash); n != 1 {
		t.Error("the row does not hold the token's SHA-256")
	}

	replay, err := e.run(c.owner, "capture_token.create", in, opts)
	if err != nil || !replay.Replayed {
		t.Fatalf("replay: %v (replayed %v)", err, replay.Replayed)
	}
	if out, jerr := json.Marshal(replay.Output); jerr != nil || strings.Contains(string(out), tok.Secret) || strings.Contains(string(out), `"token"`) {
		t.Errorf("the replay holds the token: %s (%v)", out, jerr)
	}
	for table, dump := range e.dump(t, c.ws) {
		if strings.Contains(dump, tok.Secret[len(capture.TokenPrefix):]) {
			t.Errorf("table %s holds the token", table)
		}
	}
	listed, err := e.tokens.Tokens(t.Context(), c.owner, uuid.Nil)
	if err != nil || len(listed) != 1 || listed[0].ID != tok.ID {
		t.Fatalf("tokens: %v %v", listed, err)
	}
	if out, jerr := json.Marshal(listed); jerr != nil || strings.Contains(string(out), tok.Secret) {
		t.Errorf("the list holds the token (%v)", jerr)
	}
}

// dump is every row of the tables a token's creation writes, as text.
func (e env) dump(t *testing.T, ws uuid.UUID) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := e.store.WithTenant(t.Context(), ws, func(_ *db.Queries, tx pgx.Tx) error {
		for _, table := range []string{"events", "idempotency_keys", "capture_tokens"} {
			var s string
			if err := tx.QueryRow(t.Context(), "SELECT coalesce(string_agg(t::text, E'\\n'), '') FROM "+table+" t").Scan(&s); err != nil {
				return err
			}
			out[table] = s
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// Owners and admins manage capture tokens (docs/assumptions/inbound.md#a2); renaming changes the name
// only, revoking twice changes nothing more, and an unknown token is capture_token_not_found. An expiry
// must be in the future.
func TestTokenCommands(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	_, err := e.run(c.member, "capture_token.create", capture.CreateCaptureTokenInput{Name: "Form", BusinessLineID: c.line})
	wantError(t, err, command.ErrForbidden)
	_, err = e.tokens.Tokens(t.Context(), c.member, uuid.Nil)
	wantError(t, err, command.ErrForbidden)
	_, err = e.run(c.owner, "capture_token.create", capture.CreateCaptureTokenInput{Name: "Form", BusinessLineID: c.line, ExpiresAt: ref(time.Now().Add(-time.Minute))})
	wantError(t, err, invalid)
	_, err = e.run(c.owner, "capture_token.create", capture.CreateCaptureTokenInput{Name: " ", BusinessLineID: c.line})
	wantError(t, err, invalid)
	_, err = e.run(c.owner, "capture_token.create", capture.CreateCaptureTokenInput{Name: "Form", BusinessLineID: uuid.Must(uuid.NewV7())})
	wantError(t, err, pipeline.ErrBusinessLineNotFound)

	tok, _ := e.newToken(t, &c, c.line, false)
	renamed := mustRun[capture.RenamedCaptureToken](t, e, c.owner, "capture_token.rename", capture.RenameCaptureTokenInput{TokenID: tok.ID, Name: " Newsletter "})
	if renamed.Name != "Newsletter" || len(renamed.Changes) != 1 || renamed.TokenHint != tok.TokenHint {
		t.Errorf("renamed %+v", renamed)
	}
	if again := mustRun[capture.RenamedCaptureToken](t, e, c.owner, "capture_token.rename", capture.RenameCaptureTokenInput{TokenID: tok.ID, Name: "Newsletter"}); len(again.Changes) != 0 {
		t.Errorf("the same name changed %v", again.Changes)
	}
	revoked := mustRun[capture.CaptureToken](t, e, c.owner, "capture_token.revoke", capture.RevokeCaptureTokenInput{TokenID: tok.ID})
	if revoked.RevokedAt == nil {
		t.Fatal("not revoked")
	}
	if again := mustRun[capture.CaptureToken](t, e, c.owner, "capture_token.revoke", capture.RevokeCaptureTokenInput{TokenID: tok.ID}); !again.RevokedAt.Equal(*revoked.RevokedAt) {
		t.Errorf("revoked again at %v, first %v", again.RevokedAt, revoked.RevokedAt)
	}
	_, err = e.run(c.owner, "capture_token.revoke", capture.RevokeCaptureTokenInput{TokenID: uuid.Must(uuid.NewV7())})
	wantError(t, err, capture.ErrTokenNotFound)

	other, _ := e.newToken(t, &c, c.other, false)
	listed, err := e.tokens.Tokens(t.Context(), c.owner, c.other)
	if err != nil || len(listed) != 1 || listed[0].ID != other.ID {
		t.Errorf("the other line's tokens: %v %v", listed, err)
	}
}

// A token authenticates as an integration of its line whose scope is capture.submit, and records its
// use. A revoked, expired, unknown, malformed or other workspace's token is unauthenticated, the same
// answer for each (docs/SPEC.md R-3.9.2; docs/assumptions/inbound.md#a3).
func TestAuthenticator(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	tok, actor := e.newToken(t, &c, c.line, false)
	if actor.Kind != command.ActorIntegration || actor.ID != tok.ID || actor.Workspace != c.ws || actor.Role != "" ||
		!actor.Lines.Allows(c.line) || actor.Lines.Allows(c.other) || len(actor.Scope) != 1 || actor.Scope[0] != capture.SubmitCommand {
		t.Errorf("actor %+v", actor)
	}
	listed, _ := e.tokens.Tokens(t.Context(), c.owner, c.line)
	if len(listed) != 1 || listed[0].LastUsedAt == nil {
		t.Errorf("the use is not recorded: %+v", listed)
	}

	expiring := mustRun[capture.CreatedCaptureToken](t, e, c.owner, "capture_token.create", capture.CreateCaptureTokenInput{
		Name: "Campaign", BusinessLineID: c.line, ExpiresAt: ref(time.Now().Add(time.Hour)),
	})
	if _, err := e.auth.Verify(t.Context(), c.ws, expiring.Secret); err != nil {
		t.Errorf("before its expiry: %v", err)
	}
	later := capture.NewAuthenticator(e.store, func() time.Time { return time.Now().Add(2 * time.Hour) })
	_, err := later.Verify(t.Context(), c.ws, expiring.Secret)
	wantError(t, err, command.ErrUnauthenticated)

	otherWS := e.newCast(t)
	unknown, _, _ := capture.NewToken()

	for _, try := range []struct {
		name, token string
		ws          uuid.UUID
	}{
		{"unknown", unknown, c.ws}, {"malformed", tok.Secret + "x", c.ws}, {"other workspace", tok.Secret, otherWS.ws}, {"no workspace", tok.Secret, uuid.Nil},
	} {
		if _, verr := e.auth.Verify(t.Context(), try.ws, try.token); !errors.Is(verr, command.ErrUnauthenticated) {
			t.Errorf("%s: %v", try.name, verr)
		}
	}
	mustRun[capture.CaptureToken](t, e, c.owner, "capture_token.revoke", capture.RevokeCaptureTokenInput{TokenID: tok.ID})
	_, err = e.auth.Verify(t.Context(), c.ws, tok.Secret)
	wantError(t, err, command.ErrUnauthenticated)
}

// A token's last use is written at most every 5 minutes (docs/SPEC.md R-3.9.1): a use within 5 minutes
// of the last one recorded leaves it, a later one moves it.
func TestAuthenticatorRecordsUseEvery5Minutes(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	tok, _ := e.newToken(t, &c, c.line, false)
	start := time.Now().Add(time.Hour).Truncate(time.Microsecond) // after newToken's own use, by more than 5 minutes
	lastUsed := func() time.Time {
		t.Helper()
		var at time.Time
		e.query(t, c.ws, "SELECT last_used_at FROM capture_tokens WHERE id = $1", []any{tok.ID}, &at)
		return at
	}
	for _, step := range []struct {
		after time.Duration
		want  time.Duration
	}{{0, 0}, {time.Minute, 0}, {4*time.Minute + 59*time.Second, 0}, {6 * time.Minute, 6 * time.Minute}} {
		now := start.Add(step.after)
		if _, err := capture.NewAuthenticator(e.store, func() time.Time { return now }).Verify(t.Context(), c.ws, tok.Secret); err != nil {
			t.Fatal(err)
		}
		if got := lastUsed(); !got.Equal(start.Add(step.want)) {
			t.Errorf("after a use at +%s: last used at +%s, want +%s", step.after, got.Sub(start), step.want)
		}
	}
}

// A capture token runs capture.submit into its own line only: any other command is forbidden, another
// line business_line_forbidden (docs/SPEC.md §2, R-3.9.2).
func TestTokenScope(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	_, actor := e.newToken(t, &c, c.line, false)
	_, err := e.run(actor, "lead.create", lead.CreateLeadInput{BusinessLineID: c.line, Person: &contact.CreatePersonInput{Name: "Ann"}})
	wantError(t, err, command.ErrForbidden)
	_, err = e.run(actor, "capture_token.create", capture.CreateCaptureTokenInput{Name: "Mine", BusinessLineID: c.line})
	wantError(t, err, command.ErrForbidden)
	_, err = e.run(actor, capture.SubmitCommand, capture.SubmitCaptureInput{BusinessLineID: c.other, Person: &capture.SubmitPerson{Email: "ann@example.com"}})
	wantError(t, err, command.ErrLineForbidden)
}

// A capture matches or creates the person and the organisation, links a new person to the
// organisation, gives both a relationship with the line with the basis inbound, and opens a lead (source
// api, its title the person's name) with the attribution and tags, in one command with one event
// (docs/SPEC.md R-3.9.3; docs/assumptions/inbound.md#a5).
func TestSubmitOpensALead(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	tok, actor := e.newToken(t, &c, c.line, false)
	in := capture.SubmitCaptureInput{
		BusinessLineID: c.line,
		Person:         &capture.SubmitPerson{Email: " Ann@Example.com ", FirstName: "Ann", LastName: "Lee", Phone: "+41 44 000 00 00", Country: "ch"},
		Organisation:   &capture.SubmitOrganisation{Name: "Example AG", Domain: "https://www.example.com/about"},
		Tags:           []string{"webinar", " Webinar "},
		Attribution:    &capture.SubmitAttribution{UTMSource: "newsletter", UTMCampaign: "spring", PageURL: "https://example.org/signup"},
	}
	res, err := e.run(actor, capture.SubmitCommand, in)
	if err != nil {
		t.Fatal(err)
	}
	out, _ := res.Output.(capture.Captured)
	if !out.Created || out.LeadID == nil || out.PersonID == nil || out.OrganisationID == nil || out.DealID != nil || len(out.Changes) != 0 {
		t.Fatalf("captured %+v", out)
	}
	l, err := e.leads.Lead(t.Context(), c.owner, *out.LeadID)
	if err != nil {
		t.Fatal(err)
	}
	if l.Source != lead.SourceAPI || l.Status != lead.StatusNew || l.Title != "Ann Lee" || l.BusinessLineID != c.line ||
		l.Person == nil || l.Person.Email != "ann@example.com" || l.Organisation == nil || l.Organisation.Domain != "example.com" ||
		l.Attribution.UTMSource != "newsletter" || l.Attribution.PageURL != "https://example.org/signup" || l.Consent != nil ||
		len(l.Tags) != 1 || l.Tags[0] != "webinar" || l.OwnerID != nil || l.CreatedBy.Kind != command.ActorIntegration || *l.CreatedBy.ID != tok.ID {
		t.Errorf("lead %+v", l)
	}
	if b := e.basis(t, c.ws, c.line, "person_id", *out.PersonID); b != contact.BasisInbound {
		t.Errorf("the person's basis %s, want inbound", b)
	}
	if b := e.basis(t, c.ws, c.line, "organisation_id", *out.OrganisationID); b != contact.BasisInbound {
		t.Errorf("the organisation's basis %s, want inbound", b)
	}
	if n := e.count(t, c.ws, "SELECT count(*) FROM person_organisations WHERE person_id = $1 AND organisation_id = $2", *out.PersonID, *out.OrganisationID); n != 1 {
		t.Error("the new person is not linked to the organisation")
	}
	var entities string
	e.query(t, c.ws, "SELECT count(*)::text || ' ' || string_agg(e.entities::text, '') FROM events e WHERE command = $1", []any{capture.SubmitCommand}, &entities)
	for _, want := range []string{"1 ", `"lead"`, `"person"`, `"organisation"`, `"relationship"`} {
		if !strings.Contains(entities, want) {
			t.Errorf("events %s: want %s", entities, want)
		}
	}
}

// Recorded consent gives the person's relationship the basis consent (the organisation's stays inbound)
// and is kept on the lead with when and where it was given (docs/SPEC.md §3.9).
func TestSubmitWithConsent(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	_, actor := e.newToken(t, &c, c.line, false)
	given := time.Date(2026, 12, 1, 9, 30, 0, 0, time.UTC)
	out := mustRun[capture.Captured](t, e, actor, capture.SubmitCommand, capture.SubmitCaptureInput{
		BusinessLineID: c.line, Person: &capture.SubmitPerson{Email: "bo@example.com", Name: "Bo"}, Organisation: &capture.SubmitOrganisation{Domain: "example.net"},
		Consent: &capture.SubmitConsent{Wording: "Send me the newsletter.", GivenAt: &given, SourceURL: "https://example.net/form"},
	})
	if b := e.basis(t, c.ws, c.line, "person_id", *out.PersonID); b != contact.BasisConsent {
		t.Errorf("the person's basis %s, want consent", b)
	}
	if b := e.basis(t, c.ws, c.line, "organisation_id", *out.OrganisationID); b != contact.BasisInbound {
		t.Errorf("the organisation's basis %s, want inbound", b)
	}
	l, err := e.leads.Lead(t.Context(), c.owner, *out.LeadID)
	if err != nil {
		t.Fatal(err)
	}
	if l.Consent == nil || l.Consent.Wording != "Send me the newsletter." || !l.Consent.GivenAt.Equal(given) || l.Consent.SourceURL != "https://example.net/form" {
		t.Errorf("consent %+v", l.Consent)
	}
	if l.Organisation == nil || l.Organisation.Name != "example.net" {
		t.Errorf("an organisation named by its domain only: %+v", l.Organisation)
	}
}

// A capture never weakens a relationship's basis and never touches one that is do_not_contact: cold is
// raised to inbound, referral stays referral; with consent, cold and inbound are raised to consent,
// existing_customer stays, and do_not_contact stays as it is (docs/SPEC.md R-3.9.4;
// docs/assumptions/inbound.md#a5).
func TestSubmitNeverWeakensTheBasis(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	_, actor := e.newToken(t, &c, c.line, false)
	for _, tt := range []struct {
		email   string
		basis   contact.Basis
		status  contact.Status
		consent bool
		want    contact.Basis
	}{
		{"cold@example.com", contact.BasisCold, contact.StatusProspect, false, contact.BasisInbound},
		{"referral@example.com", contact.BasisReferral, contact.StatusActive, false, contact.BasisReferral},
		{"dnc@example.com", contact.BasisCold, contact.StatusDoNotContact, false, contact.BasisCold},
		{"cold-consent@example.com", contact.BasisCold, contact.StatusProspect, true, contact.BasisConsent},
		{"inbound-consent@example.com", contact.BasisInbound, contact.StatusProspect, true, contact.BasisConsent},
		{"customer-consent@example.com", contact.BasisExistingCustomer, contact.StatusActive, true, contact.BasisExistingCustomer},
		{"dnc-consent@example.com", contact.BasisInbound, contact.StatusDoNotContact, true, contact.BasisInbound},
	} {
		p := mustRun[contact.PersonCreated](t, e, c.owner, "person.create", contact.CreatePersonInput{Name: tt.email, Emails: []string{tt.email}})
		mustRun[contact.Relationship](t, e, c.owner, "relationship.create", contact.CreateRelationshipInput{
			BusinessLineID: c.line, PersonID: &p.ID, ContactBasis: tt.basis, Status: tt.status,
		})
		in := capture.SubmitCaptureInput{BusinessLineID: c.line, Person: &capture.SubmitPerson{Email: tt.email}}
		if tt.consent {
			in.Consent = &capture.SubmitConsent{Wording: "Send me the newsletter."}
		}
		mustRun[capture.Captured](t, e, actor, capture.SubmitCommand, in)
		var basis, status string
		e.query(t, c.ws, "SELECT contact_basis, status FROM relationships WHERE person_id = $1", []any{p.ID}, &basis, &status)
		if contact.Basis(basis) != tt.want || contact.Status(status) != tt.status {
			t.Errorf("%s: %s %s, want %s %s", tt.email, basis, status, tt.want, tt.status)
		}
	}
	// Consent is the person's: the organisation's existing cold relationship is raised to inbound only.
	org := mustRun[contact.OrganisationCreated](t, e, c.owner, "organisation.create", contact.CreateOrganisationInput{Name: "Cold Ltd", Domains: []string{"cold.example"}})
	mustRun[contact.Relationship](t, e, c.owner, "relationship.create", contact.CreateRelationshipInput{
		BusinessLineID: c.line, OrganisationID: &org.ID, ContactBasis: contact.BasisCold, Status: contact.StatusProspect,
	})
	out := mustRun[capture.Captured](t, e, actor, capture.SubmitCommand, capture.SubmitCaptureInput{
		BusinessLineID: c.line, Person: &capture.SubmitPerson{Email: "new@cold.example"}, Organisation: &capture.SubmitOrganisation{Domain: "cold.example"},
		Consent: &capture.SubmitConsent{Wording: "Send me the newsletter."},
	})
	if *out.OrganisationID != org.ID {
		t.Fatalf("matched organisation %s, want %s", *out.OrganisationID, org.ID)
	}
	if b := e.basis(t, c.ws, c.line, "organisation_id", org.ID); b != contact.BasisInbound {
		t.Errorf("the organisation's basis %s, want inbound", b)
	}
	if b := e.basis(t, c.ws, c.line, "person_id", *out.PersonID); b != contact.BasisConsent {
		t.Errorf("the person's basis %s, want consent", b)
	}
}

// An agent may capture too, but never warms a contact: its new relationships are cold and existing ones
// are left as they are (docs/assumptions/crm-core.md, agents set only cold). It may not record consent:
// 403 forbidden, nothing written (assumed 2026-12-15, not confirmed; docs/assumptions/inbound.md; the
// capture below sent consent before that rule, and now sends none).
func TestSubmitByAnAgent(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	_, err := e.run(c.agent, capture.SubmitCommand, capture.SubmitCaptureInput{
		BusinessLineID: c.line, Person: &capture.SubmitPerson{Email: "agent-found@example.com"}, Consent: &capture.SubmitConsent{Wording: "Yes"},
	})
	wantError(t, err, capture.ErrAgentConsent)
	if n := e.count(t, c.ws, "SELECT count(*) FROM people"); n != 0 {
		t.Errorf("a refused capture wrote %d people", n)
	}
	out := mustRun[capture.Captured](t, e, c.agent, capture.SubmitCommand, capture.SubmitCaptureInput{
		BusinessLineID: c.line, Person: &capture.SubmitPerson{Email: "agent-found@example.com"},
	})
	if b := e.basis(t, c.ws, c.line, "person_id", *out.PersonID); b != contact.BasisCold {
		t.Errorf("an agent's capture gave %s, want cold", b)
	}
	l, err := e.leads.Lead(t.Context(), c.owner, *out.LeadID)
	if err != nil || l.Title != "agent-found@example.com" || l.Source != lead.SourceAPI {
		t.Errorf("lead %+v %v", l, err)
	}
	// An existing cold relationship stays cold, where a capture by anyone else raises it to inbound.
	p := mustRun[contact.PersonCreated](t, e, c.owner, "person.create", contact.CreatePersonInput{Name: "Known", Emails: []string{"known@example.com"}})
	mustRun[contact.Relationship](t, e, c.owner, "relationship.create", contact.CreateRelationshipInput{
		BusinessLineID: c.line, PersonID: &p.ID, ContactBasis: contact.BasisCold, Status: contact.StatusProspect,
	})
	mustRun[capture.Captured](t, e, c.agent, capture.SubmitCommand, capture.SubmitCaptureInput{BusinessLineID: c.line, Person: &capture.SubmitPerson{Email: "known@example.com"}})
	if b := e.basis(t, c.ws, c.line, "person_id", p.ID); b != contact.BasisCold {
		t.Errorf("an agent's capture changed an existing cold relationship to %s", b)
	}
}

// A second capture of a person who has an open lead in the line answers that lead, created false, with
// the attribution it brought as changes for the lead's timeline; once the lead is disqualified, the next
// capture opens a new one. A capture of an organisation alone finds its open lead the same way.
func TestSubmitFindsTheOpenLead(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	_, actor := e.newToken(t, &c, c.line, false)
	in := capture.SubmitCaptureInput{BusinessLineID: c.line, Person: &capture.SubmitPerson{Email: "cy@example.com", Name: "Cy"}}
	first := mustRun[capture.Captured](t, e, actor, capture.SubmitCommand, in)
	in.Attribution = &capture.SubmitAttribution{UTMSource: "ads"}
	second := mustRun[capture.Captured](t, e, actor, capture.SubmitCommand, in)
	if second.Created || *second.LeadID != *first.LeadID || *second.PersonID != *first.PersonID {
		t.Fatalf("second capture %+v, first %+v", second, first)
	}
	if len(second.Changes) != 1 || second.Changes[0].Field != "attribution" || second.Changes[0].From != nil {
		t.Errorf("changes %+v", second.Changes)
	}
	if n := e.count(t, c.ws, "SELECT count(*) FROM leads"); n != 1 {
		t.Errorf("%d leads, want 1", n)
	}
	var timeline int
	e.query(t, c.ws, "SELECT count(*) FROM events WHERE command = $1 AND entities @> $2::jsonb", []any{capture.SubmitCommand, `[{"type":"lead","id":"` + first.LeadID.String() + `"}]`}, &timeline)
	if timeline != 2 {
		t.Errorf("%d capture events name the lead, want 2", timeline)
	}
	// Consent brought to the open lead is a change from null, given now when the capture says no time
	// (docs/SPEC.md R-3.9.3: givenAt, else now).
	withConsent := in
	withConsent.Attribution, withConsent.Consent = nil, &capture.SubmitConsent{Wording: " Call me. ", SourceURL: "https://example.org/form"}
	before := time.Now()
	repeat := mustRun[capture.Captured](t, e, actor, capture.SubmitCommand, withConsent)
	if repeat.Created || len(repeat.Changes) != 1 || repeat.Changes[0].Field != "consent" || repeat.Changes[0].From != nil {
		t.Fatalf("the consent's changes %+v", repeat.Changes)
	}
	if got, _ := repeat.Changes[0].To.(lead.LeadConsent); got.Wording != "Call me." || got.SourceURL != "https://example.org/form" ||
		got.GivenAt == nil || got.GivenAt.Before(before.Add(-time.Second)) || got.GivenAt.After(time.Now().Add(time.Second)) {
		t.Errorf("the consent change %+v, want given now", repeat.Changes[0].To)
	}

	l, err := e.leads.Lead(t.Context(), c.owner, *first.LeadID)
	if err != nil {
		t.Fatal(err)
	}
	v := l.Version
	if _, err := e.layer.Run(t.Context(), c.owner, "lead.disqualify", lead.DisqualifyInput{LeadID: l.ID, Reason: lead.ReasonNoBudget}, command.Options{ExpectedVersion: &v}); err != nil {
		t.Fatal(err)
	}
	third := mustRun[capture.Captured](t, e, actor, capture.SubmitCommand, in)
	if !third.Created || *third.LeadID == *first.LeadID {
		t.Errorf("after disqualifying: %+v", third)
	}

	orgIn := capture.SubmitCaptureInput{BusinessLineID: c.line, Organisation: &capture.SubmitOrganisation{Name: "Solo", Domain: "solo.example"}}
	o1 := mustRun[capture.Captured](t, e, actor, capture.SubmitCommand, orgIn)
	o2 := mustRun[capture.Captured](t, e, actor, capture.SubmitCommand, orgIn)
	if !o1.Created || o2.Created || *o1.LeadID != *o2.LeadID || o1.PersonID != nil {
		t.Errorf("organisation captures %+v %+v", o1, o2)
	}
}

// The same Idempotency-Key with the same input answers the first result without running again: no
// second event, no second person or lead (docs/SPEC.md R-3.9.3).
func TestSubmitIsIdempotent(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	_, actor := e.newToken(t, &c, c.line, false)
	in := capture.SubmitCaptureInput{BusinessLineID: c.line, Person: &capture.SubmitPerson{Email: "di@example.com"}, Lead: &capture.SubmitLead{Title: "Demo request"}}
	opts := command.Options{IdempotencyKey: "form-submission-42"}
	first, err := e.run(actor, capture.SubmitCommand, in, opts)
	if err != nil {
		t.Fatal(err)
	}
	again, err := e.run(actor, capture.SubmitCommand, in, opts)
	if err != nil || !again.Replayed || again.EventID != first.EventID {
		t.Fatalf("replay %+v %v", again, err)
	}
	a, aerr := json.Marshal(first.Output)
	b, berr := json.Marshal(again.Output)
	if aerr != nil || berr != nil || !bytes.Equal(a, b) {
		t.Errorf("replayed %s, first %s (%v %v)", b, a, aerr, berr)
	}
	if n := e.count(t, c.ws, "SELECT count(*) FROM events WHERE command = $1", capture.SubmitCommand); n != 1 {
		t.Errorf("%d events", n)
	}
	in.Person.Email = "other@example.com"
	_, err = e.run(actor, capture.SubmitCommand, in, opts)
	wantError(t, err, command.ErrIdempotencyKeyReused)
}

// A capture opens a deal instead of a lead only with a token created with allowDeals
// (docs/assumptions/inbound.md#a4): the deal is in the pipeline and stage given, its person a
// participant; a token without it is forbidden and writes nothing. A pipeline must be of the line.
func TestSubmitOpensADeal(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	_, leadsOnly := e.newToken(t, &c, c.line, false)
	_, withDeals := e.newToken(t, &c, c.line, true)
	stage := c.pipeline.Stages[1].ID
	in := capture.SubmitCaptureInput{
		BusinessLineID: c.line, Person: &capture.SubmitPerson{Email: "ed@example.com", Name: "Ed"},
		Deal: &capture.SubmitDeal{PipelineID: c.pipeline.ID, StageID: &stage, Motion: deal.Motion{AmountMinor: ref(int64(120000))}},
		Tags: []string{"inbound"},
	}
	_, err := e.run(leadsOnly, capture.SubmitCommand, in)
	wantError(t, err, command.ErrForbidden)
	if n := e.count(t, c.ws, "SELECT count(*) FROM people"); n != 0 {
		t.Errorf("a refused capture wrote %d people", n)
	}
	out := mustRun[capture.Captured](t, e, withDeals, capture.SubmitCommand, in)
	if !out.Created || out.DealID == nil || out.LeadID != nil {
		t.Fatalf("captured %+v", out)
	}
	var title, stageID string
	var value int64
	e.query(t, c.ws, "SELECT title, stage_id::text, value_minor FROM deals WHERE id = $1", []any{*out.DealID}, &title, &stageID, &value)
	if title != "Ed" || stageID != stage.String() || value != 120000 {
		t.Errorf("deal %s %s %d", title, stageID, value)
	}
	if n := e.count(t, c.ws, "SELECT count(*) FROM deal_people WHERE deal_id = $1 AND person_id = $2", *out.DealID, *out.PersonID); n != 1 {
		t.Error("the person is no participant of the deal")
	}
	if b := e.basis(t, c.ws, c.line, "person_id", *out.PersonID); b != contact.BasisInbound {
		t.Errorf("basis %s", b)
	}

	in.Deal.PipelineID, in.Deal.StageID = c.otherPipes.ID, nil
	_, err = e.run(withDeals, capture.SubmitCommand, in)
	wantError(t, err, pipeline.ErrPipelineNotFound)
	_, err = e.run(c.owner, capture.SubmitCommand, in)
	wantError(t, err, capture.ErrPipelineOtherLine)
	_, err = e.run(c.owner, capture.SubmitCommand, capture.SubmitCaptureInput{
		BusinessLineID: c.line, Person: &capture.SubmitPerson{Email: "fi@example.com"}, Lead: &capture.SubmitLead{TargetPipelineID: &c.otherPipes.ID},
	})
	wantError(t, err, capture.ErrPipelineOtherLine)

	// A lead keeps the pipeline of the line it names as its target.
	kept := mustRun[capture.Captured](t, e, c.owner, capture.SubmitCommand, capture.SubmitCaptureInput{
		BusinessLineID: c.line, Person: &capture.SubmitPerson{Email: "jo@example.com"}, Lead: &capture.SubmitLead{TargetPipelineID: &c.pipeline.ID},
	})
	if l, lerr := e.leads.Lead(t.Context(), c.owner, *kept.LeadID); lerr != nil || l.TargetPipelineID == nil || *l.TargetPipelineID != c.pipeline.ID {
		t.Errorf("the lead's target pipeline %v (%v), want %s", l.TargetPipelineID, lerr, c.pipeline.ID)
	}
}

// The consent of a capture that opens a deal is answered as a change from null, given now when it says
// no time, so the event's timeline shows it: no lead keeps it (assumed 2026-12-15, not confirmed;
// docs/assumptions/inbound.md).
func TestSubmitADealWithConsent(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	before := time.Now()
	out := mustRun[capture.Captured](t, e, c.owner, capture.SubmitCommand, capture.SubmitCaptureInput{
		BusinessLineID: c.line, Person: &capture.SubmitPerson{Email: "ka@example.com"},
		Deal:    &capture.SubmitDeal{PipelineID: c.pipeline.ID},
		Consent: &capture.SubmitConsent{Wording: "Call me.", SourceURL: "https://example.org/demo"},
	})
	if out.DealID == nil || len(out.Changes) != 1 || out.Changes[0].Field != "consent" || out.Changes[0].From != nil {
		t.Fatalf("captured %+v", out)
	}
	if got, _ := out.Changes[0].To.(lead.LeadConsent); got.Wording != "Call me." || got.SourceURL != "https://example.org/demo" ||
		got.GivenAt == nil || got.GivenAt.Before(before.Add(-time.Second)) {
		t.Errorf("the consent change %+v", out.Changes[0].To)
	}
	if b := e.basis(t, c.ws, c.line, "person_id", *out.PersonID); b != contact.BasisConsent {
		t.Errorf("basis %s, want consent", b)
	}
}

// An archived line takes no new token and no capture (business_line_archived), and an archived pipeline
// is no deal's pipeline nor a lead's target (pipeline_archived; docs/SPEC.md R-3.9.1, R-3.9.3).
func TestSubmitRefusesWhatIsArchived(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	_, actor := e.newToken(t, &c, c.line, true)
	mustRun[pipeline.UpdatedPipeline](t, e, c.owner, "pipeline.archive", pipeline.ArchivePipelineInput{PipelineID: c.pipeline.ID})
	_, err := e.run(actor, capture.SubmitCommand, capture.SubmitCaptureInput{
		BusinessLineID: c.line, Person: &capture.SubmitPerson{Email: "la@example.com"}, Deal: &capture.SubmitDeal{PipelineID: c.pipeline.ID},
	})
	wantError(t, err, pipeline.ErrPipelineArchived)
	_, err = e.run(actor, capture.SubmitCommand, capture.SubmitCaptureInput{
		BusinessLineID: c.line, Person: &capture.SubmitPerson{Email: "la@example.com"}, Lead: &capture.SubmitLead{TargetPipelineID: &c.pipeline.ID},
	})
	wantError(t, err, pipeline.ErrPipelineArchived)

	if _, err = e.run(c.owner, "business_line.archive", workspace.BusinessLineInput{BusinessLineID: c.line}); err != nil {
		t.Fatal(err)
	}
	_, err = e.run(actor, capture.SubmitCommand, capture.SubmitCaptureInput{BusinessLineID: c.line, Person: &capture.SubmitPerson{Email: "la@example.com"}})
	wantError(t, err, pipeline.ErrBusinessLineArchived)
	_, err = e.run(c.owner, "capture_token.create", capture.CreateCaptureTokenInput{Name: "Form", BusinessLineID: c.line})
	wantError(t, err, pipeline.ErrBusinessLineArchived)
	if n := e.count(t, c.ws, "SELECT count(*) FROM people"); n != 0 {
		t.Errorf("refused captures wrote %d people", n)
	}
}

// A consent given more than 5 minutes ahead of the server's clock is invalid_input; one given any time
// before is kept as given (assumed 2026-12-15, not confirmed; docs/assumptions/inbound.md, as touch.log's
// occurredAt, #a30).
func TestSubmitConsentGivenAt(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	_, actor := e.newToken(t, &c, c.line, false)
	consent := func(at time.Time) capture.SubmitCaptureInput {
		return capture.SubmitCaptureInput{BusinessLineID: c.line, Person: &capture.SubmitPerson{Email: "ma@example.com"}, Consent: &capture.SubmitConsent{Wording: "Yes", GivenAt: &at}}
	}
	_, err := e.run(actor, capture.SubmitCommand, consent(time.Now().Add(6*time.Minute)))
	wantError(t, err, invalid)
	soon := time.Now().Add(4 * time.Minute).Truncate(time.Microsecond)
	out := mustRun[capture.Captured](t, e, actor, capture.SubmitCommand, consent(soon))
	if l, lerr := e.leads.Lead(t.Context(), c.owner, *out.LeadID); lerr != nil || l.Consent == nil || !l.Consent.GivenAt.Equal(soon) {
		t.Errorf("consent within the clock skew: %+v %v", l.Consent, lerr)
	}
	old := time.Date(2019, 5, 1, 0, 0, 0, 0, time.UTC)
	other := consent(old)
	other.Person.Email = "na@example.com"
	out = mustRun[capture.Captured](t, e, actor, capture.SubmitCommand, other)
	if l, lerr := e.leads.Lead(t.Context(), c.owner, *out.LeadID); lerr != nil || l.Consent == nil || !l.Consent.GivenAt.Equal(old) {
		t.Errorf("an old consent: %+v %v", l.Consent, lerr)
	}
}

// ownerEmail names a member with access to the line, who owns the lead and the new relationships; an
// address that is no member's is owner_not_member, a member without access to the line
// owner_no_line_access (docs/SPEC.md R-3.9.3).
func TestSubmitOwner(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	_, actor := e.newToken(t, &c, c.line, false)
	in := func(email, owner string) capture.SubmitCaptureInput {
		return capture.SubmitCaptureInput{BusinessLineID: c.line, Person: &capture.SubmitPerson{Email: email}, OwnerEmail: owner}
	}
	_, err := e.run(actor, capture.SubmitCommand, in("gu@example.com", "nobody@example.com"))
	wantError(t, err, contact.ErrOwnerNotMember)
	elsewhere := e.newMember(t, c.ws, command.RoleMember, c.other)
	_, err = e.run(actor, capture.SubmitCommand, in("gu@example.com", memberEmail(elsewhere)))
	wantError(t, err, contact.ErrOwnerNoLineAccess)

	out := mustRun[capture.Captured](t, e, actor, capture.SubmitCommand, in("gu@example.com", strings.ToUpper(memberEmail(c.member))))
	l, err := e.leads.Lead(t.Context(), c.owner, *out.LeadID)
	if err != nil || l.OwnerID == nil || *l.OwnerID != c.member.ID {
		t.Errorf("lead owner %v (%v), want %s", l.OwnerID, err, c.member.ID)
	}
	var owner *uuid.UUID
	e.query(t, c.ws, "SELECT owner_id FROM relationships WHERE person_id = $1", []any{*out.PersonID}, &owner)
	if owner == nil || *owner != c.member.ID {
		t.Errorf("relationship owner %v", owner)
	}
}

// The input's own rules (docs/SPEC.md R-3.9.3): a person or an organisation; the person's email unless
// there is an organisation; a lead or a deal, not both; no source ingest; bounded attribution.
func TestSubmitValidation(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	_, actor := e.newToken(t, &c, c.line, false)
	person := &capture.SubmitPerson{Email: "ha@example.com"}
	long := strings.Repeat("é", 1000)
	for name, in := range map[string]capture.SubmitCaptureInput{
		"nobody":                   {},
		"no email":                 {Person: &capture.SubmitPerson{Name: "Ha"}},
		"a bad email":              {Person: &capture.SubmitPerson{Email: "Ha <ha@example.com>"}},
		"lead and deal":            {Person: person, Lead: &capture.SubmitLead{}, Deal: &capture.SubmitDeal{PipelineID: c.pipeline.ID}},
		"source ingest":            {Person: person, Source: lead.SourceIngest},
		"an unknown source":        {Person: person, Source: "web"},
		"a bad domain":             {Organisation: &capture.SubmitOrganisation{Domain: "not a domain"}},
		"an empty org":             {Organisation: &capture.SubmitOrganisation{}},
		"a bad country":            {Person: &capture.SubmitPerson{Email: "ha@example.com", Country: "XX"}},
		"a bad owner":              {Person: person, OwnerEmail: "owner"},
		"a blank consent":          {Person: person, Consent: &capture.SubmitConsent{Wording: "  "}},
		"a control character":      {Person: &capture.SubmitPerson{Email: "ha@example.com", Name: "Ha\x07"}},
		"attribution > 4000 bytes": {Person: person, Attribution: &capture.SubmitAttribution{PageURL: long, Referrer: long, UTMSource: long[:200]}},
		"blank tags":               {Person: person, Tags: []string{" "}},
		"firstName of 101":         {Person: &capture.SubmitPerson{Email: "ha@example.com", FirstName: strings.Repeat("f", 101)}},
		"lastName of 101":          {Person: &capture.SubmitPerson{Email: "ha@example.com", LastName: strings.Repeat("l", 101)}},
		"name of 201":              {Person: &capture.SubmitPerson{Email: "ha@example.com", Name: strings.Repeat("n", 201)}},
		"title of 201":             {Person: &capture.SubmitPerson{Email: "ha@example.com", Title: strings.Repeat("t", 201)}},
		"phone of 51":              {Person: &capture.SubmitPerson{Email: "ha@example.com", Phone: strings.Repeat("1", 51)}},
		"utmSource of 201":         {Person: person, Attribution: &capture.SubmitAttribution{UTMSource: strings.Repeat("u", 201)}},
		"utmMedium of 201":         {Person: person, Attribution: &capture.SubmitAttribution{UTMMedium: strings.Repeat("u", 201)}},
		"utmCampaign of 201":       {Person: person, Attribution: &capture.SubmitAttribution{UTMCampaign: strings.Repeat("u", 201)}},
		"utmTerm of 201":           {Person: person, Attribution: &capture.SubmitAttribution{UTMTerm: strings.Repeat("u", 201)}},
		"utmContent of 201":        {Person: person, Attribution: &capture.SubmitAttribution{UTMContent: strings.Repeat("u", 201)}},
		"pageUrl of 1001":          {Person: person, Attribution: &capture.SubmitAttribution{PageURL: strings.Repeat("p", 1001)}},
		"referrer of 1001":         {Person: person, Attribution: &capture.SubmitAttribution{Referrer: strings.Repeat("r", 1001)}},
		"sourceUrl of 1001":        {Person: person, Consent: &capture.SubmitConsent{Wording: "Yes", SourceURL: strings.Repeat("s", 1001)}},
	} {
		in.BusinessLineID = c.line
		if _, err := e.run(actor, capture.SubmitCommand, in); err == nil || !strings.Contains(err.Error(), command.CodeInvalidInput) {
			t.Errorf("%s: %v, want invalid_input", name, err)
		}
	}
	if n := e.count(t, c.ws, "SELECT count(*) FROM events WHERE command = $1", capture.SubmitCommand); n != 0 {
		t.Errorf("refused captures wrote %d events", n)
	}
	// The largest attribution allowed is stored as it is: the database's own bound leaves room for how it
	// prints JSON.
	utm := strings.Repeat("u", 200)
	big := capture.SubmitAttribution{UTMSource: utm, UTMMedium: utm, UTMCampaign: utm, UTMTerm: utm, UTMContent: utm, PageURL: long}
	for n := 0; ; n++ {
		next := big
		next.Referrer = strings.Repeat("r", n)
		if raw, _ := json.Marshal(lead.LeadAttribution(next)); len(raw) > capture.MaxAttributionBytes {
			break
		}
		big = next
	}
	stored := mustRun[capture.Captured](t, e, actor, capture.SubmitCommand, capture.SubmitCaptureInput{BusinessLineID: c.line, Person: person, Attribution: &big})
	if l, err := e.leads.Lead(t.Context(), c.owner, *stored.LeadID); err != nil || l.Attribution.Referrer != big.Referrer {
		t.Errorf("the largest attribution: %v", err)
	}
	// Each field at its own limit is taken (docs/SPEC.md R-3.9.3, as the published schema says).
	mustRun[capture.Captured](t, e, actor, capture.SubmitCommand, capture.SubmitCaptureInput{
		BusinessLineID: c.line,
		Person: &capture.SubmitPerson{
			Email: "limits@example.com", Name: strings.Repeat("n", 200), FirstName: strings.Repeat("f", 100), LastName: strings.Repeat("l", 100),
			Title: strings.Repeat("t", 200), Phone: strings.Repeat("1", 50),
		},
		Attribution: &capture.SubmitAttribution{UTMSource: utm, UTMMedium: utm, UTMCampaign: utm, UTMTerm: utm, UTMContent: utm, PageURL: strings.Repeat("p", 1000)},
		Consent:     &capture.SubmitConsent{Wording: "Yes", SourceURL: strings.Repeat("s", 1000)},
	})
	// A person without an email address is captured with their organisation.
	out := mustRun[capture.Captured](t, e, actor, capture.SubmitCommand, capture.SubmitCaptureInput{
		BusinessLineID: c.line, Person: &capture.SubmitPerson{FirstName: "Ha"}, Organisation: &capture.SubmitOrganisation{Name: "Ha Ltd"},
	})
	if out.PersonID == nil || out.OrganisationID == nil {
		t.Errorf("captured %+v", out)
	}
}

// Captures of one new person at the same moment open one lead between them: the later finds the
// earlier's (docs/SPEC.md R-3.9.3).
func TestConcurrentSubmitsOpenOneLead(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	_, actor := e.newToken(t, &c, c.line, false)
	const n = 4
	outs := make(chan capture.Captured, n)
	errs := make(chan error, n)
	for range n {
		go func() {
			res, err := e.run(actor, capture.SubmitCommand, capture.SubmitCaptureInput{BusinessLineID: c.line, Person: &capture.SubmitPerson{Email: "same@example.com"}})
			if err != nil {
				errs <- err
				return
			}
			out, _ := res.Output.(capture.Captured)
			outs <- out
		}()
	}
	created := 0
	var leadID uuid.UUID
	for range n {
		select {
		case err := <-errs:
			t.Fatal(err)
		case out := <-outs:
			if out.Created {
				created++
			}
			if leadID != uuid.Nil && *out.LeadID != leadID {
				t.Errorf("two leads: %s and %s", leadID, *out.LeadID)
			}
			leadID = *out.LeadID
		}
	}
	if created != 1 || e.count(t, c.ws, "SELECT count(*) FROM leads") != 1 {
		t.Errorf("%d created", created)
	}
}

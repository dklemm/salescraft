package outreach_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	"pgregory.net/rapid"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/contact"
	"github.com/chaordic-io/crm/server/internal/deal"
	"github.com/chaordic-io/crm/server/internal/outreach"
	"github.com/chaordic-io/crm/server/internal/pipeline"
	"github.com/chaordic-io/crm/server/internal/proposal"
	"github.com/chaordic-io/crm/server/internal/prospect"
	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/store/db"
	"github.com/chaordic-io/crm/server/internal/testutil"
	"github.com/chaordic-io/crm/server/internal/workspace"
)

// newEnforcedEnv is an env whose layer is built as crmd's (app.NewLayer): the agents' autonomy
// policy in the check chain and the outreach rules' in-transaction check, its decisions counted
// through mp; with the outreach commands (touch.log, prospect_list.add_members, the drafts) and the
// proposals' commands.
func newEnforcedEnv(t *testing.T, mp *sdkmetric.MeterProvider) *env {
	t.Helper()
	d := testutil.NewDB(t)
	st := store.New(d.App)
	cmds := workspace.Commands()
	cmds = append(cmds, pipeline.Commands(deal.MoveStageDeals)...)
	cmds = append(cmds, contact.Commands()...)
	cmds = append(cmds, prospect.Commands()...)
	cmds = append(cmds, outreach.Commands()...)
	cmds = append(cmds, outreach.DraftCommands()...)
	cmds = append(cmds, proposal.Commands(nil)...)
	var enf *outreach.Enforcer
	if mp == nil {
		enf = outreach.NewEnforcer(nil)
	} else {
		enf = outreach.NewEnforcer(mp)
	}
	layer := command.NewLayer(st, command.MustRegistry(cmds...),
		command.WithChecks(command.PolicyChecks()...), command.WithTxChecks(enf.Check))
	return &env{store: st, layer: layer, reader: outreach.NewReader(st)}
}

// storedAgent is an agent of the cast's workspace stored (so its proposals can be approved), of every
// line, with the policy overrides.
func (e *env) storedAgent(t tb, c *cast, overrides map[string]command.Policy) *command.Actor {
	t.Helper()
	id := uuid.Must(uuid.NewV7())
	name := "Triage " + id.String()[24:]
	err := e.store.WithTenant(context.Background(), c.ws, func(q *db.Queries, _ pgx.Tx) error {
		if _, err := q.CreateAgent(context.Background(), db.CreateAgentParams{WorkspaceID: c.ws, ID: id, Name: name, AllLines: true, CreatedByKind: "system"}); err != nil {
			return err
		}
		for cmd, p := range overrides {
			if err := q.UpsertAgentPolicy(context.Background(), db.UpsertAgentPolicyParams{WorkspaceID: c.ws, AgentID: id, Command: cmd, Policy: string(p)}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("store the agent: %v", err)
	}
	return &command.Actor{
		Kind: command.ActorAgent, ID: id, Workspace: c.ws, Role: command.RoleMember, Lines: command.AllLines(),
		Policy: command.AgentPolicyFrom(name, overrides),
	}
}

// touch is touch.log of a cold email to the person by the line, with the override's reason ("": none).
func touch(line, person uuid.UUID, ch command.Channel, reason string) prospect.LogTouchInput {
	in := prospect.LogTouchInput{BusinessLineID: line, Channel: ch, PersonID: &person, Summary: "Sent the proposal"}
	if reason != "" {
		in.Override = &command.OutreachOverride{Reason: reason}
	}
	return in
}

// count is the number of rows the SQL counts in the cast's workspace.
func (e *env) count(t tb, c *cast, sql string, args ...any) int {
	t.Helper()
	var n int
	err := e.store.WithTenant(context.Background(), c.ws, func(_ *db.Queries, tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), sql, args...).Scan(&n)
	})
	if err != nil {
		t.Fatalf("count %q: %v", sql, err)
	}
	return n
}

// outreachDenied is the refusal's outreach, failing unless err is 403 outreach_denied.
func outreachDenied(t tb, err error) *command.OutreachDenied {
	t.Helper()
	ce, ok := errors.AsType[*command.Error](err)
	if !ok || ce.Code != command.CodeOutreachDenied || ce.Kind != command.KindForbidden || ce.Outreach == nil {
		t.Fatalf("got %v, want 403 outreach_denied with its outreach", err)
	}
	return ce.Outreach
}

// The golden refusal of §3.14 through a command (R-3.14.7): an agent's cold email to a DE person at a US
// organisation is refused with the rule's name and reason, the problem's fields filled, nothing written.
func TestAgentsColdEmailToDERefused(t *testing.T) {
	e := newEnforcedEnv(t, nil)
	c := e.newCast(t)
	de := e.person(t, c, "DE", "jonas@example.com")
	e.link(t, c, de, e.organisation(t, c, "US"))
	agent := e.storedAgent(t, c, nil)

	_, err := e.run(agent, "touch.log", touch(c.line, de, command.ChannelEmail, ""))
	got := outreachDenied(t, err)
	want := command.OutreachDenied{
		Rule: "DACH-cold-email", Rules: []string{"DACH-cold-email", "unverified-cold-email"},
		Reason: "denied: cold email to DE (rule DACH-cold-email)", Channel: command.ChannelEmail, Country: "DE",
		Overridable: true, BusinessLineID: c.line, PersonID: &de,
	}
	if got.Rule != want.Rule || !slices.Equal(got.Rules, want.Rules) || got.Reason != want.Reason || got.Channel != want.Channel ||
		got.Country != want.Country || got.Overridable != want.Overridable || got.BusinessLineID != want.BusinessLineID ||
		got.PersonID == nil || *got.PersonID != de || got.OrganisationID != nil {
		t.Errorf("outreach = %+v, want %+v", got, want)
	}
	if ce, _ := errors.AsType[*command.Error](err); ce.Detail != want.Reason {
		t.Errorf("detail = %q, want the rule's reason", ce.Detail)
	}
	if n := e.count(t, c, "SELECT count(*) FROM activities"); n != 0 {
		t.Errorf("%d activities written", n)
	}
	if n := e.count(t, c, "SELECT count(*) FROM events WHERE command = 'touch.log'"); n != 0 {
		t.Errorf("%d touch.log events written", n)
	}

	// The agent's override lifts nothing; a warm basis is allowed (R-3.14.1).
	_, err = e.run(agent, "touch.log", touch(c.line, de, command.ChannelEmail, "The prospect asked us to write"))
	outreachDenied(t, err)
	e.relate(t, c, c.line, de, false, contact.BasisInbound, contact.StatusProspect)
	mustRun[prospect.LoggedTouch](t, e, agent, "touch.log", touch(c.line, de, command.ChannelEmail, ""))
}

// The targets of an outreach command, for the properties: cold email to DE (overridable), a contact
// marked do-not-contact (not overridable), a workspace rule (overridable), and an allowed one.
type targets struct {
	dach, dnc, own, allowed uuid.UUID
}

func (e *env) newTargets(t *testing.T, c *cast) targets {
	t.Helper()
	tg := targets{
		dach: e.person(t, c, "DE", "jonas@example.de"), dnc: e.person(t, c, "FR", "marie@example.fr"),
		own: e.person(t, c, "SE", "sven@example.se"), allowed: e.person(t, c, "SE", "astrid@example.se"),
	}
	e.relate(t, c, c.line, tg.dnc, false, contact.BasisInbound, contact.StatusDoNotContact)
	e.relate(t, c, c.line, tg.own, false, contact.BasisReferral, contact.StatusActive)
	e.relate(t, c, c.line, tg.allowed, false, contact.BasisReferral, contact.StatusActive)
	mustRun[outreach.Rule](t, e, c.owner, "outreach.add_rule", outreach.AddRuleInput{
		Key: "no-referral-calls-SE", Countries: []string{"SE"}, Channels: []command.Channel{command.ChannelPhone},
		Bases: []contact.Basis{contact.BasisReferral},
	})
	return tg
}

// pick is a target and the channel the property reaches it on, and what the rules say.
type pick struct {
	person      uuid.UUID
	channel     command.Channel
	denied      bool
	overridable bool
	rule        string
}

func (tg *targets) draw(t *rapid.T) pick {
	return rapid.SampledFrom([]pick{
		{tg.dach, command.ChannelEmail, true, true, "DACH-cold-email"},
		{tg.dnc, rapid.SampledFrom(command.Channels).Draw(t, "dnc channel"), true, false, "do-not-contact"},
		{tg.own, command.ChannelPhone, true, true, "no-referral-calls-SE"},
		{tg.own, command.ChannelEmail, false, true, ""},
		{tg.allowed, command.ChannelLinkedIn, false, true, ""},
	}).Draw(t, "target")
}

// An agent is refused every outreach the rules deny, whatever its policy (auto, propose; deny refuses
// it before) and its override, and no proposal is made of it (§3.14 "Enforcement", R-3.14.4).
func TestAgentRefusedWhateverItsPolicy(t *testing.T) {
	e := newEnforcedEnv(t, nil)
	c := e.newCast(t)
	tg := e.newTargets(t, c)
	agents := map[command.Policy]*command.Actor{}
	for _, p := range command.Policies {
		agents[p] = e.storedAgent(t, c, map[string]command.Policy{"touch.log": p})
	}
	rapid.Check(t, func(rt *rapid.T) {
		p := tg.draw(rt)
		policy := rapid.SampledFrom(command.Policies).Draw(rt, "policy")
		reason := rapid.SampledFrom([]string{"", "They asked for it at the fair"}).Draw(rt, "override")
		before := e.count(rt, c, "SELECT count(*) FROM proposals") + e.count(rt, c, "SELECT count(*) FROM activities")
		res, err := e.run(agents[policy], "touch.log", touch(c.line, p.person, p.channel, reason))
		switch {
		case policy == command.PolicyDeny:
			wantCode(rt, err, "agent_policy_denied")
		case p.denied:
			if got := outreachDenied(rt, err); got.Rule != p.rule || got.Overridable != p.overridable {
				rt.Fatalf("refused by %s (overridable %v), want %s (%v)", got.Rule, got.Overridable, p.rule, p.overridable)
			}
			if after := e.count(rt, c, "SELECT count(*) FROM proposals") + e.count(rt, c, "SELECT count(*) FROM activities"); after != before {
				rt.Fatalf("a refused outreach wrote %d rows", after-before)
			}
		case err != nil:
			rt.Fatalf("an allowed outreach: %v", err)
		case res.Proposed != (policy == command.PolicyPropose):
			rt.Fatalf("policy %s: proposed %v", policy, res.Proposed)
		}
	})
}

// A person's override is accepted exactly when every denying rule is overridable (all people hold
// outreach_override, §2); then the command runs, and its event records the reason and the rules
// lifted. Without an override, or for do-not-contact, it is refused (R-3.14.4).
func TestPersonsOverride(t *testing.T) {
	e := newEnforcedEnv(t, nil)
	c := e.newCast(t)
	tg := e.newTargets(t, c)
	rapid.Check(t, func(rt *rapid.T) {
		p := tg.draw(rt)
		who := rapid.SampledFrom([]*command.Actor{c.owner, c.admin, c.member}).Draw(rt, "person")
		reason := rapid.SampledFrom([]string{"", "They asked for it at the fair"}).Draw(rt, "override")
		res, err := e.run(who, "touch.log", touch(c.line, p.person, p.channel, reason))
		switch {
		case !p.denied:
			if err != nil {
				rt.Fatalf("an allowed outreach: %v", err)
			}
			if n := e.count(rt, c, "SELECT count(*) FROM event_outreach_overrides WHERE event_id = $1", res.EventID); n != 0 {
				rt.Fatalf("an allowed outreach recorded an override")
			}
		case reason != "" && p.overridable:
			if err != nil {
				rt.Fatalf("an overridden outreach: %v", err)
			}
			var gotReason string
			var rules []string
			qerr := e.store.WithTenant(context.Background(), c.ws, func(_ *db.Queries, tx pgx.Tx) error {
				return tx.QueryRow(context.Background(), "SELECT reason, rules FROM event_outreach_overrides WHERE event_id = $1", res.EventID).Scan(&gotReason, &rules)
			})
			if qerr != nil || gotReason != reason || !slices.Contains(rules, p.rule) {
				rt.Fatalf("override recorded %q %v (%v), want %q with %s", gotReason, rules, qerr, reason, p.rule)
			}
		default:
			if got := outreachDenied(rt, err); got.Overridable != p.overridable || got.Rule != p.rule {
				rt.Fatalf("refused by %s (overridable %v), want %s (%v)", got.Rule, got.Overridable, p.rule, p.overridable)
			}
		}
	})
}

// An outreach command reaching several targets is refused as a whole when one is denied, naming it;
// none of them is added; one override covers them all (R-3.14.7, R-3.11.2).
func TestOneDeniedMemberRefusesTheAddition(t *testing.T) {
	e := newEnforcedEnv(t, nil)
	c := e.newCast(t)
	warm := e.person(t, c, "DE", "a@example.de")
	e.relate(t, c, c.line, warm, false, contact.BasisConsent, contact.StatusProspect)
	cold := e.person(t, c, "AT", "b@example.at")
	org := e.organisation(t, c, "FR")
	e.relate(t, c, c.line, org, true, contact.BasisExistingCustomer, contact.StatusCustomer)
	list := mustRun[prospect.ProspectList](t, e, c.owner, "prospect_list.create", prospect.CreateListInput{BusinessLineID: c.line, Name: "Q3", Channel: command.ChannelEmail})

	in := prospect.AddMembersInput{ListID: list.ID, BusinessLineID: c.line, Channel: command.ChannelEmail, PersonIDs: []uuid.UUID{warm, cold}, OrganisationIDs: []uuid.UUID{org}}
	_, err := e.run(c.member, "prospect_list.add_members", in)
	if got := outreachDenied(t, err); got.PersonID == nil || *got.PersonID != cold || got.Country != "AT" {
		t.Errorf("refusal names %+v, want the AT person", got)
	}
	if n := e.count(t, c, "SELECT count(*) FROM prospect_list_members"); n != 0 {
		t.Errorf("%d members added", n)
	}
	in.Override = &command.OutreachOverride{Reason: "Met at the Vienna fair, asked for the brochure"}
	mustRun[prospect.AddedProspectListMembers](t, e, c.member, "prospect_list.add_members", in)
	if n := e.count(t, c, "SELECT count(*) FROM prospect_list_members"); n != 3 {
		t.Errorf("%d members added with the override, want 3", n)
	}
}

// A deleted or unknown target is refused as the command itself would refuse it, before the rules
// decide; the check locks the target, so it stays live until the command commits (R-3.14.7).
func TestDeletedTargetsRefusedAsTheCommandWould(t *testing.T) {
	e := newEnforcedEnv(t, nil)
	c := e.newCast(t)
	p := e.person(t, c, "SE")
	mustRun[contact.UpdatedPerson](t, e, c.owner, "person.delete", contact.PersonInput{PersonID: p})
	_, err := e.run(c.owner, "touch.log", touch(c.line, p, command.ChannelEmail, ""))
	wantCode(t, err, "person_deleted")
	_, err = e.run(c.owner, "touch.log", touch(c.line, uuid.Must(uuid.NewV7()), command.ChannelEmail, ""))
	wantCode(t, err, "person_not_found")
}

// The check runs on the propose path (an agent is never handed a proposal bound to fail) and again at
// approval: a proposal the rules came to deny since cannot be approved, and stays pending (R-3.14.7).
func TestProposalsCheckedWhenProposedAndApproved(t *testing.T) {
	e := newEnforcedEnv(t, nil)
	c := e.newCast(t)
	agent := e.storedAgent(t, c, map[string]command.Policy{"touch.log": command.PolicyPropose})
	fr := e.person(t, c, "FR", "claire@example.fr")

	_, err := e.run(agent, "touch.log", touch(c.line, fr, command.ChannelEmail, ""))
	if got := outreachDenied(t, err); got.Rule != "unverified-cold-email" {
		t.Errorf("refused by %s, want unverified-cold-email", got.Rule)
	}
	if n := e.count(t, c, "SELECT count(*) FROM proposals"); n != 0 {
		t.Fatalf("%d proposals made of a denied outreach", n)
	}

	mustRun[outreach.VerifiedCountry](t, e, c.admin, "outreach.verify_country", outreach.VerifyCountryInput{Country: "FR", Note: "Checked the CNIL guidance"})
	res, err := e.run(agent, "touch.log", touch(c.line, fr, command.ChannelEmail, ""))
	if err != nil || !res.Proposed {
		t.Fatalf("propose an allowed touch: %+v, %v", res, err)
	}
	p, _ := res.Output.(command.Proposal)
	mustRun[outreach.VerifiedCountry](t, e, c.admin, "outreach.unverify_country", outreach.CountryInput{Country: "FR"})

	_, err = e.run(c.owner, "proposal.approve", proposal.ApproveInput{ProposalID: p.ID})
	outreachDenied(t, err)
	if n := e.count(t, c, "SELECT count(*) FROM activities"); n != 0 {
		t.Errorf("%d activities written by a refused approval", n)
	}
	if n := e.count(t, c, "SELECT count(*) FROM proposals WHERE status = 'pending'"); n != 1 {
		t.Errorf("the proposal is no longer pending")
	}
}

// Every decision is counted in crm_outreach_decisions_total by rule, outcome and actor kind (R-3.14.7).
func TestDecisionsCounted(t *testing.T) {
	reader := sdkmetric.NewManualReader()
	mp := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
	t.Cleanup(func() { _ = mp.Shutdown(context.Background()) })
	e := newEnforcedEnv(t, mp)
	c := e.newCast(t)
	de := e.person(t, c, "DE")
	agent := e.storedAgent(t, c, nil)

	_, err := e.run(agent, "touch.log", touch(c.line, de, command.ChannelEmail, ""))
	outreachDenied(t, err)
	mustRun[prospect.LoggedTouch](t, e, c.owner, "touch.log", touch(c.line, de, command.ChannelEmail, "Asked for it at the fair"))
	mustRun[prospect.LoggedTouch](t, e, c.owner, "touch.log", touch(c.line, de, command.ChannelPhone, ""))

	var rm metricdata.ResourceMetrics
	if err := reader.Collect(context.Background(), &rm); err != nil {
		t.Fatal(err)
	}
	got := map[string]int64{}
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			if m.Name != "crm_outreach_decisions_total" {
				continue
			}
			sum, _ := m.Data.(metricdata.Sum[int64])
			for _, dp := range sum.DataPoints {
				rule, _ := dp.Attributes.Value("rule")
				outcome, _ := dp.Attributes.Value("outcome")
				kind, _ := dp.Attributes.Value("actor_kind")
				got[rule.AsString()+"/"+outcome.AsString()+"/"+kind.AsString()] += dp.Value
			}
		}
	}
	want := map[string]int64{
		"DACH-cold-email/denied/agent": 1, "unverified-cold-email/denied/agent": 1,
		"DACH-cold-email/overridden/user": 1, "unverified-cold-email/overridden/user": 1,
		"none/allowed/user": 1,
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %d, want %d (all: %v)", k, got[k], v, got)
		}
	}
}

// Every outreach command command.OutreachCommands names is one of prospect's or the drafts', so a
// registry refuses each without its outreach targets (docs/SPEC.md §3.14).
func TestOutreachCommandsAreRegistered(t *testing.T) {
	names := map[string]bool{}
	for _, c := range append(prospect.Commands(), outreach.DraftCommands()...) {
		names[c.Info().Name] = true
	}
	for _, name := range command.OutreachCommands {
		if !names[name] {
			t.Errorf("outreach command %s is neither prospect's nor the drafts'", name)
		}
	}
	if _, err := command.NewRegistry(outreach.DraftCommands()...); err != nil {
		t.Fatalf("registry: %v", err)
	}
}

// What a person's or organisation's page and a list's members show (R-3.14.5): per line the reader may
// work in, in use, every channel; per member, the list's channel. A deleted subject has none.
func TestEligibilityShownBeforeActing(t *testing.T) {
	e := newEnforcedEnv(t, nil)
	c := e.newCast(t)
	de := e.person(t, c, "DE")
	e.relate(t, c, c.other, de, false, contact.BasisInbound, contact.StatusProspect)
	org := e.organisation(t, c, "SE")
	gone := e.person(t, c, "SE")
	mustRun[contact.UpdatedPerson](t, e, c.owner, "person.delete", contact.PersonInput{PersonID: gone})
	ctx := context.Background()

	lines, err := e.reader.InLines(ctx, c.owner, outreach.Subject{Person: &de})
	if err != nil || len(lines) != 2 {
		t.Fatalf("lines = %+v, %v", lines, err)
	}
	byLine := map[uuid.UUID]outreach.Eligibility{lines[0].BusinessLineID: lines[0], lines[1].BusinessLineID: lines[1]}
	if email := byLine[c.line].Channels[0]; email.Outcome != "denied" || email.Denials[0].Rule != "DACH-cold-email" {
		t.Errorf("cold email from the first line = %+v", email)
	}
	if email := byLine[c.other].Channels[0]; email.Outcome != "allowed" {
		t.Errorf("inbound email from the other line = %+v", email)
	}
	if mine, _ := e.reader.InLines(ctx, c.member, outreach.Subject{Person: &de}); len(mine) != 1 || mine[0].BusinessLineID != c.line {
		t.Errorf("a member of the first line sees %+v", mine)
	}
	if none, gerr := e.reader.InLines(ctx, c.owner, outreach.Subject{Person: &gone}); gerr != nil || none != nil {
		t.Errorf("a deleted person's eligibility = %+v, %v", none, gerr)
	}

	on, err := e.reader.OnChannel(ctx, c.owner, c.line, command.ChannelPhone,
		[]outreach.Subject{{Person: &de}, {Organisation: &org}, {Person: &gone}})
	if err != nil || len(on) != 3 || on[0] == nil || on[0].Outcome != "allowed" || on[0].Channel != command.ChannelPhone ||
		on[1] == nil || on[1].Outcome != "allowed" || on[2] != nil {
		t.Errorf("on the phone = %+v, %v", on, err)
	}
	_, err = e.reader.OnChannel(ctx, c.member, c.other, command.ChannelEmail, []outreach.Subject{{Person: &de}})
	wantCode(t, err, "business_line_forbidden")
}

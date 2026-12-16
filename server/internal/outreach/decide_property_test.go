package outreach_test

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"pgregory.net/rapid"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/contact"
	"github.com/chaordic-io/crm/server/internal/outreach"
	"github.com/chaordic-io/crm/server/internal/store/db"
	"github.com/chaordic-io/crm/server/internal/testutil"
)

// The properties of outreach_decide (docs/SPEC.md R-3.14.3; docs/proposals/agents.md §5), run on real
// Postgres: the one function the command check, the eligibility query and the analysis views share.

// pool are the countries the properties draw from: the DACH ones, some others, and one no rule names.
var pool = []string{"DE", "AT", "CH", "FR", "US", "GB", "SE", "JP"}

// wsRule is a workspace rule as the properties draw it: nil lists are "every".
type wsRule struct {
	key       string
	countries []string
	channels  []string
	bases     []string
}

// world is what outreach_decide reads of a workspace besides its arguments.
type world struct {
	verified []string
	rules    []wsRule
}

// subset draws a subset of from, nil or empty as allowed.
func subset[T any](t *rapid.T, from []T, label string) []T {
	return rapid.SliceOfDistinct(rapid.SampledFrom(from), func(v T) string { return fmt.Sprint(v) }).Draw(t, label)
}

func drawWorld(t *rapid.T) world {
	w := world{verified: subset(t, pool, "verified")}
	n := rapid.IntRange(0, 3).Draw(t, "rules")
	for i := range n {
		r := wsRule{key: fmt.Sprintf("ws-rule-%d", i)}
		if rapid.Bool().Draw(t, "rule has countries") {
			r.countries = rapid.SliceOfNDistinct(rapid.SampledFrom(pool), 1, 3, rapid.ID[string]).Draw(t, "rule countries")
		}
		if rapid.Bool().Draw(t, "rule has channels") {
			r.channels = channelNames(rapid.SliceOfNDistinct(rapid.SampledFrom(command.Channels), 1, 4, rapid.ID[command.Channel]).Draw(t, "rule channels"))
		}
		if rapid.Bool().Draw(t, "rule has bases") {
			r.bases = basisNames(rapid.SliceOfNDistinct(rapid.SampledFrom(contact.Bases), 1, 5, rapid.ID[contact.Basis]).Draw(t, "rule bases"))
		}
		w.rules = append(w.rules, r)
	}
	return w
}

func channelNames(cs []command.Channel) []string {
	out := make([]string, len(cs))
	for i, c := range cs {
		out[i] = string(c)
	}
	return out
}

func basisNames(bs []contact.Basis) []string {
	out := make([]string, len(bs))
	for i, b := range bs {
		out[i] = string(b)
	}
	return out
}

// newWorld makes a workspace holding the world: its verified countries, and its rules in the order given.
func (e *env) newWorld(t *testing.T, rt *rapid.T, w world) uuid.UUID {
	t.Helper()
	ws := testutil.NewWorkspace(t, e.store)
	ctx := context.Background()
	err := e.store.WithTenant(ctx, ws, func(q *db.Queries, _ pgx.Tx) error {
		for _, c := range w.verified {
			if _, err := q.InsertOutreachVerifiedCountry(ctx, db.InsertOutreachVerifiedCountryParams{
				WorkspaceID: ws, ID: uuid.Must(uuid.NewV7()), Country: c, Note: "Checked", VerifiedByKind: "system",
			}); err != nil {
				return err
			}
		}
		for _, r := range w.rules {
			if _, err := q.InsertOutreachWorkspaceRule(ctx, db.InsertOutreachWorkspaceRuleParams{
				WorkspaceID: ws, ID: uuid.Must(uuid.NewV7()), Key: r.key, Countries: r.countries, Channels: r.channels, Bases: r.bases,
				CreatedByKind: "system",
			}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		rt.Fatalf("make the world: %v", err)
	}
	return ws
}

// call is one question to outreach_decide.
type call struct {
	countries []string
	channel   command.Channel
	basis     contact.Basis
	status    contact.Status
}

func drawCall(t *rapid.T) call {
	return call{
		countries: rapid.SliceOfN(rapid.SampledFrom(pool), 0, 4).Draw(t, "countries"),
		channel:   rapid.SampledFrom(command.Channels).Draw(t, "channel"),
		basis:     rapid.SampledFrom(contact.Bases).Draw(t, "basis"),
		status:    rapid.SampledFrom(contact.Statuses).Draw(t, "status"),
	}
}

// decide asks outreach_decide in the workspace.
func (e *env) decide(rt *rapid.T, ws uuid.UUID, c call) outreach.Decision {
	facts := outreach.Facts{Countries: c.countries, Standings: []outreach.Standing{{Basis: c.basis, Status: c.status}}}
	var d outreach.Decision
	err := e.store.WithTenant(context.Background(), ws, func(q *db.Queries, _ pgx.Tx) error {
		var err error
		d, err = outreach.Decide(context.Background(), q, &facts, c.channel)
		return err
	})
	if err != nil {
		rt.Fatalf("decide %+v: %v", c, err)
	}
	return d
}

// pair is a denial as the properties compare them: the rule and the country it denied.
type pair struct{ rule, country string }

func pairs(d *outreach.Decision) []pair {
	out := make([]pair, len(d.Denials))
	for i, x := range d.Denials {
		out[i] = pair{x.Rule, x.Country}
	}
	return out
}

func sortedPairs(ps []pair) []pair {
	out := slices.Clone(ps)
	slices.SortFunc(out, func(a, b pair) int { return cmp.Or(cmp.Compare(a.rule, b.rule), cmp.Compare(a.country, b.country)) })
	return out
}

// model is the seeded rule set and the world's rules as docs/SPEC.md §3.14 and migration 25 state them,
// written out independently of the SQL: the denials, in the documented order.
func model(w world, c call) []pair {
	cands := slices.Clone(c.countries)
	slices.Sort(cands)
	cands = slices.Compact(cands)
	unknown := len(cands) == 0
	if unknown {
		cands = []string{""}
	}
	var out []pair
	if c.status == contact.StatusDoNotContact {
		out = append(out, pair{"do-not-contact", ""})
	}
	if c.channel == command.ChannelEmail && c.basis == contact.BasisCold {
		for _, x := range cands {
			if slices.Contains([]string{"AT", "CH", "DE"}, x) {
				out = append(out, pair{"DACH-cold-email", x})
			}
		}
		for _, x := range cands {
			if x == "" || !slices.Contains(w.verified, x) {
				out = append(out, pair{"unverified-cold-email", x})
			}
		}
	}
	rules := slices.Clone(w.rules)
	slices.SortFunc(rules, func(a, b wsRule) int { return strings.Compare(strings.ToLower(a.key), strings.ToLower(b.key)) })
	for _, r := range rules {
		if (r.channels != nil && !slices.Contains(r.channels, string(c.channel))) || (r.bases != nil && !slices.Contains(r.bases, string(c.basis))) {
			continue
		}
		if r.countries == nil {
			out = append(out, pair{r.key, ""})
			continue
		}
		for _, x := range cands {
			if slices.Contains(r.countries, x) {
				out = append(out, pair{r.key, x})
			}
		}
	}
	return out
}

// outreach_decide denies exactly what the rules as written deny, in the documented order; only
// do-not-contact is not overridable, and only the unverified rule is not permanent.
func TestDecideFollowsTheRules(t *testing.T) {
	e := newEnv(t)
	rapid.Check(t, func(rt *rapid.T) {
		w := drawWorld(rt)
		ws := e.newWorld(t, rt, w)
		c := drawCall(rt)
		d := e.decide(rt, ws, c)
		if got, want := pairs(&d), model(w, c); !slices.Equal(got, want) {
			rt.Fatalf("denials %v, want %v", got, want)
		}
		for _, x := range d.Denials {
			if x.Overridable != (x.Rule != "do-not-contact") || x.Permanent != (x.Rule != "unverified-cold-email") {
				rt.Fatalf("%s: overridable %v, permanent %v", x.Rule, x.Overridable, x.Permanent)
			}
			if !strings.HasPrefix(x.Reason, "denied: ") || !strings.HasSuffix(x.Reason, "(rule "+x.Rule+")") {
				rt.Fatalf("reason %q does not name the rule %s", x.Reason, x.Rule)
			}
		}
	})
}

// do-not-contact denies always: any jurisdiction, channel, basis, verified countries and workspace
// rules; and no one may override it.
func TestDoNotContactAlwaysDenies(t *testing.T) {
	e := newEnv(t)
	rapid.Check(t, func(rt *rapid.T) {
		ws := e.newWorld(t, rt, drawWorld(rt))
		c := drawCall(rt)
		c.status = contact.StatusDoNotContact
		d := e.decide(rt, ws, c)
		if d.Allowed() || !slices.Contains(d.Rules(), "do-not-contact") || d.Overridable() {
			rt.Fatalf("do_not_contact: rules %v, overridable %v", d.Rules(), d.Overridable())
		}
	})
}

// The stricter rule wins and is monotone: adding a jurisdiction candidate to known ones never lifts a
// denial.
func TestMoreCandidatesNeverAllowMore(t *testing.T) {
	e := newEnv(t)
	rapid.Check(t, func(rt *rapid.T) {
		ws := e.newWorld(t, rt, drawWorld(rt))
		c := drawCall(rt)
		c.countries = rapid.SliceOfN(rapid.SampledFrom(pool), 1, 3).Draw(rt, "known countries")
		before := e.decide(rt, ws, c)
		more := c
		more.countries = append(slices.Clone(c.countries), rapid.SampledFrom(pool).Draw(rt, "another"))
		after := e.decide(rt, ws, more)
		for _, p := range pairs(&before) {
			if !slices.Contains(pairs(&after), p) {
				rt.Fatalf("adding %v lifted %v: before %v, after %v", more.countries, p, pairs(&before), pairs(&after))
			}
		}
	})
}

// Verifying a country lifts only the unverified rule, for that country: never a permanent rule, and
// nothing new is denied.
func TestVerifyingLiftsOnlyTheUnverifiedRule(t *testing.T) {
	e := newEnv(t)
	rapid.Check(t, func(rt *rapid.T) {
		w := drawWorld(rt)
		x := rapid.SampledFrom(pool).Draw(rt, "verify")
		w.verified = slices.DeleteFunc(w.verified, func(v string) bool { return v == x })
		c := drawCall(rt)
		before := e.decide(rt, e.newWorld(t, rt, w), c)
		w.verified = append(w.verified, x)
		after := e.decide(rt, e.newWorld(t, rt, w), c)
		for _, p := range pairs(&after) {
			if !slices.Contains(pairs(&before), p) {
				rt.Fatalf("verifying %s denied %v", x, p)
			}
		}
		for _, p := range pairs(&before) {
			if !slices.Contains(pairs(&after), p) && p != (pair{"unverified-cold-email", x}) {
				rt.Fatalf("verifying %s lifted %v", x, p)
			}
		}
	})
}

// Under the seeded rule set alone, warm contact is allowed on every channel, to every jurisdiction,
// unless the relationship is do-not-contact; and so is every channel but email (docs/assumptions/agents.md#a4).
func TestSeededSetAllowsWarmContactAndOtherChannels(t *testing.T) {
	e := newEnv(t)
	rapid.Check(t, func(rt *rapid.T) {
		w := world{verified: subset(rt, pool, "verified")}
		ws := e.newWorld(t, rt, w)
		c := drawCall(rt)
		c.status = rapid.SampledFrom(slices.DeleteFunc(slices.Clone(contact.Statuses), func(s contact.Status) bool { return s == contact.StatusDoNotContact })).Draw(rt, "status")
		if rapid.Bool().Draw(rt, "warm") {
			c.basis = rapid.SampledFrom(contact.Bases[1:]).Draw(rt, "warm basis")
		} else {
			c.channel = rapid.SampledFrom(command.Channels[1:]).Draw(rt, "not email")
		}
		if d := e.decide(rt, ws, c); !d.Allowed() {
			rt.Fatalf("%+v denied: %v", c, pairs(&d))
		}
	})
}

// The order of the candidates (and repeats among them) and the order the workspace's rules were added
// in change nothing.
func TestDecisionIgnoresOrder(t *testing.T) {
	e := newEnv(t)
	rapid.Check(t, func(rt *rapid.T) {
		w := drawWorld(rt)
		c := drawCall(rt)
		first := e.decide(rt, e.newWorld(t, rt, w), c)

		shuffled := w
		shuffled.rules = rapid.Permutation(w.rules).Draw(rt, "rule order")
		shuffled.verified = rapid.Permutation(w.verified).Draw(rt, "verified order")
		again := c
		again.countries = rapid.Permutation(append(slices.Clone(c.countries), c.countries...)).Draw(rt, "candidate order")
		second := e.decide(rt, e.newWorld(t, rt, shuffled), again)
		if !slices.Equal(pairs(&first), pairs(&second)) {
			rt.Fatalf("order changed the decision: %v, then %v", pairs(&first), pairs(&second))
		}
		if !slices.Equal(sortedPairs(pairs(&first)), sortedPairs(model(w, c))) {
			rt.Fatalf("denials %v, want %v", pairs(&first), model(w, c))
		}
	})
}

// drawDenials are one or more denials, each overridable or not.
func drawDenials(t *rapid.T) []outreach.Denial {
	n := rapid.IntRange(1, 3).Draw(t, "denials")
	out := make([]outreach.Denial, n)
	for i := range out {
		out[i] = outreach.Denial{Rule: fmt.Sprintf("rule-%d", i), Overridable: rapid.Bool().Draw(t, "overridable")}
	}
	return out
}

// An agent is refused every denial, whatever its policy and whether it sends an override (R-3.14.4).
func TestAgentsAreAlwaysRefused(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		d := outreach.Decision{Channel: command.ChannelEmail, Denials: drawDenials(rt)}
		overrides := map[string]command.Policy{}
		for _, name := range []string{"touch.log", "prospect_list.add_members", "activity.create"} {
			if p := rapid.SampledFrom(append([]command.Policy{""}, command.Policies...)).Draw(rt, "policy "+name); p != "" {
				overrides[name] = p
			}
		}
		agent := &command.Actor{
			Kind: command.ActorAgent, ID: uuid.Must(uuid.NewV7()), Role: rapid.SampledFrom([]command.Role{command.RoleMember, command.RoleAdmin, command.RoleOwner}).Draw(rt, "role"),
			Policy: &command.AgentPolicy{Agent: "Triage", Overrides: overrides},
		}
		if got := d.Outcome(agent, rapid.Bool().Draw(rt, "override")); got != outreach.OutcomeDenied {
			rt.Fatalf("an agent's outreach the rules deny: %s", got)
		}
		allowed := outreach.Decision{Channel: command.ChannelEmail}
		if got := allowed.Outcome(agent, false); got != outreach.OutcomeAllowed {
			rt.Fatalf("an agent's outreach no rule denies: %s", got)
		}
	})
}

// A person's override is accepted exactly when every denying rule is overridable and they hold the
// permission outreach_override; crmd itself and integrations never override.
func TestOverrideAcceptedExactlyWhenAllowed(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		d := outreach.Decision{Channel: command.ChannelEmail, Denials: drawDenials(rt)}
		kind := rapid.SampledFrom([]command.ActorKind{command.ActorUser, command.ActorSystem, command.ActorIntegration}).Draw(rt, "kind")
		actor := &command.Actor{Kind: kind, ID: uuid.Must(uuid.NewV7()), Role: rapid.SampledFrom([]command.Role{command.RoleOwner, command.RoleAdmin, command.RoleMember, "guest"}).Draw(rt, "role")}
		override := rapid.Bool().Draw(rt, "override")
		want := outreach.OutcomeDenied
		if override && kind == command.ActorUser && command.Allowed(actor, command.PermOutreachOverride) &&
			!slices.ContainsFunc(d.Denials, func(x outreach.Denial) bool { return !x.Overridable }) {
			want = outreach.OutcomeOverridden
		}
		if got := d.Outcome(actor, override); got != want {
			rt.Fatalf("%s %s, override %v, denials %+v: %s, want %s", kind, actor.Role, override, d.Denials, got, want)
		}
	})
}

// tldHints are the email domains the facts property draws from, and the countries they hint at.
var tldHints = map[string]string{"firma.de": "DE", "beispiel.ch": "CH", "societe.fr": "FR", "example.co.uk": "GB", "example.com": "", "startup.io": ""}

// The TLD of an email address is the hint only when no country is known: the person's and their
// organisations' countries come first; without any, the hints; without those, unknown.
func TestTLDHintOnlyWhenNoCountryIsKnown(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	domains := make([]string, 0, len(tldHints))
	for d := range tldHints {
		domains = append(domains, d)
	}
	slices.Sort(domains)
	withNone := append([]string{""}, pool...)
	rapid.Check(t, func(rt *rapid.T) {
		own := rapid.SampledFrom(withNone).Draw(rt, "own country")
		orgs := rapid.SliceOfN(rapid.SampledFrom(withNone), 0, 2).Draw(rt, "organisations' countries")
		picked := rapid.SliceOfNDistinct(rapid.SampledFrom(domains), 0, 3, rapid.ID[string]).Draw(rt, "email domains")
		emails := make([]string, len(picked))
		for i, d := range picked {
			emails[i] = fmt.Sprintf("p%s@%s", strings.ReplaceAll(uuid.NewString(), "-", ""), d)
		}
		p := e.person(rt, c, own, emails...)
		for _, oc := range orgs {
			e.link(rt, c, p, e.organisation(rt, c, oc))
		}
		var known, hinted []string
		for _, k := range append([]string{own}, orgs...) {
			if k != "" {
				known = append(known, k)
			}
		}
		for _, d := range picked {
			if h := tldHints[d]; h != "" {
				hinted = append(hinted, h)
			}
		}
		want, source := known, outreach.SourceRecord
		switch {
		case len(known) > 0:
		case len(hinted) > 0:
			want, source = hinted, outreach.SourceDomain
		default:
			want, source = []string{}, outreach.SourceUnknown
		}
		slices.Sort(want)
		want = slices.Compact(want)
		d := e.check(rt, c, toPerson(c.line, p, command.ChannelEmail))
		if !slices.Equal(d.Facts.Countries, want) || d.Facts.Source != source {
			rt.Fatalf("own %q, organisations %v, emails %v: candidates %v from %s, want %v from %s",
				own, orgs, emails, d.Facts.Countries, d.Facts.Source, want, source)
		}
	})
}

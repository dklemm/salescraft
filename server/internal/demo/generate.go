package demo

import (
	"cmp"
	"fmt"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/chaordic-io/crm/server/internal/contact"
	"github.com/chaordic-io/crm/server/internal/customfield"
	"github.com/chaordic-io/crm/server/internal/deal"
	"github.com/chaordic-io/crm/server/internal/money"
	"github.com/chaordic-io/crm/server/internal/pipeline"
	"github.com/chaordic-io/crm/server/internal/workspace"
)

// The demo's size (docs/SPEC.md §4.6, "Demo data").
const (
	numOrganisations = 40
	peoplePerOrg     = 2
	independents     = 10 // people without an organisation
	stagesPerLine    = 5  // every template has five stages
	// contactActivities are planned for people, outside any deal.
	contactActivities = 8
)

// Days, counted from today (0); every step is on a day before today.
const (
	setupDay   = -119 // the lines, products and fields (a day 120 days back may have begun more than 120 days ago)
	firstOrg   = -118 // organisations from here, two a day
	firstDeal  = -95  // deals from here, after every contact exists
	freshTouch = -5   // an open deal that is not rotting was touched on one of the last five days
	staleTouch = -25  // a rotting one not since this day (every stage rots within 21 days)
)

// lineSpec is a demo line: its settings and how its deals end.
type lineSpec struct {
	name     string
	colour   workspace.Colour
	currency money.Code
	template pipeline.Template
	products []string
	// The deals: how many, won, lost, rotting (open, untouched for weeks) and open without a next
	// activity. The rest are open, touched in the last days, with a next activity.
	deals, won, lost, rotting, noNext int
	// dealField and relField are the line's custom fields: a deal select and a relationship field.
	dealField, relField FieldOp
}

func lineSpecs() []lineSpec {
	return []lineSpec{
		{
			name: "Consulting", colour: "indigo", currency: "EUR", template: pipeline.TemplateConsulting,
			deals: 20, won: 4, lost: 3, rotting: 3, noNext: 2,
			dealField: FieldOp{
				Entity: customfield.EntityDeal, Key: "engagement_type", Label: "Engagement type", Type: customfield.TypeSingleSelect,
				Options: []customfield.Option{{Key: "strategy", Label: "Strategy"}, {Key: "implementation", Label: "Implementation"}, {Key: "training", Label: "Training"}},
			},
			relField: FieldOp{Entity: customfield.EntityRelationship, Key: "referral_source", Label: "Referral source", Type: customfield.TypeText},
		},
		{
			name: "Software", colour: "teal", currency: "USD", template: pipeline.TemplateSaaSSales,
			products: []string{"Analytics Suite", "Team Workspace"},
			deals:    18, won: 3, lost: 3, rotting: 2, noNext: 2,
			dealField: FieldOp{
				Entity: customfield.EntityDeal, Key: "deployment", Label: "Deployment", Type: customfield.TypeSingleSelect,
				Options: []customfield.Option{{Key: "cloud", Label: "Cloud"}, {Key: "self_hosted", Label: "Self-hosted"}},
			},
			relField: FieldOp{Entity: customfield.EntityRelationship, Key: "nps_score", Label: "NPS score", Type: customfield.TypeNumber},
		},
		{
			name: "Partnerships", colour: "amber", currency: "GBP", template: pipeline.TemplateGeneric,
			deals: 12, won: 2, lost: 1, rotting: 2, noNext: 1,
			dealField: FieldOp{
				Entity: customfield.EntityDeal, Key: "partner_tier", Label: "Partner tier", Type: customfield.TypeSingleSelect,
				Options: []customfield.Option{{Key: "bronze", Label: "Bronze"}, {Key: "silver", Label: "Silver"}, {Key: "gold", Label: "Gold"}},
			},
			relField: FieldOp{Entity: customfield.EntityRelationship, Key: "region_covered", Label: "Region covered", Type: customfield.TypeText},
		},
	}
}

// outcome is how a deal ends up.
type outcome int

const (
	openFresh outcome = iota
	openNoNext
	rotting
	won
	lost
)

// org and person are what the generator remembers of a contact it planned.
type org struct {
	name, short, domain string
	country             country
	lines               []int
	people              []int
}

type person struct {
	given string
	org   int
}

// gen makes a plan. Everything random comes from rng, seeded by the plan's seed, so a seed always
// gives the same plan for the same now.
type gen struct {
	rng        *rand.Rand
	now        time.Time
	today      time.Time // midnight UTC of now
	lines      []lineSpec
	steps      []Step
	orgs       []org
	people     []person
	deals      int
	activities int
	emails     map[string]bool
}

// New is the demo plan for the seed, dated back from now: deterministic, so the same seed and now give
// the same plan.
func New(seed int64, now time.Time) Plan {
	now = now.UTC().Truncate(time.Microsecond)
	g := &gen{
		rng: rand.New(rand.NewPCG(uint64(seed), 0x6372_6d64_656d_6f)), //nolint:gosec // G404, G115: demo content must be reproducible from its seed, not secret; any seed is a valid PCG state
		now: now, today: time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC),
		lines: lineSpecs(), emails: map[string]bool{},
	}
	g.setup()
	g.contacts()
	for l := range g.lines {
		g.lineDeals(l)
	}
	g.contactActivities()
	slices.SortStableFunc(g.steps, func(a, b Step) int { return a.At.Compare(b.At) })
	return Plan{Seed: seed, Now: now, Steps: g.steps}
}

// intn is a number from lo to hi, both included.
func (g *gen) intn(lo, hi int) int { return lo + g.rng.IntN(hi-lo+1) }

func pick[T any](g *gen, from []T) T { return from[g.rng.IntN(len(from))] }

// at is a time on the day (from today), minutes after 08:00 UTC.
func (g *gen) at(day, minutes int) time.Time {
	return g.today.AddDate(0, 0, day).Add(8*time.Hour + time.Duration(minutes)*time.Minute)
}

// date is the day as YYYY-MM-DD.
func (g *gen) date(day int) string { return g.today.AddDate(0, 0, day).Format(time.DateOnly) }

func (g *gen) add(at time.Time, op Op) { g.steps = append(g.steps, Step{At: at, Op: op}) }

// setup plans the lines with their pipelines, the products and the custom fields.
func (g *gen) setup() {
	minute, product := 0, 0
	for l := range g.lines {
		spec := &g.lines[l]
		g.add(g.at(setupDay, minute), LineOp{Line: l, Name: spec.name, Colour: spec.colour, Currency: spec.currency, Template: spec.template})
		minute += 5
	}
	for l := range g.lines {
		spec := &g.lines[l]
		for _, name := range spec.products {
			g.add(g.at(setupDay, minute), ProductOp{Product: product, Line: l, Name: name})
			product++
			minute += 3
		}
		for _, f := range []FieldOp{spec.dealField, spec.relField} {
			f.Line = l
			g.add(g.at(setupDay, minute), f)
			minute += 4
		}
	}
}

// contacts plans the organisations, their people, the people without one, and their relationships.
func (g *gen) contacts() {
	names := map[string]bool{}
	for i := range numOrganisations {
		c := countries[i%len(countries)]
		var short string
		for short == "" || names[short] {
			short = pick(g, orgWords) + " " + pick(g, orgKinds)
		}
		names[short] = true
		o := org{
			name: short + " " + c.legal, short: short, country: c,
			domain: strings.ToLower(strings.ReplaceAll(short, " ", "-")) + ".example",
			lines:  []int{i % len(g.lines)},
		}
		if g.rng.IntN(10) < 3 {
			o.lines = append(o.lines, (i+1)%len(g.lines))
		}
		day := firstOrg + i/2
		g.add(g.at(day, g.intn(0, 240)), OrganisationOp{
			Org: i, Name: o.name, Domain: o.domain, City: pick(g, c.cities), Country: c.code,
			Size: pick(g, sizes), Industry: pick(g, industries), Owner: i,
		})
		for _, l := range o.lines {
			g.add(g.at(day, g.intn(250, 300)), g.relationship(l, none, i, i))
		}
		g.orgs = append(g.orgs, o)
		for range peoplePerOrg {
			g.person(i, day+g.intn(0, 2))
		}
	}
	for range independents {
		g.person(none, firstOrg+g.intn(0, 20))
	}
}

// person plans a person (of organisation o, or none) created on the day, and their relationships: with
// some of their organisation's lines, or with one line for a person without one.
func (g *gen) person(o, day int) {
	p := len(g.people)
	c := countries[g.rng.IntN(len(countries))]
	domain := "mail.example"
	lines := []int{g.rng.IntN(len(g.lines))}
	if o != none {
		c, domain, lines = g.orgs[o].country, g.orgs[o].domain, nil
		for _, l := range g.orgs[o].lines {
			if g.rng.IntN(10) < 7 {
				lines = append(lines, l)
			}
		}
		g.orgs[o].people = append(g.orgs[o].people, p)
	}
	given, family := pick(g, c.names.given), pick(g, c.names.family)
	email := asciiFold(given) + "." + asciiFold(family) + "@" + domain
	for n := 2; g.emails[email]; n++ {
		email = fmt.Sprintf("%s.%s%d@%s", asciiFold(given), asciiFold(family), n, domain)
	}
	g.emails[email] = true
	g.people = append(g.people, person{given: given, org: o})
	minute := g.intn(320, 420)
	g.add(g.at(day, minute), PersonOp{
		Person: p, Name: given + " " + family, Title: pick(g, titles), Email: email, Country: c.code,
		Phone: phone(c.code, p), Org: o, Owner: p,
	})
	for _, l := range lines {
		g.add(g.at(day, minute+10), g.relationship(l, p, none, p))
	}
}

// phone is a number from the ranges kept for fiction, for the countries that have one.
func phone(country string, n int) string {
	switch country {
	case "GB":
		return fmt.Sprintf("+44 20 7946 0%03d", n%1000)
	case "US":
		return fmt.Sprintf("+1 202 555 01%02d", n%100)
	}
	return ""
}

// relationship plans the relationship of person p or organisation o with line l, with a mix of
// statuses and contact bases.
func (g *gen) relationship(l, p, o, owner int) RelationshipOp {
	statuses := []contact.Status{
		contact.StatusProspect, contact.StatusProspect, contact.StatusProspect, contact.StatusActive, contact.StatusActive,
		contact.StatusCustomer, contact.StatusCustomer, contact.StatusFormer, contact.StatusPartner, contact.StatusDoNotContact,
	}
	bases := []contact.Basis{contact.BasisCold, contact.BasisCold, contact.BasisCold, contact.BasisInbound, contact.BasisInbound, contact.BasisConsent, contact.BasisReferral}
	r := RelationshipOp{Line: l, Person: p, Org: o, Status: pick(g, statuses), Basis: pick(g, bases), Owner: owner}
	if r.Status == contact.StatusCustomer || r.Status == contact.StatusFormer {
		r.Basis = contact.BasisExistingCustomer
	}
	if g.lines[l].template == pipeline.TemplateGeneric && g.rng.IntN(3) == 0 {
		r.Status = contact.StatusPartner
	}
	for range g.rng.IntN(3) {
		if t := pick(g, tags); !slices.Contains(r.Tags, t) {
			r.Tags = append(r.Tags, t)
		}
	}
	f := g.lines[l].relField
	switch f.Type {
	case customfield.TypeNumber:
		r.Custom = contact.Custom{f.Key: rawJSON(strconv.Itoa(g.intn(0, 10)))} // a number field takes a decimal string
	default:
		values := sources
		if f.Key == "region_covered" {
			values = regions
		}
		r.Custom = contact.Custom{f.Key: rawJSON(pick(g, values))}
	}
	return r
}

// dealPlan is one deal's story before it becomes steps.
type dealPlan struct {
	id, line, org int
	people        []int
	end           outcome
	stage         int // the last stage it reaches
	created       int // day
	last          int // the last day anything touches it (the close for a closed deal)
	owner         int
}

// lineDeals plans the line's deals and their histories.
func (g *gen) lineDeals(l int) {
	spec := g.lines[l]
	var ends []outcome
	for _, n := range []struct {
		o outcome
		n int
	}{{won, spec.won}, {lost, spec.lost}, {rotting, spec.rotting}, {openNoNext, spec.noNext}} {
		for range n.n {
			ends = append(ends, n.o)
		}
	}
	for len(ends) < spec.deals {
		ends = append(ends, openFresh)
	}
	g.rng.Shuffle(len(ends), func(i, j int) { ends[i], ends[j] = ends[j], ends[i] })
	var orgs []int
	for i := range g.orgs {
		if o := &g.orgs[i]; slices.Contains(o.lines, l) && len(o.people) > 0 {
			orgs = append(orgs, i)
		}
	}
	for i, end := range ends {
		o := orgs[(i*7+g.rng.IntN(3))%len(orgs)]
		d := dealPlan{id: g.deals, line: l, org: o, end: end, owner: g.deals}
		g.deals++
		d.people = slices.Clone(g.orgs[o].people[:g.intn(1, len(g.orgs[o].people))])
		switch end {
		case won:
			d.created, d.stage = g.intn(firstDeal, -40), stagesPerLine-1
			d.last = g.intn(d.created+20, -2)
		case lost:
			d.created, d.stage = g.intn(firstDeal, -30), g.intn(0, stagesPerLine-2)
			d.last = g.intn(d.created+10, -2)
		case rotting:
			d.created, d.stage = g.intn(firstDeal, -50), g.intn(0, 2)
			d.last = g.intn(d.created+5, staleTouch)
		default:
			d.created, d.stage = g.intn(-80, -8), g.intn(0, stagesPerLine-1)
			d.last = g.intn(freshTouch, -1)
		}
		g.dealSteps(&d, i)
	}
}

// item is a step of a deal's story on a day; order breaks ties between steps of one day.
type item struct {
	day, order int
	op         Op
}

// dealSteps plans the deal's story: created at its first stage, moved stage by stage, activities
// logged and planned, notes, closed; then the next activity, unless it has none.
func (g *gen) dealSteps(d *dealPlan, i int) {
	spec := g.lines[d.line]
	o := g.orgs[d.org]
	first := g.people[d.people[0]].given
	create := DealOp{
		Deal: d.id, Line: d.line, Org: d.org, People: d.people, Owner: d.owner, Product: none,
		Custom: contact.Custom{spec.dealField.Key: rawJSON(pick(g, spec.dealField.Options).Key)},
	}
	g.motion(&create, d, o.short)
	if g.rng.IntN(4) == 0 {
		create.Tags = []string{pick(g, []string{"priority", "renewal", "expansion"})}
	}
	items := []item{{d.created, 0, create}}
	for s := 1; s <= d.stage; s++ {
		items = append(items, item{d.created + (d.last-d.created)*s/(d.stage+1), 1, MoveOp{Deal: d.id, Stage: s}})
	}
	// Calls, meetings and emails logged done along the way; an open, fresh deal's last touch is one.
	for range g.intn(1, 3) {
		day := g.intn(d.created, d.last)
		items = append(items, item{day, 2, g.doneActivity(d, first, day)})
	}
	if d.end == openFresh || d.end == openNoNext {
		items = append(items, item{d.last, 2, g.doneActivity(d, first, d.last)})
	}
	// A meeting planned and held later.
	if d.last-d.created >= 6 && g.rng.IntN(2) == 0 {
		day := g.intn(d.created, d.last-4)
		a := g.activity(d.id, none, "meeting", fmt.Sprintf(pick(g, nextSubjects["meeting"]), first), day+g.intn(2, 4), d.owner)
		items = append(items, item{day, 2, a.op}, item{a.dueDay, 3, CompleteOp{Activity: a.op.Activity}})
	}
	if g.rng.IntN(5) < 3 {
		items = append(items, item{g.intn(d.created, d.last), 2, NoteOp{
			Deal: d.id, Person: none, Org: none, Body: fmt.Sprintf(pick(g, notes), first, o.short), Pinned: g.rng.IntN(5) == 0,
		}})
	}
	switch d.end {
	case won:
		items = append(items, item{d.last, 4, WinOp{Deal: d.id}})
	case lost:
		items = append(items, item{d.last, 4, LoseOp{Deal: d.id, Reason: g.rng.IntN(6), Comment: pick(g, lostComments)}})
	case rotting:
		if g.rng.IntN(2) == 0 { // a follow-up that was never done
			items = append(items, item{d.last, 4, g.activity(d.id, none, "call", fmt.Sprintf(pick(g, nextSubjects["call"]), first), g.intn(d.last+3, -1), d.owner).op})
		}
	case openFresh:
		items = append(items, item{d.last, 4, g.nextActivity(d.id, none, first, d.last, i, d.owner)})
	case openNoNext:
	}
	slices.SortStableFunc(items, func(a, b item) int { return cmp.Or(cmp.Compare(a.day, b.day), cmp.Compare(a.order, b.order)) })
	at := time.Time{}
	for _, it := range items {
		t := g.at(it.day, g.intn(60, 480))
		if !t.After(at) {
			t = at.Add(time.Duration(g.intn(5, 20)) * time.Minute)
		}
		at = t
		g.add(t, it.op)
	}
}

// motion fills the deal's title, value fields and expected close for its line's motion type.
func (g *gen) motion(op *DealOp, d *dealPlan, short string) {
	closeDay := g.intn(10, 90)
	if d.end == won || d.end == lost {
		closeDay = d.last
	}
	op.ExpectedCloseDate = g.date(closeDay)
	switch g.lines[d.line].template {
	case pipeline.TemplateConsulting:
		work := pick(g, consultingWork)
		op.Title = short + ": " + work
		m := deal.Motion{ExpectedStart: g.date(closeDay + 14)}
		switch d.id % 3 {
		case 0:
			m.FeeType, m.FixedFeeMinor = deal.FeeFixed, ptr(int64(g.intn(8, 120))*1000*100)
		case 1:
			units := money.DecimalFromInt(int64(g.intn(10, 60)))
			m.FeeType, m.RateMinor, m.RateUnit, m.EstimatedUnits = deal.FeeTimeAndMaterials, ptr(int64(g.intn(18, 32))*50*100), deal.RateDay, &units
		default:
			m.FeeType, m.MonthlyFeeMinor, m.RetainerMonths = deal.FeeRetainer, ptr(int64(g.intn(3, 12))*1000*100), ptr(g.intn(3, 12))
		}
		op.Motion = m
	case pipeline.TemplateSaaSSales:
		plan := g.rng.IntN(len(saasPlans))
		seats := g.intn(1, 40) * 10
		op.Title = fmt.Sprintf("%s: %s plan, %d seats", short, saasPlans[plan], seats)
		op.Product = d.id % 2
		op.Motion = deal.Motion{
			Plan: saasPlans[plan], Seats: ptr(seats), MRRMinor: ptr(int64(seats) * saasSeatPrices[plan]),
			TermMonths: ptr(pick(g, []int{12, 24, 36})),
		}
	default:
		op.Title = short + ": " + pick(g, partnershipKinds)
		op.Motion = deal.Motion{AmountMinor: ptr(int64(g.intn(5, 60)) * 1000 * 100)}
	}
}

func ptr[T any](v T) *T { return &v }

// plannedActivity is an activity planned on a day, and the day it is due.
type plannedActivity struct {
	op     ActivityOp
	dueDay int
}

// activity plans an activity of type typ for deal d or person p, due on dueDay.
func (g *gen) activity(d, p int, typ, subject string, dueDay, assignee int) plannedActivity {
	a := ActivityOp{Activity: g.activities, Deal: d, Person: p, Type: typ, Subject: subject, DueDate: g.date(dueDay), Assignee: assignee}
	g.activities++
	switch typ {
	case "meeting":
		a.Duration = pick(g, []int{30, 45, 60})
	case "call":
		a.Duration = pick(g, []int{15, 30})
	}
	return plannedActivity{op: a, dueDay: dueDay}
}

// doneActivity logs a call, meeting or email of the deal as done on the day it happened.
func (g *gen) doneActivity(d *dealPlan, first string, day int) ActivityOp {
	typ := pick(g, []string{"call", "meeting", "email"})
	a := g.activity(d.id, none, typ, fmt.Sprintf(pick(g, doneSubjects[typ]), first), day, d.owner).op
	a.Done = true
	return a
}

// nextActivity plans the next activity of a deal (or a person) on the day: overdue, due today or
// upcoming, in turn by n.
func (g *gen) nextActivity(d, p int, first string, day, n, assignee int) ActivityOp {
	var due int
	switch n % 4 {
	case 0:
		due = g.intn(day, -1)
	case 1:
		due = 0
	default:
		due = g.intn(1, 14)
	}
	typ := activityTypes[n%len(activityTypes)]
	return g.activity(d, p, typ, fmt.Sprintf(pick(g, nextSubjects[typ]), first), due, assignee).op
}

// contactActivities plans calls and emails for people, outside any deal, and a few notes on contacts.
func (g *gen) contactActivities() {
	for n := range contactActivities {
		p := g.rng.IntN(len(g.people))
		day := g.intn(-3, -1)
		g.add(g.at(day, g.intn(0, 480)), g.nextActivity(none, p, g.people[p].given, day, n, p))
	}
	for n := range 10 {
		o := (n * 3) % len(g.orgs)
		day := firstOrg + o/2 + g.intn(5, 20)
		g.add(g.at(day, g.intn(0, 480)), NoteOp{
			Deal: none, Person: none, Org: o, Body: fmt.Sprintf(pick(g, notes), "the team", g.orgs[o].short),
		})
	}
}

// asciiFold is a name as the local part of an email address: lower case, accents and spaces dropped.
func asciiFold(s string) string {
	r := strings.NewReplacer("ä", "ae", "ö", "oe", "ü", "ue", "ß", "ss", "é", "e", "è", "e", "ê", "e", "á", "a",
		"à", "a", "í", "i", "ó", "o", "ú", "u", "ñ", "n", "ç", "c", "å", "a", "ø", "o", "æ", "ae", " ", "")
	return r.Replace(strings.ToLower(s))
}

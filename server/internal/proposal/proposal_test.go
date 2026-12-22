package proposal_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"pgregory.net/rapid"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/proposal"
	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/store/db"
	"github.com/chaordic-io/crm/server/internal/testutil"
	"github.com/chaordic-io/crm/server/migrations"
)

// Proposals' reading and rejecting (docs/SPEC.md R-3.12.4, R-3.13.7; docs/proposals/agents.md §3.3,
// step 03): proposals.list puts the live pending ones first, then the rest, each oldest first; a reader
// sees only the proposals of lines they may all work in; a pending one past its expiry reads expired;
// proposal.reject declines one with an optional reason, one event naming it.

// Rejecting declines the proposal with the person's reason; the command never runs; its event names
// the proposal and the records it would have changed.
func TestReject(t *testing.T) {
	e := newEnv(t)
	line := e.newLine(t)
	p := e.propose(t, e.bot, "deal.lose", lineInput{BusinessLine: line}, command.Options{})
	before := len(e.events(t))
	olive := e.person(command.RoleMember, line)
	res, err := e.layer.Run(t.Context(), olive, "proposal.reject", proposal.RejectInput{ProposalID: p.ID, Reason: "Not yet: wait for the call"}, command.Options{})
	if err != nil {
		t.Fatal(err)
	}
	got, ok := res.Output.(command.Proposal)
	switch {
	case !ok:
		t.Fatalf("output %T", res.Output)
	case got.Status != command.ProposalRejected || got.RejectReason != "Not yet: wait for the call" || got.DecidedBy == nil || *got.DecidedBy != olive.ID || got.EventID != nil:
		t.Errorf("rejected proposal %+v", got)
	}
	events := e.events(t)[before:]
	if len(events) != 1 || events[0].Command != "proposal.reject" || events[0].ActorKind != "user" {
		t.Fatalf("events %+v", events)
	}
	var refs []command.EntityRef
	if err = json.Unmarshal(events[0].Entities, &refs); err != nil || len(refs) != 2 || refs[0].ID != p.ID || refs[1].ID != line {
		t.Errorf("event entities %s", events[0].Entities)
	}

	// The reason is optional, but never blank or longer than 1,000 characters.
	other := e.propose(t, e.bot, "deal.move", noteInput{Text: "x"}, command.Options{})
	for _, reason := range []string{" ", strings.Repeat("r", 1001)} {
		_, err = e.layer.Run(t.Context(), olive, "proposal.reject", proposal.RejectInput{ProposalID: other.ID, Reason: reason}, command.Options{})
		wantError(t, err, command.Invalid(command.CodeInvalidInput, ""))
	}
	if _, err = e.layer.Run(t.Context(), olive, "proposal.reject", proposal.RejectInput{ProposalID: other.ID}, command.Options{}); err != nil {
		t.Errorf("a rejection without a reason: %v", err)
	}
	if n := e.notes(t); n != 0 {
		t.Errorf("%d notes: a rejected command ran", n)
	}

	// An expired proposal is no longer rejected either.
	late := e.propose(t, e.bot, "deal.move", noteInput{Text: "late"}, command.Options{})
	e.clock.advance(command.ProposalTTL)
	_, err = e.layer.Run(t.Context(), olive, "proposal.reject", proposal.RejectInput{ProposalID: late.ID}, command.Options{})
	wantError(t, err, proposal.ErrExpired)
}

// The list: the live pending first, oldest first, then the rest oldest first; filters by status (an
// expired one reads expired), agent, line and command; pages continue where they stopped.
func TestList(t *testing.T) {
	e := newEnv(t)
	olive := e.person(command.RoleOwner)
	closer := e.newAgent(t, "Closer")
	line := e.newLine(t)
	old := e.propose(t, e.bot, "deal.move", noteInput{Text: "old"}, command.Options{})
	e.clock.advance(command.ProposalTTL - 1)
	rejected := e.propose(t, closer, "deal.move", noteInput{Text: "rejected"}, command.Options{})
	if _, err := e.layer.Run(t.Context(), olive, "proposal.reject", proposal.RejectInput{ProposalID: rejected.ID}, command.Options{}); err != nil {
		t.Fatal(err)
	}
	lined := e.propose(t, closer, "deal.lose", lineInput{BusinessLine: line}, command.Options{})
	e.clock.advance(1) // old expires
	fresh := e.propose(t, e.bot, "deal.move", noteInput{Text: "fresh"}, command.Options{})

	ids := idsOf
	list := func(f proposal.Filter, after *proposal.Cursor, limit int) proposal.Page {
		t.Helper()
		ps, err := e.reader.Proposals(t.Context(), olive, &f, after, limit)
		if err != nil {
			t.Fatal(err)
		}
		return ps
	}
	all := list(proposal.Filter{}, nil, 50).Proposals
	if got, want := ids(all), []uuid.UUID{lined.ID, fresh.ID, old.ID, rejected.ID}; !slices.Equal(got, want) {
		t.Errorf("order %v, want %v (pending first, oldest first)", got, want)
	}
	if all[2].Status != command.ProposalExpired || all[3].Status != command.ProposalRejected {
		t.Errorf("statuses %s, %s", all[2].Status, all[3].Status)
	}
	for name, c := range map[string]struct {
		f    proposal.Filter
		want []uuid.UUID
	}{
		"pending":  {proposal.Filter{Status: command.ProposalPending}, []uuid.UUID{lined.ID, fresh.ID}},
		"expired":  {proposal.Filter{Status: command.ProposalExpired}, []uuid.UUID{old.ID}},
		"rejected": {proposal.Filter{Status: command.ProposalRejected}, []uuid.UUID{rejected.ID}},
		"agent":    {proposal.Filter{Agent: closer.ID}, []uuid.UUID{lined.ID, rejected.ID}},
		"line":     {proposal.Filter{BusinessLine: line}, []uuid.UUID{lined.ID}},
		"command":  {proposal.Filter{Command: "deal.lose"}, []uuid.UUID{lined.ID}},
	} {
		if got := ids(list(c.f, nil, 50).Proposals); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
	// Paging, one at a time, gives the same order.
	var paged []uuid.UUID
	var after *proposal.Cursor
	for range 10 {
		page := list(proposal.Filter{}, after, 1)
		if len(page.Proposals) == 0 {
			break
		}
		paged = append(paged, page.Proposals[0].ID)
		c := proposal.CursorOf(&page.Proposals[0], page.At)
		after = &c
	}
	if !slices.Equal(paged, ids(all)) {
		t.Errorf("paged %v, want %v", paged, ids(all))
	}
	if got, err := e.reader.Proposal(t.Context(), olive, old.ID); err != nil || got.Status != command.ProposalExpired || got.AgentName != "Triage" {
		t.Errorf("get: %+v, %v", got, err)
	}
}

// A reader sees only the proposals of lines they may all work in, in the list and one by one; a
// proposal of no line is everyone's with the data permission.
func TestVisibility(t *testing.T) {
	e := newEnv(t)
	mine, theirs := e.newLine(t), e.newLine(t)
	inMine := e.propose(t, e.bot, "deal.lose", lineInput{BusinessLine: mine}, command.Options{})
	inTheirs := e.propose(t, e.bot, "deal.lose", lineInput{BusinessLine: theirs}, command.Options{})
	noLine := e.propose(t, e.bot, "deal.move", noteInput{Text: "x"}, command.Options{})
	member := e.person(command.RoleMember, mine)
	page, err := e.reader.Proposals(t.Context(), member, &proposal.Filter{}, nil, 50)
	if err != nil {
		t.Fatal(err)
	}
	ps := page.Proposals
	seen := map[uuid.UUID]bool{}
	for _, p := range ps {
		seen[p.ID] = true
	}
	if !seen[inMine.ID] || !seen[noLine.ID] || seen[inTheirs.ID] || len(ps) != 2 {
		t.Errorf("the member sees %v", seen)
	}
	_, err = e.reader.Proposal(t.Context(), member, inTheirs.ID)
	wantError(t, err, proposal.ErrNotFound)
	_, err = e.reader.Proposal(t.Context(), member, uuid.Must(uuid.NewV7()))
	wantError(t, err, proposal.ErrNotFound)
	if _, err := e.reader.Proposal(t.Context(), e.person(command.RoleAdmin, mine), inTheirs.ID); err != nil {
		t.Errorf("an admin sees every line: %v", err)
	}
	// The agent reads its own proposals' fate with the data permission it has.
	if got, err := e.reader.Proposal(t.Context(), e.bot, inMine.ID); err != nil || got.Status != command.ProposalPending {
		t.Errorf("the agent reads its proposal: %+v, %v", got, err)
	}
}

// A person of another line never learns that a proposal exists (R-3.12.5, R-3.13.7): rejecting or
// approving one of a line they may not work in is 404 proposal_not_found, whether it is pending,
// decided already or expired, and nothing is written.
func TestDecidingAnotherLinesProposal(t *testing.T) {
	e := newEnv(t)
	line, elsewhere := e.newLine(t), e.newLine(t)
	owner := e.person(command.RoleOwner)
	outsider := e.person(command.RoleMember, elsewhere)
	decided := e.propose(t, e.bot, "deal.lose", lineInput{BusinessLine: line}, command.Options{})
	if _, err := e.layer.Run(t.Context(), owner, "proposal.reject", proposal.RejectInput{ProposalID: decided.ID}, command.Options{}); err != nil {
		t.Fatal(err)
	}
	expired := e.propose(t, e.bot, "deal.lose", lineInput{BusinessLine: line}, command.Options{})
	e.clock.advance(command.ProposalTTL)
	pending := e.propose(t, e.bot, "deal.lose", lineInput{BusinessLine: line}, command.Options{})
	before := len(e.events(t))
	for name, id := range map[string]uuid.UUID{"pending": pending.ID, "decided": decided.ID, "expired": expired.ID} {
		_, err := e.layer.Run(t.Context(), outsider, "proposal.reject", proposal.RejectInput{ProposalID: id}, command.Options{})
		if !errors.Is(err, proposal.ErrNotFound) {
			t.Errorf("reject a %s proposal of another line: %v, want proposal_not_found", name, err)
		}
		if _, err = approve(e, outsider, id, command.Options{}); !errors.Is(err, proposal.ErrNotFound) {
			t.Errorf("approve a %s proposal of another line: %v, want proposal_not_found", name, err)
		}
	}
	if n := len(e.events(t)) - before; n != 0 {
		t.Errorf("%d events written by refused decisions", n)
	}
	// The owner, of every line, is told what stands in the way.
	_, err := e.layer.Run(t.Context(), owner, "proposal.reject", proposal.RejectInput{ProposalID: decided.ID}, command.Options{})
	wantError(t, err, proposal.ErrNotPending)
	_, err = e.layer.Run(t.Context(), owner, "proposal.reject", proposal.RejectInput{ProposalID: expired.ID}, command.Options{})
	wantError(t, err, proposal.ErrExpired)
}

// A reason holding a NUL, which Postgres cannot store, or another control character but tabs and line
// breaks, is invalid input, not a failure of the server; nothing is written.
func TestRejectReasonControlCharacters(t *testing.T) {
	e := newEnv(t)
	olive := e.person(command.RoleOwner)
	p := e.propose(t, e.bot, "deal.move", noteInput{Text: "x"}, command.Options{})
	before := len(e.events(t))
	for _, reason := range []string{"\x00", "Not yet\x00", "bell\a"} {
		_, err := e.layer.Run(t.Context(), olive, "proposal.reject", proposal.RejectInput{ProposalID: p.ID, Reason: reason}, command.Options{})
		wantError(t, err, command.Invalid(command.CodeInvalidInput, ""))
	}
	if n := len(e.events(t)) - before; n != 0 {
		t.Errorf("%d events after refused rejections", n)
	}
	res, err := e.layer.Run(t.Context(), olive, "proposal.reject", proposal.RejectInput{ProposalID: p.ID, Reason: "Not yet:\n\twait for the call"}, command.Options{})
	if err != nil {
		t.Fatalf("a reason of several lines: %v", err)
	}
	if got, _ := res.Output.(command.Proposal); got.RejectReason != "Not yet:\n\twait for the call" {
		t.Errorf("reason %q", got.RejectReason)
	}
}

// One walk through the list ranks every page at its first page's instant (the cursor carries it): a
// proposal that expires or is decided between pages is listed once, where the first page ranked it,
// and none is left out.
func TestPagingKeepsItsInstant(t *testing.T) {
	e := newEnv(t)
	olive := e.person(command.RoleOwner)
	settled := e.propose(t, e.bot, "deal.move", noteInput{Text: "settled"}, command.Options{})
	if _, err := e.layer.Run(t.Context(), olive, "proposal.reject", proposal.RejectInput{ProposalID: settled.ID}, command.Options{}); err != nil {
		t.Fatal(err)
	}
	e.clock.advance(time.Second)
	first := e.propose(t, e.bot, "deal.move", noteInput{Text: "first"}, command.Options{})
	e.clock.advance(time.Second)
	second := e.propose(t, e.bot, "deal.move", noteInput{Text: "second"}, command.Options{})
	e.clock.advance(time.Second)
	third := e.propose(t, e.bot, "deal.move", noteInput{Text: "third"}, command.Options{})
	want := []uuid.UUID{first.ID, second.ID, third.ID, settled.ID}

	var walked []uuid.UUID
	var after *proposal.Cursor
	for i := range 10 {
		page, err := e.reader.Proposals(t.Context(), olive, &proposal.Filter{}, after, 1)
		if err != nil {
			t.Fatal(err)
		}
		if len(page.Proposals) == 0 {
			break
		}
		walked = append(walked, page.Proposals[0].ID)
		c := proposal.CursorOf(&page.Proposals[0], page.At)
		after = &c
		if i == 0 {
			// Between the pages: the first is rejected, then every one left expires.
			e.clock.advance(time.Millisecond)
			if _, err := e.layer.Run(t.Context(), olive, "proposal.reject", proposal.RejectInput{ProposalID: first.ID}, command.Options{}); err != nil {
				t.Fatal(err)
			}
			e.clock.advance(command.ProposalTTL)
		}
	}
	if !slices.Equal(walked, want) {
		t.Errorf("walked %v, want %v: each once", walked, want)
	}
	// A new walk ranks them as they are now: every one settled, oldest first.
	page, err := e.reader.Proposals(t.Context(), olive, &proposal.Filter{}, nil, 50)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := idsOf(page.Proposals), []uuid.UUID{settled.ID, first.ID, second.ID, third.ID}; !slices.Equal(got, want) {
		t.Errorf("a new walk %v, want %v", got, want)
	}
}

// The pending filter matches the status at the walk's instant, as its contract says: a proposal pending
// when the first page was read is listed on a later page though it was rejected in between (with the
// status it has now), and one that was settled by then is not.
func TestPendingWalkKeepsItsInstant(t *testing.T) {
	e := newEnv(t)
	olive := e.person(command.RoleOwner)
	settled := e.propose(t, e.bot, "deal.move", noteInput{Text: "settled"}, command.Options{})
	if _, err := e.layer.Run(t.Context(), olive, "proposal.reject", proposal.RejectInput{ProposalID: settled.ID}, command.Options{}); err != nil {
		t.Fatal(err)
	}
	e.clock.advance(time.Second)
	first := e.propose(t, e.bot, "deal.move", noteInput{Text: "first"}, command.Options{})
	e.clock.advance(time.Second)
	second := e.propose(t, e.bot, "deal.move", noteInput{Text: "second"}, command.Options{})

	var walked []proposal.ListedProposal
	var after *proposal.Cursor
	for i := range 10 {
		page, err := e.reader.Proposals(t.Context(), olive, &proposal.Filter{Status: command.ProposalPending}, after, 1)
		if err != nil {
			t.Fatal(err)
		}
		if len(page.Proposals) == 0 {
			break
		}
		walked = append(walked, page.Proposals[0])
		c := proposal.CursorOf(&page.Proposals[0], page.At)
		after = &c
		if i == 0 {
			// Between the pages: the second, still pending when the first page was read, is rejected.
			e.clock.advance(time.Millisecond)
			if _, err := e.layer.Run(t.Context(), olive, "proposal.reject", proposal.RejectInput{ProposalID: second.ID}, command.Options{}); err != nil {
				t.Fatal(err)
			}
		}
	}
	if got, want := idsOf(walked), []uuid.UUID{first.ID, second.ID}; !slices.Equal(got, want) {
		t.Fatalf("walked %v, want %v", got, want)
	}
	if walked[1].Status != command.ProposalRejected {
		t.Errorf("the second shows %s, want its status now (rejected)", walked[1].Status)
	}
	// A new pending walk lists only what is pending now.
	page, err := e.reader.Proposals(t.Context(), olive, &proposal.Filter{Status: command.ProposalPending}, nil, 50)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := idsOf(page.Proposals), []uuid.UUID{first.ID}; !slices.Equal(got, want) {
		t.Errorf("a new walk %v, want %v", got, want)
	}
}

func idsOf(ps []proposal.ListedProposal) []uuid.UUID {
	out := make([]uuid.UUID, 0, len(ps))
	for i := range ps {
		out = append(out, ps[i].ID)
	}
	return out
}

// A list without an actor (an adapter's bug) is an error, never a panic.
func TestListNeedsAnActor(t *testing.T) {
	e := newEnv(t)
	if _, err := e.reader.Proposals(t.Context(), nil, &proposal.Filter{}, nil, 10); err == nil {
		t.Error("a list without an actor")
	}
	if _, err := e.reader.Proposals(t.Context(), &command.Actor{Kind: command.ActorUser}, &proposal.Filter{}, nil, 10); err == nil {
		t.Error("a list without a workspace")
	}
}

// The list leaves a proposal's input out (agents/13, docs/SPEC.md R-3.13.7): an input may take up to a
// command's body limit, so a listed proposal has its size and a summary (long strings cut) instead, and
// a page of them stays small; proposals.get keeps the whole input.
func TestListLeavesTheInputOut(t *testing.T) {
	e := newEnv(t)
	olive := e.person(command.RoleOwner)
	text := strings.Repeat("ä", 400_000) // 800 kB, within the default body limit
	long := e.propose(t, e.bot, "deal.move", noteInput{Text: text}, command.Options{})
	short := e.propose(t, e.bot, "deal.move", noteInput{Text: "Signed"}, command.Options{})

	page, err := e.reader.Proposals(t.Context(), olive, &proposal.Filter{}, nil, 50)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := idsOf(page.Proposals), []uuid.UUID{long.ID, short.ID}; !slices.Equal(got, want) {
		t.Fatalf("listed %v, want %v", got, want)
	}
	// The preview is what the command answered (here the note, its text too) and is listed whole; the
	// rest of a listed proposal is small.
	unpreviewed := slices.Clone(page.Proposals)
	for i := range unpreviewed {
		unpreviewed[i].Preview = command.ProposalPreview{}
	}
	listed, err := json.Marshal(unpreviewed)
	if err != nil {
		t.Fatal(err)
	}
	if len(listed) > 8<<10 || strings.Contains(string(listed), `"input"`) {
		t.Errorf("the listed proposals take %d bytes: %.300s", len(listed), listed)
	}
	l := page.Proposals[0]
	if want := compactSize(t, long.Input); l.InputBytes != want || l.InputBytes < len(text) {
		t.Errorf("inputBytes %d, want %d (the input, compact)", l.InputBytes, want)
	}
	cut := strings.Repeat("ä", proposal.SummaryMaxString-1) + "…"
	if !jsonEqual(t, l.InputSummary, map[string]any{"text": cut}) {
		t.Errorf("the summary %.300s, want the text cut to %d characters", l.InputSummary, proposal.SummaryMaxString)
	}
	if l.Command != "deal.move" || l.AgentName != "Triage" || l.Status != command.ProposalPending || !l.ExpiresAt.Equal(long.ExpiresAt) || l.AgentID != e.bot.ID {
		t.Errorf("listed %+v", l)
	}
	// A short input is its own summary.
	if s := page.Proposals[1]; s.InputBytes != len(`{"text":"Signed"}`) || !jsonEqual(t, s.InputSummary, map[string]any{"text": "Signed"}) {
		t.Errorf("the short input's summary %s (%d bytes)", s.InputSummary, s.InputBytes)
	}

	// proposals.get has the whole input.
	got, err := e.reader.Proposal(t.Context(), olive, long.ID)
	if err != nil {
		t.Fatal(err)
	}
	var in noteInput
	if err := json.Unmarshal(got.Input, &in); err != nil || in.Text != text {
		t.Errorf("proposals.get: the input %d bytes, %v", len(got.Input), err)
	}
}

// compactSize is the size of the JSON compacted: as the API answers it.
func compactSize(t *testing.T, raw []byte) int {
	t.Helper()
	var b bytes.Buffer
	if err := json.Compact(&b, raw); err != nil {
		t.Fatal(err)
	}
	return b.Len()
}

// The list reads each input's size and summary from the store (task agents/14, docs/SPEC.md R-3.13.7),
// never the input: for large inputs of every kind of JSON, each listed size and summary is what
// proposals.get's whole input compacts to and summarises to, byte for byte.
func TestListReadsTheStoredSizeAndSummary(t *testing.T) {
	e := newEnv(t)
	olive := e.person(command.RoleOwner)
	special := "<a href=\"x\">&</a>  \n\t\\\x01é€😀"
	var want []uuid.UUID
	for i := range 3 {
		text := strings.Repeat(special+strings.Repeat("x", i), 20_000) // about 700 kB
		want = append(want, e.propose(t, e.bot, "deal.move", noteInput{Text: text}, command.Options{}).ID)
	}
	items := make([]string, 4000)
	for i := range items {
		items[i] = strings.Repeat("y<", 100+i%7)
	}
	inputs := []map[string]any{
		{"items": items, "nested": map[string]any{"b": []any{1, 2.5, nil, true, map[string]any{}}, "a<&>": special, "": []any{}}},
		{"é": strings.Repeat("ä", 450_000), "Z": json.Number("1.50"), "a": json.Number("1e3"), "neg": json.Number("-0.0")},
		{"rows": func() []any {
			rows := make([]any, 25)
			for i := range rows {
				rows[i] = map[string]any{"name": strings.Repeat(special, 800), "n": i}
			}
			return rows
		}()},
	}
	for _, in := range inputs {
		want = append(want, e.insert(t, in))
	}

	page, err := e.reader.Proposals(t.Context(), olive, &proposal.Filter{}, nil, 50)
	if err != nil {
		t.Fatal(err)
	}
	if got := idsOf(page.Proposals); !slices.Equal(got, want) {
		t.Fatalf("listed %v, want %v", got, want)
	}
	for _, l := range page.Proposals {
		whole, err := e.reader.Proposal(t.Context(), olive, l.ID)
		if err != nil {
			t.Fatal(err)
		}
		if size := compactSize(t, whole.Input); l.InputBytes != size || size < 500_000 {
			t.Errorf("%s: inputBytes %d, want %d", l.ID, l.InputBytes, size)
		}
		if summary := proposal.Summarize(whole.Input); !bytes.Equal(l.InputSummary, summary) {
			t.Errorf("%s: the summary\n%.500s\nwant\n%.500s", l.ID, l.InputSummary, summary)
		}
		if len(l.InputSummary) > 64<<10 {
			t.Errorf("%s: the summary takes %d bytes", l.ID, len(l.InputSummary))
		}
	}
}

// The size and summary the database keeps with a proposal (migration 30) are those the Go side gives,
// byte for byte, whatever the input: the database's summary is proposal.Summarize, and its size
// json.Compact's.
func TestStoredSummaryIsSummarize(t *testing.T) {
	e := newEnv(t)
	specials := rapid.SampledFrom([]string{"<", ">", "&", " ", " ", "\n", "\b", "\f", "\x1f", "\x7f", `"`, `\`, "é", "😀", " ", "…"})
	rapid.Check(t, func(rt *rapid.T) {
		in := map[string]any{
			"v":                    jsonValue(3).Draw(rt, "value"),
			specials.Draw(rt, "k"): strings.Repeat(specials.Draw(rt, "s"), rapid.IntRange(0, 300).Draw(rt, "n")),
			"f":                    rapid.Float64Range(-1e30, 1e30).Draw(rt, "float"),
		}
		raw, err := json.Marshal(in)
		if err != nil {
			rt.Fatal(err)
		}
		// Postgres keeps no NUL in a jsonb string; the propose path refuses one.
		raw = bytes.ReplaceAll(raw, []byte(`\u0000`), []byte(`\u0001`))
		id := e.insertRaw(rt, raw)
		var row db.GetProposalRow
		e.tx(rt, func(q *db.Queries, _ pgx.Tx) error {
			row, err = q.GetProposal(context.Background(), db.GetProposalParams{WorkspaceID: e.ws, ID: id})
			return err
		})
		if size := compactSize(t, row.Proposal.Input); int(row.Proposal.InputBytes) != size {
			rt.Fatalf("stored size %d, want %d, of %s", row.Proposal.InputBytes, size, row.Proposal.Input)
		}
		if summary := proposal.Summarize(row.Proposal.Input); !bytes.Equal(row.Proposal.InputSummary, summary) {
			rt.Fatalf("stored summary\n%s\nwant\n%s", row.Proposal.InputSummary, summary)
		}
	})
}

// Migration 30 gives the proposals stored before it their size and summary too.
func TestMigrationBackfillsSizeAndSummary(t *testing.T) {
	d := testutil.NewEmptyDB(t)
	before := migrationsUpTo(t, d.OwnerURL, 29)
	owner := store.New(d.Owner)
	ws, agent, id := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	input := `{"text": "` + strings.Repeat("ö", 300) + `", "tags": [` + strings.Repeat(`"t", `, 30) + `"last"]}`
	now := time.Now().Truncate(time.Microsecond)
	err := owner.WithTenant(t.Context(), ws, func(q *db.Queries, tx pgx.Tx) error {
		// A raw insert of migration 29's columns: the generated queries read and write today's.
		if _, err := tx.Exec(t.Context(), `INSERT INTO workspaces (id, slug, name) VALUES ($1, $2, 'Workspace')`, ws, testutil.WorkspaceSlug()); err != nil {
			return err
		}
		if _, err := q.CreateAgent(t.Context(), db.CreateAgentParams{WorkspaceID: ws, ID: agent, Name: "Old", AllLines: true, CreatedByKind: "system"}); err != nil {
			return err
		}
		return q.InsertProposal(t.Context(), db.InsertProposalParams{
			WorkspaceID: ws, ID: id, AgentID: agent, Command: "deal.move", Input: []byte(input), BusinessLines: []uuid.UUID{},
			Preview: []byte(`{"result": {}, "entities": []}`), CreatedAt: now, ExpiresAt: now.Add(command.ProposalTTL),
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	applied, err := store.Migrate(t.Context(), d.OwnerURL)
	if err != nil || len(applied) == 0 || applied[0] != before+1 {
		t.Fatalf("migrate from %d: applied %v, %v", before, applied, err)
	}
	var row db.GetProposalRow
	err = store.New(d.App).WithTenant(t.Context(), ws, func(q *db.Queries, _ pgx.Tx) error {
		row, err = q.GetProposal(t.Context(), db.GetProposalParams{WorkspaceID: ws, ID: id})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if size := compactSize(t, row.Proposal.Input); int(row.Proposal.InputBytes) != size {
		t.Errorf("backfilled size %d, want %d", row.Proposal.InputBytes, size)
	}
	if summary := proposal.Summarize(row.Proposal.Input); !bytes.Equal(row.Proposal.InputSummary, summary) || bytes.Contains(summary, []byte("last")) {
		t.Errorf("backfilled summary %s, want %s", row.Proposal.InputSummary, summary)
	}
}

// migrationsUpTo applies the migrations up to the version as the owner and returns the version.
func migrationsUpTo(t *testing.T, ownerURL string, version int64) int64 {
	t.Helper()
	cfg, err := pgx.ParseConfig(ownerURL)
	if err != nil {
		t.Fatal(err)
	}
	sqlDB := stdlib.OpenDB(*cfg)
	t.Cleanup(func() { _ = sqlDB.Close() })
	p, err := goose.NewProvider(goose.DialectPostgres, sqlDB, migrations.FS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(t.Context(), version); err != nil {
		t.Fatalf("migrate up to %d: %v", version, err)
	}
	return version
}

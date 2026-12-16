package proposal

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/chaordic-io/crm/server/internal/command"
)

// listOnly are the fields ListedProposal has in place of Proposal's input (docs/SPEC.md R-3.13.7).
var listOnly = map[string]bool{"InputBytes": true, "InputSummary": true}

// TestListedProposalHasEveryFieldOfProposal pins ListedProposal to command.Proposal: every field but
// the input has a field of the same name, type and tags (json, doc, enum, so the two OpenAPI schemas
// agree), and ListedProposal has nothing else but the input's size and summary. A field added to
// Proposal fails here until proposals.list shows it too.
func TestListedProposalHasEveryFieldOfProposal(t *testing.T) {
	t.Parallel()
	pt, lt := reflect.TypeFor[command.Proposal](), reflect.TypeFor[ListedProposal]()
	for f := range pt.Fields() {
		if f.Name == "Input" {
			continue
		}
		g, ok := lt.FieldByName(f.Name)
		if !ok {
			t.Errorf("ListedProposal lacks Proposal's field %s", f.Name)
			continue
		}
		if g.Type != f.Type {
			t.Errorf("ListedProposal.%s is a %s, Proposal's a %s", f.Name, g.Type, f.Type)
		}
		if g.Tag != f.Tag {
			t.Errorf("ListedProposal.%s has tags %q, Proposal's %q", f.Name, g.Tag, f.Tag)
		}
	}
	for g := range lt.Fields() {
		if _, ok := pt.FieldByName(g.Name); !ok && !listOnly[g.Name] {
			t.Errorf("ListedProposal has a field %s that Proposal lacks", g.Name)
		}
	}
}

// TestListedCopiesEveryField checks that listed fills every field it shares with Proposal, from a
// Proposal with every field set to a value of its own.
func TestListedCopiesEveryField(t *testing.T) {
	t.Parallel()
	var p command.Proposal
	pv := reflect.ValueOf(&p).Elem()
	for i := range pv.NumField() {
		fill(t, pv.Type().Field(i).Name, pv.Field(i), i)
	}
	summary := json.RawMessage(`{"k":"v"}`)
	l := listed(&p, summary)
	lv := reflect.ValueOf(l)
	for f := range reflect.TypeFor[command.Proposal]().Fields() {
		if f.Name == "Input" {
			continue
		}
		got := lv.FieldByName(f.Name)
		if !got.IsValid() {
			continue // TestListedProposalHasEveryFieldOfProposal reports it
		}
		if want := pv.FieldByIndex(f.Index).Interface(); !reflect.DeepEqual(got.Interface(), want) {
			t.Errorf("listed leaves %s as %v, want %v", f.Name, got.Interface(), want)
		}
	}
	if l.InputBytes != len(`{"a":"b"}`) || string(l.InputSummary) != string(summary) {
		t.Errorf("listed has inputBytes %d and summary %s", l.InputBytes, l.InputSummary)
	}
}

// fill sets the field to a non-zero value that differs from every other field's (seeded by i). A field
// of a type it does not know fails the test, so that a new field gets a value here too.
func fill(t *testing.T, name string, v reflect.Value, i int) {
	t.Helper()
	at := time.Date(2026, 1, 1+i, 0, 0, 0, 0, time.UTC)
	n := int64(i + 1)
	switch v.Addr().Interface().(type) {
	case *uuid.UUID:
		v.Set(reflect.ValueOf(uuid.New()))
	case **uuid.UUID:
		id := uuid.New()
		v.Set(reflect.ValueOf(&id))
	case *[]uuid.UUID:
		v.Set(reflect.ValueOf([]uuid.UUID{uuid.New()}))
	case *string:
		v.SetString(name)
	case *command.ProposalStatus:
		v.Set(reflect.ValueOf(command.ProposalApproved))
	case **int64:
		v.Set(reflect.ValueOf(&n))
	case *time.Time:
		v.Set(reflect.ValueOf(at))
	case **time.Time:
		v.Set(reflect.ValueOf(&at))
	case *json.RawMessage:
		v.Set(reflect.ValueOf(json.RawMessage(`{"a":"b"}`)))
	case *command.ProposalPreview:
		v.Set(reflect.ValueOf(command.ProposalPreview{
			Result: json.RawMessage(`{"r":1}`), Entities: []command.EntityRef{{}},
		}))
	default:
		t.Fatalf("fill does not know the type %s of Proposal.%s: add it", v.Type(), name)
	}
}

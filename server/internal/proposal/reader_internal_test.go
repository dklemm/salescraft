package proposal

import (
	"reflect"
	"testing"

	"github.com/chaordic-io/crm/server/internal/store/db"
)

// The list never reads a proposal's input (docs/SPEC.md R-3.13.7; task agents/14): the rows of its two
// queries have no Input, and every other column of a proposal, its stored input size and summary
// included, with the type the table has. A column added to proposals fails here until the list reads it
// (or leaves it out on purpose, like the input).
func TestListRowsCarryNoInput(t *testing.T) {
	t.Parallel()
	pt := reflect.TypeFor[db.Proposal]()
	for _, rt := range []reflect.Type{reflect.TypeFor[db.ListLiveProposalsRow](), reflect.TypeFor[db.ListSettledProposalsRow]()} {
		if _, ok := rt.FieldByName("Input"); ok {
			t.Errorf("%s reads the input", rt.Name())
		}
		for f := range pt.Fields() {
			if f.Name == "Input" {
				continue
			}
			g, ok := rt.FieldByName(f.Name)
			switch {
			case !ok:
				t.Errorf("%s lacks the proposal's %s", rt.Name(), f.Name)
			case g.Type != f.Type:
				t.Errorf("%s.%s is a %s, the proposal's a %s", rt.Name(), f.Name, g.Type, f.Type)
			}
		}
	}
}

// proposalOfRow copies every column the row has into the proposal: each set to a value of its own.
func TestProposalOfRowCopiesEveryColumn(t *testing.T) {
	t.Parallel()
	var r db.ListLiveProposalsRow
	rv := reflect.ValueOf(&r).Elem()
	for i := range rv.NumField() {
		f := rv.Field(i)
		switch f.Addr().Interface().(type) {
		case *int32:
			f.SetInt(int64(i + 1))
		case **string:
			s := rv.Type().Field(i).Name
			f.Set(reflect.ValueOf(&s))
		case *[]byte:
			f.SetBytes([]byte(`{"n":` + string(rune('0'+i%10)) + `}`))
		default:
			fill(t, rv.Type().Field(i).Name, f, i)
		}
	}
	p := proposalOfRow(&r)
	pv := reflect.ValueOf(p)
	for f := range rv.Type().Fields() {
		if f.Name == "AgentName" { // the agent's, not the proposal's
			continue
		}
		if got, want := pv.FieldByName(f.Name).Interface(), rv.FieldByIndex(f.Index).Interface(); !reflect.DeepEqual(got, want) {
			t.Errorf("proposalOfRow leaves %s as %v, want %v", f.Name, got, want)
		}
	}
	if p.Input != nil {
		t.Errorf("proposalOfRow made up an input %s", p.Input)
	}
}

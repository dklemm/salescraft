package app

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/contact"
	"github.com/chaordic-io/crm/server/internal/search"
	"github.com/chaordic-io/crm/server/internal/workspace"
)

// GET /v1/search over REST (docs/SPEC.md R-3.3.9): the hits by kind for a term; a missing, blank or
// too long term, or one with a control character, is 422 invalid_input at query.q.
func TestSearchOverREST(t *testing.T) {
	sc := newSessionClient(t)
	owner, err := workspace.ActorFor(t.Context(), sc.st, sc.out.Workspace.ID, sc.out.Owner.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = command.NewLayer(sc.st, Commands(sc.svc)).Run(t.Context(), owner, "person.create",
		contact.CreatePersonInput{Name: "Anna Example", Emails: []string{"anna@example.com"}}, command.Options{}); err != nil {
		t.Fatal(err)
	}
	status, body := sc.query("/v1/search?q=" + url.QueryEscape("Ana Exmple"))
	people := asList(body, "people")
	if status != http.StatusOK || len(people) != 1 || asList(body, "organisations") == nil || asList(body, "deals") == nil || asList(body, "leads") == nil {
		t.Fatalf("search: %d %v", status, body)
	}
	if p, _ := people[0].(map[string]any); p["name"] != "Anna Example" || p["email"] != "anna@example.com" {
		t.Errorf("hit %v", p)
	}
	// The longest term the contract and the server take is search.MaxTerm characters.
	if status, body = sc.query("/v1/search?q=" + strings.Repeat("a", search.MaxTerm)); status != http.StatusOK {
		t.Errorf("a term of %d characters: %d %v", search.MaxTerm, status, body)
	}
	for _, q := range []string{"", "?q=", "?q=%20%20", "?q=" + strings.Repeat("a", search.MaxTerm+1), "?q=a%01b"} {
		status, body = sc.query("/v1/search" + q)
		if status != http.StatusUnprocessableEntity {
			t.Errorf("%q: %d %v", q, status, body)
			continue
		}
		errs, _ := body["errors"].([]any)
		if e, _ := firstOf(errs).(map[string]any); e == nil || e["location"] != "query.q" {
			t.Errorf("%q: errors %v", q, body["errors"])
		}
	}
}

func firstOf(l []any) any {
	if len(l) == 0 {
		return nil
	}
	return l[0]
}

// The term never reaches logs or spans, over REST either (docs/SPEC.md R-3.3.9): no span attribute and
// no log record of a search carries it, and the request's spans record the hit counts.
func TestSearchTermStaysOutOfSpansAndLogs(t *testing.T) {
	sc := newSessionClient(t)
	owner, err := workspace.ActorFor(t.Context(), sc.st, sc.out.Workspace.ID, sc.out.Owner.ID)
	if err != nil {
		t.Fatal(err)
	}
	const term = "zebulon.quaxley@example.org"
	if _, err = command.NewLayer(sc.st, Commands(sc.svc)).Run(t.Context(), owner, "person.create",
		contact.CreatePersonInput{Name: "Zebulon Quaxley", Emails: []string{term}}, command.Options{}); err != nil {
		t.Fatal(err)
	}
	if status, body := sc.query("/v1/search?q=" + url.QueryEscape(term)); status != http.StatusOK || len(asList(body, "people")) != 1 {
		t.Fatalf("search: %d %v", status, body)
	}
	needles := []string{"zebulon", "quaxley", url.QueryEscape(term)}
	counts := map[string]bool{}
	for _, s := range sc.f.spans.Ended() {
		for _, kv := range s.Attributes() {
			v := strings.ToLower(kv.Value.String())
			for _, n := range needles {
				if strings.Contains(v, strings.ToLower(n)) {
					t.Errorf("span %q: %s = %q carries the term", s.Name(), kv.Key, kv.Value.String())
				}
			}
			if strings.HasPrefix(string(kv.Key), "search.") {
				counts[string(kv.Key)] = true
			}
		}
	}
	for _, k := range []string{"search.people", "search.organisations", "search.deals", "search.leads"} {
		if !counts[k] {
			t.Errorf("no span records %s", k)
		}
	}
	for _, r := range sc.f.logs.Records() {
		line := strings.ToLower(r.Message + " " + fmt.Sprint(r.Attrs))
		for _, n := range needles {
			if strings.Contains(line, strings.ToLower(n)) {
				t.Errorf("log %q %v carries the term", r.Message, r.Attrs)
			}
		}
	}
}

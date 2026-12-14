package contact_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/httpapi"
	"github.com/chaordic-io/crm/server/internal/testutil"
)

// Every contact command over REST (E11: each command has a test per adapter): its route, its output,
// If-Match, and its expected outcomes as problems.
func TestContactCommandsOverREST(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	line := e.newLine(t, c.owner, "Consulting")
	hidden := e.newLine(t, c.owner, "Product")
	pia := e.member(t, c.ws, command.RoleMember, line)
	actors := map[string]*command.Actor{"owner": c.owner, "pia": pia}
	logger, _ := testutil.CaptureLogs(t)
	router := chi.NewRouter()
	httpapi.Mount(router, e.layer, func(r *http.Request) (command.Actor, error) {
		a, ok := actors[r.Header.Get("X-Test-Actor")]
		if !ok {
			return command.Actor{}, command.ErrUnauthenticated
		}
		return *a, nil
	}, logger)
	srv := httptest.NewServer(router)
	t.Cleanup(srv.Close)

	post := func(who, name string, in any, version int64) (int, map[string]any) {
		t.Helper()
		body, err := json.Marshal(in)
		if err != nil {
			t.Fatal(err)
		}
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, srv.URL+httpapi.CommandPathPrefix+name, bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Test-Actor", who)
		if version > 0 {
			req.Header.Set("If-Match", `"`+strconv.FormatInt(version, 10)+`"`)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = resp.Body.Close() }()
		var out map[string]any
		if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
			t.Fatalf("%s: decode: %v", name, err)
		}
		return resp.StatusCode, out
	}
	id := func(m map[string]any) string {
		s, _ := m["id"].(string)
		if s == "" {
			t.Fatalf("no id in %v", m)
		}
		return s
	}
	_, anna := post("pia", "person.create", map[string]any{"name": "Anna", "emails": []string{"anna@example.com"}}, 0)
	_, acme := post("pia", "organisation.create", map[string]any{"name": "Acme", "domains": []string{"acme.example"}}, 0)
	_, hiddenRel := post("owner", "relationship.create", map[string]any{"businessLineId": hidden, "organisationId": id(acme)}, 0)
	annaID, acmeID, hiddenRelID := id(anna), id(acme), id(hiddenRel)
	none := uuid.Must(uuid.NewV7()).String()

	steps := []struct {
		who     string
		name    string
		in      any
		version int64
		status  int
		check   string // a field of the output, or the problem's code
	}{
		{"pia", "person.create", map[string]any{"name": "Anna B", "emails": []string{"ANNA@example.com"}}, 0, 200, "created"},
		{"pia", "person.create", map[string]any{"name": "Bob", "emails": []string{"not an address"}}, 0, 422, "invalid_input"},
		{"pia", "person.create", map[string]any{"name": "Bob", "ownerId": none}, 0, 422, "owner_not_member"},
		{"pia", "person.update", map[string]any{"personId": annaID, "title": "CTO"}, 1, 200, "changes"},
		{"pia", "person.update", map[string]any{"personId": annaID, "title": "CEO"}, 1, 409, "version_conflict"},
		{"pia", "person.update", map[string]any{"personId": none, "title": "CEO"}, 0, 404, "person_not_found"},
		{"pia", "person.link_organisation", map[string]any{"personId": annaID, "organisationId": acmeID, "jobTitle": "CTO"}, 2, 200, "organisations"},
		{"pia", "person.link_organisation", map[string]any{"personId": annaID, "organisationId": none}, 0, 404, "organisation_not_found"},
		{"pia", "person.unlink_organisation", map[string]any{"personId": annaID, "organisationId": acmeID}, 3, 200, "changes"},
		{"pia", "organisation.create", map[string]any{"name": "Acme 2", "domains": []string{"https://www.acme.example"}}, 0, 200, "created"},
		{"pia", "organisation.create", map[string]any{"name": "X", "size": "huge"}, 0, 422, "invalid_input"},
		{"pia", "organisation.update", map[string]any{"organisationId": acmeID, "city": "Basel"}, 1, 200, "changes"},
		{"pia", "organisation.update", map[string]any{"organisationId": none, "city": "Basel"}, 0, 404, "organisation_not_found"},
		{"pia", "relationship.create", map[string]any{"businessLineId": line, "personId": annaID, "tags": []string{"vip"}}, 0, 200, "contactBasis"},
		{"pia", "relationship.create", map[string]any{"businessLineId": line, "personId": annaID}, 0, 409, "relationship_exists"},
		{"pia", "relationship.create", map[string]any{"businessLineId": hidden, "personId": annaID}, 0, 403, "business_line_forbidden"},
		{"pia", "relationship.create", map[string]any{"businessLineId": line, "personId": annaID, "organisationId": acmeID}, 0, 422, "invalid_input"},
		{"pia", "relationship.update", map[string]any{"relationshipId": hiddenRelID, "status": "active"}, 0, 404, "relationship_not_found"},
		{"pia", "relationship.delete", map[string]any{"relationshipId": hiddenRelID}, 0, 404, "relationship_not_found"},
		{"pia", "person.delete", map[string]any{"personId": annaID}, 0, 200, "deletedAt"},
		{"pia", "person.update", map[string]any{"personId": annaID, "title": "CEO"}, 0, 409, "person_deleted"},
		{"pia", "person.create", map[string]any{"name": "Anna", "emails": []string{"anna@example.com"}}, 0, 409, "person_deleted"},
		{"pia", "person.restore", map[string]any{"personId": annaID}, 0, 200, "changes"},
		{"pia", "organisation.delete", map[string]any{"organisationId": acmeID}, 0, 200, "deletedAt"},
		{"pia", "organisation.restore", map[string]any{"organisationId": acmeID}, 0, 200, "changes"},
	}
	for _, s := range steps {
		status, out := post(s.who, s.name, s.in, s.version)
		_, hasField := out[s.check]
		if status != s.status || (status == 200 && !hasField) || (status != 200 && out["code"] != s.check) {
			t.Errorf("%s by %s = %d %v; want %d with %s", s.name, s.who, status, out, s.status, s.check)
		}
	}

	// The relationship Pia made: updated, then deleted, over REST.
	p := e.person(t, pia, uuid.MustParse(annaID))
	if len(p.Relationships) != 1 {
		t.Fatalf("Anna's relationships %+v", p.Relationships)
	}
	r := p.Relationships[0].ID.String()
	if status, out := post("pia", "relationship.update", map[string]any{"relationshipId": r, "status": "customer"}, 1); status != 200 || out["status"] != "customer" {
		t.Errorf("relationship.update = %d %v", status, out)
	}
	if status, out := post("pia", "relationship.delete", map[string]any{"relationshipId": r}, 2); status != 200 || out["deletedAt"] == nil {
		t.Errorf("relationship.delete = %d %v", status, out)
	}
}

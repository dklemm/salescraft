package activity_test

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

// Every activity, note and activity type command over REST (E11: each command has a test per
// adapter): its route, its output, If-Match, and its expected outcomes as problems.
func TestActivityCommandsOverREST(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	_, hiddenP := e.newLine(t, c.owner, "Hidden")
	d := e.newDeal(t, c.owner, &c.p, "Partnership")
	hidden := e.newDeal(t, c.owner, &hiddenP, "Secret")
	colleague := e.newMember(t, c.ws, command.RoleMember)
	actors := map[string]*command.Actor{"owner": c.owner, "pia": c.member, "colleague": colleague}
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
	status, a := post("pia", "activity.create", map[string]any{"type": "call", "subject": "Intro", "dueAt": "2030-01-01T09:00:00Z", "dealId": d.ID}, 0)
	activityID, _ := a["id"].(string)
	if status != 200 || activityID == "" || a["due"] != "upcoming" || a["businessLineId"] != c.line.String() {
		t.Fatalf("activity.create = %d %v", status, a)
	}
	status, n := post("pia", "note.create", map[string]any{"body": "**Met** at the fair", "dealId": d.ID}, 0)
	noteID, _ := n["id"].(string)
	if status != 200 || noteID == "" {
		t.Fatalf("note.create = %d %v", status, n)
	}
	_, typ := post("owner", "activity_type.create", map[string]any{"key": "demo", "label": "Demo"}, 0)
	typeID, _ := typ["id"].(string)
	_, secret := post("owner", "activity.create", map[string]any{"type": "task", "subject": "Secret", "dueDate": "2030-01-01", "dealId": hidden.ID}, 0)
	secretID, _ := secret["id"].(string)
	none := uuid.Must(uuid.NewV7()).String()

	steps := []struct {
		who     string
		name    string
		in      any
		version int64
		status  int
		check   string // a field of the output, or the problem's code
	}{
		{"pia", "activity.create", map[string]any{"type": "Call", "subject": "X", "dueDate": "2030-01-01", "dealId": d.ID}, 0, 422, "invalid_input"},
		{"pia", "activity.create", map[string]any{"type": "call", "subject": "X\x00", "dueDate": "2030-01-01", "dealId": d.ID}, 0, 422, "invalid_input"},
		{"pia", "activity.create", map[string]any{"type": "call", "subject": "X", "dueDate": "2030-01-01", "body": "a\x00", "dealId": d.ID}, 0, 422, "invalid_input"},
		{"pia", "activity.create", map[string]any{"type": "call", "subject": "X", "dueDate": "2030-01-01"}, 0, 422, "invalid_input"},
		{"pia", "activity.create", map[string]any{"type": "call", "subject": "X", "dueDate": "2030-01-01", "dealId": hidden.ID}, 0, 404, "deal_not_found"},
		{"pia", "activity.create", map[string]any{"type": "lunch", "subject": "X", "dueDate": "2030-01-01", "dealId": d.ID}, 0, 404, "activity_type_not_found"},
		{"pia", "activity.update", map[string]any{"activityId": activityID, "subject": "Intro call"}, 1, 200, "changes"},
		{"pia", "activity.update", map[string]any{"activityId": activityID, "subject": "Late"}, 1, 409, "version_conflict"},
		{"pia", "activity.update", map[string]any{"activityId": secretID, "subject": "X"}, 0, 404, "activity_not_found"},
		{"pia", "activity.complete", map[string]any{"activityId": activityID, "next": map[string]any{"type": "email", "subject": "Follow up", "dueDate": "2030-01-02"}}, 2, 200, "next"},
		{"pia", "activity.reopen", map[string]any{"activityId": activityID}, 3, 200, "changes"},
		{"pia", "activity.delete", map[string]any{"activityId": activityID}, 4, 200, "deletedAt"},
		{"pia", "activity.update", map[string]any{"activityId": activityID, "subject": "X"}, 0, 409, "activity_deleted"},
		{"pia", "activity.restore", map[string]any{"activityId": activityID}, 5, 200, "changes"},
		{"pia", "note.update", map[string]any{"noteId": noteID, "body": "Met at the fair, again"}, 1, 200, "editedAt"},
		{"colleague", "note.update", map[string]any{"noteId": noteID, "body": "Mine now"}, 0, 403, "forbidden"},
		{"pia", "note.pin", map[string]any{"noteId": noteID, "pinned": true}, 2, 200, "pinned"},
		{"colleague", "note.delete", map[string]any{"noteId": noteID}, 0, 403, "forbidden"},
		{"pia", "note.delete", map[string]any{"noteId": noteID}, 3, 200, "deletedAt"},
		{"pia", "note.update", map[string]any{"noteId": noteID, "body": "X"}, 0, 409, "note_deleted"},
		{"pia", "note.restore", map[string]any{"noteId": noteID}, 4, 200, "changes"},
		{"pia", "note.update", map[string]any{"noteId": none, "body": "X"}, 0, 404, "note_not_found"},
		{"pia", "activity_type.create", map[string]any{"key": "lunch", "label": "Lunch"}, 0, 403, "forbidden"},
		{"owner", "activity_type.create", map[string]any{"key": "demo", "label": "Demo 2"}, 0, 409, "activity_type_key_taken"},
		{"owner", "activity_type.update", map[string]any{"activityTypeId": typeID, "label": "Product demo"}, 1, 200, "changes"},
		{"owner", "activity_type.archive", map[string]any{"activityTypeId": typeID}, 2, 200, "archivedAt"},
		{"pia", "activity.create", map[string]any{"type": "demo", "subject": "X", "dueDate": "2030-01-01", "dealId": d.ID}, 0, 409, "activity_type_archived"},
		{"owner", "activity_type.update", map[string]any{"activityTypeId": none, "label": "X"}, 0, 404, "activity_type_not_found"},
		// R-3.7.2: a duration on create is 1 to 1,440 minutes; 0 is refused, not taken as none.
		{"pia", "activity.create", map[string]any{"type": "call", "subject": "X", "dueDate": "2030-01-01", "durationMinutes": 0, "dealId": d.ID}, 0, 422, "invalid_input"},
		{"pia", "activity.create", map[string]any{"type": "call", "subject": "X", "dueDate": "2030-01-01", "durationMinutes": 1, "dealId": d.ID}, 0, 200, "id"},
	}
	for _, s := range steps {
		status, out := post(s.who, s.name, s.in, s.version)
		_, hasField := out[s.check]
		if status != s.status || (status == 200 && !hasField) || (status != 200 && out["code"] != s.check) {
			t.Errorf("%s by %s = %d %v; want %d with %s", s.name, s.who, status, out, s.status, s.check)
		}
	}
}

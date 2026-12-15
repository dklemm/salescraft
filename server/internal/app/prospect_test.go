package app

import (
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/contact"
	"github.com/chaordic-io/crm/server/internal/pipeline"
	"github.com/chaordic-io/crm/server/internal/prospect"
	"github.com/chaordic-io/crm/server/internal/workspace"
)

// The prospect list queries over REST (docs/SPEC.md R-3.11.5): GET /v1/prospect-lists with the
// members counted by status, and GET /v1/prospect-lists/{id}/members a status and a page at a time;
// an unknown list is 404 prospect_list_not_found, a status that is none 422.
func TestProspectListQueriesOverREST(t *testing.T) {
	sc := newSessionClient(t)
	owner, err := workspace.ActorFor(t.Context(), sc.st, sc.out.Workspace.ID, sc.out.Owner.ID)
	if err != nil {
		t.Fatal(err)
	}
	layer := command.NewLayer(sc.st, Commands(sc.svc))
	run := func(name string, in any) any {
		t.Helper()
		res, rerr := layer.Run(t.Context(), owner, name, in, command.Options{})
		if rerr != nil {
			t.Fatalf("%s: %v", name, rerr)
		}
		return res.Output
	}
	line, _ := run("business_line.create", workspace.CreateBusinessLineInput{Name: "Partners", PipelineTemplate: pipeline.TemplateGeneric}).(workspace.BusinessLine)
	l, _ := run("prospect_list.create", prospect.CreateListInput{BusinessLineID: line.ID, Name: "Zurich CFOs", Channel: command.ChannelEmail}).(prospect.ProspectList)
	var people []uuid.UUID
	for _, n := range []string{"Anna", "Bert", "Carl"} {
		p, _ := run("person.create", contact.CreatePersonInput{Name: n}).(contact.PersonCreated)
		people = append(people, p.ID)
	}
	run("prospect_list.add_members", prospect.AddMembersInput{ListID: l.ID, BusinessLineID: line.ID, Channel: command.ChannelEmail, PersonIDs: people})
	run("touch.log", prospect.LogTouchInput{BusinessLineID: line.ID, Channel: command.ChannelEmail, PersonID: &people[0], Summary: "Intro", ListID: &l.ID})

	status, body := sc.query("/v1/prospect-lists?businessLine=" + line.ID.String())
	lists := asList(body, "prospectLists")
	if status != http.StatusOK || len(lists) != 1 {
		t.Fatalf("lists: %d %v", status, body)
	}
	got, _ := lists[0].(map[string]any)
	counts, _ := got["counts"].(map[string]any)
	if got["name"] != "Zurich CFOs" || got["channel"] != "email" || counts["toContact"] != 2.0 || counts["contacted"] != 1.0 || counts["total"] != 3.0 {
		t.Errorf("list %v", got)
	}
	if status, body = sc.query("/v1/prospect-lists?businessLine=" + uuid.NewString()); status != http.StatusOK || len(asList(body, "prospectLists")) != 0 || body["prospectLists"] == nil {
		t.Errorf("another line's lists: %d %v", status, body)
	}

	base := "/v1/prospect-lists/" + l.ID.String() + "/members"
	status, body = sc.query(base + "?limit=2")
	members := asList(body, "members")
	if status != http.StatusOK || len(members) != 2 || body["nextCursor"] == nil {
		t.Fatalf("first page: %d %v", status, body)
	}
	if m, _ := members[0].(map[string]any); m["name"] != "Anna" || m["status"] != "contacted" || m["personId"] != people[0].String() {
		t.Errorf("member %v", m)
	}
	cursor, _ := body["nextCursor"].(string)
	if status, body = sc.query(base + "?limit=2&cursor=" + cursor); status != http.StatusOK || len(asList(body, "members")) != 1 || body["nextCursor"] != nil {
		t.Errorf("next page: %d %v", status, body)
	}
	if status, body = sc.query(base + "?status=to_contact"); status != http.StatusOK || len(asList(body, "members")) != 2 {
		t.Errorf("to contact: %d %v", status, body)
	}
	if status, body = sc.query(base + "?status=bounced"); status != http.StatusUnprocessableEntity {
		t.Errorf("a status that is none: %d %v", status, body)
	}
	if status, body = sc.query("/v1/prospect-lists/" + uuid.NewString() + "/members"); status != http.StatusNotFound || body["code"] != "prospect_list_not_found" {
		t.Errorf("an unknown list: %d %v", status, body)
	}
}

// Every status and channel field of the contract offers exactly prospect.Statuses and
// command.Channels, so a status or channel added to the domain is one the API accepts.
func TestProspectEnumTags(t *testing.T) {
	join := func(vals []string) string { return strings.Join(vals, ",") }
	var statuses, channels []string
	for _, s := range prospect.Statuses {
		statuses = append(statuses, string(s))
	}
	for _, c := range command.Channels {
		channels = append(channels, string(c))
	}
	want := map[reflect.Type]string{
		reflect.TypeFor[prospect.Status](): join(statuses),
		reflect.TypeFor[command.Channel](): join(channels),
	}
	found := 0
	for _, typ := range []reflect.Type{
		reflect.TypeFor[ProspectListMembersInput](), reflect.TypeFor[prospect.ProspectListMember](), reflect.TypeFor[prospect.SetMemberStatusInput](),
		reflect.TypeFor[prospect.ProspectList](), reflect.TypeFor[prospect.CreateListInput](), reflect.TypeFor[prospect.UpdateListInput](),
		reflect.TypeFor[prospect.AddMembersInput](), reflect.TypeFor[prospect.LogTouchInput](), reflect.TypeFor[prospect.LoggedTouch](),
	} {
		for f := range typ.Fields() {
			ft := f.Type
			if ft.Kind() == reflect.Pointer {
				ft = ft.Elem()
			}
			w, ok := want[ft]
			if !ok {
				continue
			}
			found++
			if got := f.Tag.Get("enum"); got != w {
				t.Errorf("%s.%s enum %q, want %q", typ.Name(), f.Name, got, w)
			}
		}
	}
	if found != 9 {
		t.Errorf("%d status and channel fields, want 9", found)
	}
}

package contact_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/contact"
)

// The kinds an attribution publishes in the API contract are exactly command.ActorKinds, the kinds the
// database accepts in every created_by, author and done_by column.
func TestAttributionKindEnumIsActorKinds(t *testing.T) {
	want := make([]string, len(command.ActorKinds))
	for i, k := range command.ActorKinds {
		want[i] = string(k)
	}
	got := enumTags("kind", reflect.TypeFor[contact.Attribution]())
	if tag := got["Attribution.Kind"]; tag != strings.Join(want, ",") {
		t.Errorf("Attribution.Kind enum %q, want %q", tag, strings.Join(want, ","))
	}
}

package activity

import (
	"reflect"
	"strings"
	"testing"

	"github.com/chaordic-io/crm/server/internal/command"
)

// The kinds a timeline's actor publishes in the API contract are exactly command.ActorKinds, the kinds
// an event row may record.
func TestActorKindEnumIsActorKinds(t *testing.T) {
	want := make([]string, len(command.ActorKinds))
	for i, k := range command.ActorKinds {
		want[i] = string(k)
	}
	f, ok := reflect.TypeFor[Actor]().FieldByName("Kind")
	if !ok {
		t.Fatal("no field Kind")
	}
	if got := f.Tag.Get("enum"); got != strings.Join(want, ",") {
		t.Errorf("Actor.Kind enum %q, want %q", got, strings.Join(want, ","))
	}
}

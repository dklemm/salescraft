package activity

import (
	"reflect"
	"strconv"
	"strings"
	"testing"
)

// The contract's claims of a timeline's first page match the code: planned and pinned hold at most
// maxPlanned each (docs/SPEC.md R-3.7.9).
func TestTimelineCapIsDocumented(t *testing.T) {
	typ := reflect.TypeFor[Timeline]()
	for _, field := range []string{"Planned", "Pinned"} {
		f, ok := typ.FieldByName(field)
		if !ok {
			t.Fatalf("no field %s", field)
		}
		if doc := f.Tag.Get("doc"); !strings.Contains(doc, "at most "+strconv.Itoa(maxPlanned)) {
			t.Errorf("%s: %q does not say at most %d", field, doc, maxPlanned)
		}
	}
}

package prospect_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/prospect"
)

// webRegisteredTypes is the web app's copy of RegisteredTypes, which names the labels of an
// activity_type_label_taken clash in the reader's message (docs/SPEC.md R-3.11.4).
const webRegisteredTypes = "../../../web/src/features/lists/registeredTypes.json"

// The web app's registered types are the server's: a label or a registered channel changed here and
// not there would have "Log touch" name labels that do not exist.
func TestRegisteredTypesMatchTheWebApp(t *testing.T) {
	data, err := os.ReadFile(filepath.FromSlash(webRegisteredTypes))
	if err != nil {
		t.Fatalf("read the web app's registered types: %v", err)
	}
	var web map[command.Channel]struct {
		Key   string `json:"key"`
		Label string `json:"label"`
	}
	if err := json.Unmarshal(data, &web); err != nil {
		t.Fatalf("parse the web app's registered types: %v", err)
	}
	got := map[command.Channel]prospect.RegisteredType{}
	for c, r := range web {
		got[c] = prospect.RegisteredType{Key: r.Key, Label: r.Label}
	}
	if !reflect.DeepEqual(got, prospect.RegisteredTypes) {
		t.Errorf("web/src/features/lists/registeredTypes.json = %v, want the server's RegisteredTypes %v", got, prospect.RegisteredTypes)
	}
}

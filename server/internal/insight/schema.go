package insight

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"sync"

	"github.com/danielgtaylor/huma/v2"

	"github.com/chaordic-io/crm/server/internal/command"
)

// schemas checks a suggestion's input against the JSON Schema of its command's input, as the REST
// adapter checks a command's body (docs/SPEC.md R-3.13.8): the rules of the input's tags (required
// fields, lengths, enums, patterns) that its Validate does not repeat. A value the schema admits but the
// type cannot hold (a malformed uuid) is refused when the input is decoded (checkSuggestion).
type schemas struct {
	mu       sync.Mutex
	registry huma.Registry
	byType   map[reflect.Type]*huma.Schema
}

func newSchemas() *schemas {
	return &schemas{
		registry: huma.NewMapRegistry("#/components/schemas/", huma.DefaultSchemaNamer),
		byType:   map[reflect.Type]*huma.Schema{},
	}
}

// schema is the input type's schema, made once: huma's registry is not safe for concurrent use while
// it makes schemas, so making them is serialised; validating only reads them.
func (s *schemas) schema(typ reflect.Type) *huma.Schema {
	s.mu.Lock()
	defer s.mu.Unlock()
	if sc, ok := s.byType[typ]; ok {
		return sc
	}
	sc := s.registry.Schema(typ, true, "")
	s.byType[typ] = sc
	return sc
}

// errNotAnObject: a suggestion's input that is not a JSON object.
var errNotAnObject = errors.New("the input is not a JSON object")

// validate refuses an input that is not a JSON object of the command's input schema, naming the first
// problems.
func (s *schemas) validate(cmd command.Command, input json.RawMessage) error {
	var parsed any
	if err := json.Unmarshal(input, &parsed); err != nil {
		return errNotAnObject
	}
	if _, ok := parsed.(map[string]any); !ok {
		return errNotAnObject
	}
	sc := s.schema(cmd.InputType())
	s.mu.Lock() // Validate resolves references through the registry
	defer s.mu.Unlock()
	res := &huma.ValidateResult{}
	huma.Validate(s.registry, sc, huma.NewPathBuffer([]byte("input"), len("input")), huma.ModeWriteToServer, parsed, res)
	if len(res.Errors) == 0 {
		return nil
	}
	msgs := make([]string, 0, min(len(res.Errors), maxSchemaErrors))
	for _, e := range res.Errors[:min(len(res.Errors), maxSchemaErrors)] {
		if d, ok := errors.AsType[*huma.ErrorDetail](e); ok {
			msgs = append(msgs, d.Location+": "+d.Message) // without the value, which huma prints as Go would
			continue
		}
		msgs = append(msgs, e.Error())
	}
	return errors.New(strings.Join(msgs, "; "))
}

// maxSchemaErrors is the most schema problems a refusal names.
const maxSchemaErrors = 5

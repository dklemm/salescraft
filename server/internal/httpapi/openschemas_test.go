package httpapi

import (
	"net/http"
	"reflect"
	"testing"

	"github.com/danielgtaylor/huma/v2"
	"github.com/go-chi/chi/v5"
)

type sharedPart struct {
	Name string `json:"name"`
}

type openReq struct {
	Shared sharedPart `json:"shared"`
}

type outOnly struct {
	ID string `json:"id"`
}

type openResp struct {
	Shared sharedPart `json:"shared"`
	Out    outOnly    `json:"out"`
	Inline struct {
		Count int `json:"count"`
	} `json:"inline"`
}

// Response-only schemas, and objects written inside them, are published open so fields can be added
// compatibly; a schema any request uses stays closed, so unknown input stays refused (decision "API
// responses are open objects; requests stay closed").
func TestOpenResponseSchemas(t *testing.T) {
	api := newAPI(chi.NewRouter())
	reg := api.OpenAPI().Components.Schemas
	api.OpenAPI().AddOperation(&huma.Operation{
		OperationID: "probe", Method: http.MethodPost, Path: "/probe",
		RequestBody: &huma.RequestBody{Content: map[string]*huma.MediaType{
			"application/json": {Schema: reg.Schema(reflect.TypeFor[openReq](), true, "")},
		}},
		Responses: map[string]*huma.Response{"200": {Content: map[string]*huma.MediaType{
			"application/json": {Schema: reg.Schema(reflect.TypeFor[openResp](), true, "")},
		}}},
	})
	openResponseSchemas(api.OpenAPI())
	closed := func(name string) bool {
		s := reg.Map()[name]
		if s == nil {
			t.Fatalf("no schema %s", name)
		}
		b, ok := s.AdditionalProperties.(bool)
		return ok && !b
	}
	if !closed("OpenReq") || !closed("SharedPart") {
		t.Error("a schema a request uses was opened")
	}
	if closed("OpenResp") || closed("OutOnly") {
		t.Error("a response-only schema stayed closed")
	}
	if b, ok := reg.Map()["OpenResp"].Properties["inline"].AdditionalProperties.(bool); ok && !b {
		t.Error("an object written inside a response schema stayed closed")
	}
}

package httpapi

import (
	"strings"

	"github.com/danielgtaylor/huma/v2"
)

// openResponseSchemas lets the published response schemas grow: huma closes every object schema with
// `additionalProperties: false`, which makes each field added to a response a breaking change for a
// client that validates against the document (oasdiff's response-*-property-added). Clients must ignore
// fields they don't know (docs/SPEC.md §4.2), so the document leaves response objects open. A schema that
// any request body or parameter uses stays closed, so the server still refuses unknown input fields; the
// server validates requests against its own registry, not this document, so this changes only what is
// published. Decision: "API responses are open objects; requests stay closed".
func openResponseSchemas(o *huma.OpenAPI) {
	reg := o.Components.Schemas
	input, output := map[string]bool{}, map[string]bool{}
	var inline []*huma.Schema
	for _, item := range o.Paths {
		for _, op := range []*huma.Operation{item.Get, item.Put, item.Post, item.Delete, item.Patch} {
			if op == nil {
				continue
			}
			for _, p := range op.Parameters {
				if p != nil {
					refs(reg, p.Schema, input)
				}
			}
			if op.RequestBody != nil {
				for _, mt := range op.RequestBody.Content {
					refs(reg, mt.Schema, input)
				}
			}
			for _, resp := range op.Responses {
				for _, mt := range resp.Content {
					refs(reg, mt.Schema, output)
					inline = append(inline, mt.Schema)
				}
			}
		}
	}
	for name := range output {
		if !input[name] {
			open(reg.Map()[name])
		}
	}
	for _, s := range inline {
		open(s)
	}
}

// refs records the names of the component schemas s refers to, directly or through its parts.
func refs(reg huma.Registry, s *huma.Schema, seen map[string]bool) {
	each(s, func(p *huma.Schema) {
		name := strings.TrimPrefix(p.Ref, "#/components/schemas/")
		if !seen[name] {
			seen[name] = true
			refs(reg, reg.Map()[name], seen)
		}
	})
}

// open removes `additionalProperties: false` from s and the objects written inside it; the schemas it
// refers to are opened (or not) on their own.
func open(s *huma.Schema) {
	if s == nil || s.Ref != "" {
		return
	}
	if b, ok := s.AdditionalProperties.(bool); ok && !b {
		s.AdditionalProperties = nil
	}
	for _, p := range parts(s) {
		open(p)
	}
}

// each calls ref for every schema reference in s and the schemas written inside it.
func each(s *huma.Schema, ref func(*huma.Schema)) {
	if s == nil {
		return
	}
	if s.Ref != "" {
		ref(s)
		return
	}
	for _, p := range parts(s) {
		each(p, ref)
	}
}

// parts are the schemas written inside s: properties, items, additional properties and compositions.
func parts(s *huma.Schema) []*huma.Schema {
	out := make([]*huma.Schema, 0, len(s.Properties)+2)
	for _, p := range s.Properties {
		out = append(out, p)
	}
	out = append(out, s.Items)
	if a, ok := s.AdditionalProperties.(*huma.Schema); ok {
		out = append(out, a)
	}
	out = append(out, s.AllOf...)
	out = append(out, s.AnyOf...)
	return append(out, s.OneOf...)
}

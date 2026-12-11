package api

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
)

// document is the part of an OpenAPI 3.1 document the tests read.
type document struct {
	OpenAPI string `json:"openapi"`
	Servers []struct {
		URL string `json:"url"`
	} `json:"servers"`
	Paths      map[string]map[string]operation `json:"paths"`
	Components struct {
		Schemas   map[string]*schema   `json:"schemas"`
		Responses map[string]*response `json:"responses"`
	} `json:"components"`
}

type operation struct {
	Responses map[string]*response `json:"responses"`
}

type response struct {
	Ref     string `json:"$ref"`
	Content map[string]struct {
		Schema *schema `json:"schema"`
	} `json:"content"`
}

// response returns the response of op for status, following a $ref into
// the document's components.
func (d *document) response(op operation, status string) (*response, bool) {
	r, ok := op.Responses[status]
	if ok && r.Ref != "" {
		r, ok = d.Components.Responses[strings.TrimPrefix(r.Ref, "#/components/responses/")]
	}
	return r, ok
}

// schema is the subset of JSON Schema the document uses.
type schema struct {
	Ref                  string             `json:"$ref"`
	Type                 string             `json:"type"`
	Enum                 []string           `json:"enum"`
	Properties           map[string]*schema `json:"properties"`
	Required             []string           `json:"required"`
	AdditionalProperties *additional        `json:"additionalProperties"`
	Items                *schema            `json:"items"`
}

// additional is the value of additionalProperties: false, true, or the
// schema every further property must match.
type additional struct {
	allowed bool
	schema  *schema
}

func (a *additional) UnmarshalJSON(b []byte) error {
	if err := json.Unmarshal(b, &a.allowed); err == nil {
		return nil
	}
	a.allowed = true
	return json.Unmarshal(b, &a.schema)
}

func openAPIDoc(t *testing.T) *document {
	t.Helper()
	var doc document
	if err := json.Unmarshal(openAPI, &doc); err != nil {
		t.Fatalf("embedded OpenAPI document: %v", err)
	}
	return &doc
}

// validate reports where v does not match s.
func (d *document) validate(t *testing.T, at string, s *schema, v any) {
	t.Helper()
	if s.Ref != "" {
		name := strings.TrimPrefix(s.Ref, "#/components/schemas/")
		ref, ok := d.Components.Schemas[name]
		if !ok {
			t.Fatalf("%s: unresolved $ref %s", at, s.Ref)
		}
		d.validate(t, at, ref, v)
		return
	}
	switch s.Type {
	case "object":
		obj, ok := v.(map[string]any)
		if !ok {
			t.Errorf("%s: %v is not an object", at, v)
			return
		}
		for _, r := range s.Required {
			if _, ok := obj[r]; !ok {
				t.Errorf("%s: required property %q missing", at, r)
			}
		}
		for k, pv := range obj {
			ps, ok := s.Properties[k]
			if !ok {
				switch ap := s.AdditionalProperties; {
				case ap != nil && !ap.allowed:
					t.Errorf("%s: undocumented property %q", at, k)
				case ap != nil && ap.schema != nil:
					d.validate(t, at+"."+k, ap.schema, pv)
				}
				continue
			}
			d.validate(t, at+"."+k, ps, pv)
		}
	case "array":
		arr, ok := v.([]any)
		if !ok {
			t.Errorf("%s: %v is not an array", at, v)
			return
		}
		for i, e := range arr {
			d.validate(t, fmt.Sprintf("%s[%d]", at, i), s.Items, e)
		}
	case "string":
		str, ok := v.(string)
		if !ok {
			t.Errorf("%s: %v is not a string", at, v)
			return
		}
		if len(s.Enum) > 0 && !slices.Contains(s.Enum, str) {
			t.Errorf("%s: %q is not one of %v", at, str, s.Enum)
		}
	case "number":
		if _, ok := v.(float64); !ok {
			t.Errorf("%s: %v is not a number", at, v)
		}
	case "integer":
		if f, ok := v.(float64); !ok || f != float64(int64(f)) {
			t.Errorf("%s: %v is not an integer", at, v)
		}
	case "boolean":
		if _, ok := v.(bool); !ok {
			t.Errorf("%s: %v is not a boolean", at, v)
		}
	default:
		t.Errorf("%s: schema type %q not supported by the test", at, s.Type)
	}
}

// checkRefs reports every $ref in node that does not resolve in root.
func checkRefs(t *testing.T, root, node any, at string) {
	t.Helper()
	switch n := node.(type) {
	case map[string]any:
		if ref, ok := n["$ref"].(string); ok {
			var cur any = root
			for _, part := range strings.Split(strings.TrimPrefix(ref, "#/"), "/") {
				m, ok := cur.(map[string]any)
				if !ok {
					cur = nil
					break
				}
				cur = m[part]
			}
			if cur == nil {
				t.Errorf("%s: $ref %s does not resolve", at, ref)
			}
		}
		for k, v := range n {
			checkRefs(t, root, v, at+"/"+k)
		}
	case []any:
		for i, v := range n {
			checkRefs(t, root, v, fmt.Sprintf("%s/%d", at, i))
		}
	}
}

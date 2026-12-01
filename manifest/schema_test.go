package manifest

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"gopkg.in/yaml.v3"
)

const schemaFile = "manifold.schema.json"

func loadSchemaDoc(t *testing.T) map[string]any {
	t.Helper()
	raw, err := os.ReadFile(schemaFile)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	return doc
}

// yamlKeys are the keys a struct type takes in YAML, from its yaml tags.
func yamlKeys(typ reflect.Type) map[string]reflect.Type {
	out := map[string]reflect.Type{}
	for i := range typ.NumField() {
		f := typ.Field(i)
		name, _, _ := strings.Cut(f.Tag.Get("yaml"), ",")
		if name == "-" || !f.IsExported() {
			continue
		}
		out[name] = f.Type
	}
	return out
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// objectSchema follows $ref, items and oneOf to the object schema describing a struct.
func objectSchema(t *testing.T, doc, s map[string]any) map[string]any {
	t.Helper()
	if ref, ok := s["$ref"].(string); ok {
		name := strings.TrimPrefix(ref, "#/$defs/")
		return objectSchema(t, doc, doc["$defs"].(map[string]any)[name].(map[string]any))
	}
	if items, ok := s["items"].(map[string]any); ok {
		return objectSchema(t, doc, items)
	}
	if one, ok := s["oneOf"].([]any); ok {
		for _, o := range one {
			if o.(map[string]any)["type"] == "object" {
				return o.(map[string]any)
			}
		}
	}
	return s
}

// TestSchemaInSync checks manifold.schema.json describes exactly the keys the parser takes, at
// every level, and that every object in it rejects unknown keys as the parser does.
func TestSchemaInSync(t *testing.T) {
	doc := loadSchemaDoc(t)
	var walk func(where string, typ reflect.Type, s map[string]any)
	walk = func(where string, typ reflect.Type, s map[string]any) {
		s = objectSchema(t, doc, s)
		if s["additionalProperties"] != false {
			t.Errorf("%s: the schema allows unknown keys; the parser does not", where)
		}
		props, _ := s["properties"].(map[string]any)
		keys := yamlKeys(typ)
		if got, want := sortedKeys(props), sortedKeys(keys); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: schema keys %v, parser keys %v", where, got, want)
		}
		for k, ft := range keys {
			for ft.Kind() == reflect.Pointer || ft.Kind() == reflect.Slice {
				ft = ft.Elem()
			}
			if ft.Kind() == reflect.Struct && props[k] != nil {
				walk(where+"."+k, ft, props[k].(map[string]any))
			}
		}
	}
	walk("manifold.yaml", reflect.TypeFor[Manifest](), doc)
}

func compileSchema(t *testing.T) *jsonschema.Schema {
	t.Helper()
	raw, err := os.ReadFile(schemaFile)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	c := jsonschema.NewCompiler()
	if err := c.AddResource(schemaFile, doc); err != nil {
		t.Fatal(err)
	}
	s, err := c.Compile(schemaFile)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// asJSON is a YAML document as the JSON value the schema validates.
func asJSON(t *testing.T, y []byte) any {
	t.Helper()
	var v any
	if err := yaml.Unmarshal(y, &v); err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	out, err := jsonschema.UnmarshalJSON(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// TestSchemaAgreesWithParser validates every fixture manifest and Manifold's own against the
// schema, and checks the schema refuses what the parser refuses for its shape.
func TestSchemaAgreesWithParser(t *testing.T) {
	s := compileSchema(t)
	good, err := filepath.Glob(filepath.Join("testdata", "repo", "cmd", "*", FileName))
	if err != nil || len(good) == 0 {
		t.Fatalf("no fixtures: %v", err)
	}
	good = append(good, filepath.Join("..", "cmd", "manifold", FileName))
	for _, f := range good {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := Parse(raw); err != nil {
			t.Errorf("%s: the parser refuses it: %v", f, err)
		}
		if err := s.Validate(asJSON(t, raw)); err != nil {
			t.Errorf("%s: the schema refuses it: %v", f, err)
		}
	}
	for _, bad := range []string{
		"app: a\nmodule: [x]\n",
		"title: A\n",
		"app: a\nauth: off\n",
		"app: a\nmodules: {core: none, add: [x]}\n",
		"app: a\nmodules: {remove: [{id: files}]}\n",
		"app: a\nmodules: {add: [{id: x, path: y}]}\n",
		"app: a\nmenu: {pins: [{view: v, icon: i}]}\n",
		"app: a\nmenu: {groups: [{id: g, title: G}]}\n",
	} {
		if _, err := Parse([]byte(bad)); err == nil {
			t.Errorf("the parser takes %q", bad)
		}
		if err := s.Validate(asJSON(t, []byte(bad))); err == nil {
			t.Errorf("the schema takes %q", bad)
		}
	}
}

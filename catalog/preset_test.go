package catalog

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
)

func readTestdata(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestParsePreset(t *testing.T) {
	p, err := ParsePreset(readTestdata(t, "desk.preset.yaml"), "dir-name")
	if err != nil {
		t.Fatal(err)
	}
	if p.ID != "surface-desk" || p.Version != "0.1.0" || p.Description != "A Surface desk app with a starter module" || p.LayerOnly {
		t.Errorf("preset: %+v", p)
	}
	if !reflect.DeepEqual(p.Composes, []string{"surface-ui", "agent-dir"}) {
		t.Errorf("composes: %v", p.Composes)
	}
	want := []Input{
		{Name: "kind", Type: "enum", Default: "desk", Enum: []string{"desk"}},
		{Name: "repo_name", Type: "string", Required: true, Description: "Repository, binary and app name"},
		{Name: "title", Type: "string", Default: "", Description: "How a person reads the app's name"},
		{Name: "port", Type: "string", Default: "8300"},
		{Name: "handler_http", Type: "bool", Default: false, Description: "Register an HTTP route."},
		{Name: "workers", Type: "int", Default: 4},
	}
	if !reflect.DeepEqual(p.Inputs, want) {
		t.Errorf("inputs:\n got %#v\nwant %#v", p.Inputs, want)
	}
	if got := p.RequiredInputs(); !reflect.DeepEqual(got, []string{"repo_name"}) {
		t.Errorf("required: %v", got)
	}
	// An empty-string default is a default, and is kept in the JSON; no default is left out.
	b, _ := json.Marshal(p.Inputs)
	if !strings.Contains(string(b), `{"name":"title","type":"string","required":false,"default":"","description":`) ||
		!strings.Contains(string(b), `{"name":"repo_name","type":"string","required":true,"description":`) ||
		!strings.Contains(string(b), `"default":false`) {
		t.Errorf("json: %s", b)
	}
}

func TestParsePresetLayer(t *testing.T) {
	p, err := ParsePreset(readTestdata(t, "layer.preset.yaml"), "go-layer")
	if err != nil {
		t.Fatal(err)
	}
	// No id: the directory's name. A version written 1.0 stays "1.0". A bare compose id.
	if p.ID != "go-layer" || p.Version != "1.0" || !p.LayerOnly || !reflect.DeepEqual(p.Composes, []string{"go-baseline"}) {
		t.Errorf("preset: %+v", p)
	}
	if len(p.Inputs) != 1 || p.Inputs[0].Type != "string" || !reflect.DeepEqual(p.Inputs[0].Enum, []string{"MIT", "Apache-2.0"}) || !p.Inputs[0].Required {
		t.Errorf("inputs: %+v", p.Inputs)
	}
}

func TestParsePresetErrors(t *testing.T) {
	if _, err := ParsePreset(readTestdata(t, "broken.preset.yaml"), "x"); err == nil {
		t.Error("a broken preset.yaml parsed")
	}
	if _, err := ParsePreset([]byte("description: no id\n"), ""); err == nil {
		t.Error("a preset with no id and no directory parsed")
	}
	p, err := ParsePreset([]byte("id: bare\n"), "x")
	if err != nil || p.Composes == nil || p.Inputs == nil {
		t.Errorf("a bare preset: %+v %v (composes and inputs must be [] in JSON, not null)", p, err)
	}
}

func TestSubstrateRef(t *testing.T) {
	for in, want := range map[string]string{
		"v0.1.1-0.20261129211305-786189ce2e4c": "786189ce2e4c",
		"v0.0.0-20261129211305-786189ce2e4c":   "786189ce2e4c",
		"v0.2.0":                               "v0.2.0",
		"":                                     "main",
	} {
		if got := SubstrateRef(in); got != want {
			t.Errorf("SubstrateRef(%q) = %q, want %q", in, got, want)
		}
	}
}

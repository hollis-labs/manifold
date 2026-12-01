package inventory

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const projectYAML = `kind: cerberus-project/v1
project: {id: desk}
resources:
  - id: desk
    name: Desk
    type: process
    tags: [desk, surface]
    config:
      command: ["/opt/bin/desk", "serve"]
      url: http://127.0.0.1:8300/
  - id: desk-worker
    config:
      command: desk-worker --flag
`

func TestParseCerberus(t *testing.T) {
	list, err := ParseCerberusList([]byte(`[{"id":"desk","status":"running","url":"http://127.0.0.1:8300/","tags":["surface"]},{"id":""}]`))
	if err != nil || len(list) != 1 || list[0].Status != "running" || list[0].Tags[0] != "surface" {
		t.Errorf("list: %+v %v", list, err)
	}
	if wrapped, err := ParseCerberusList([]byte(`{"resources":[{"id":"x"}]}`)); err != nil || len(wrapped) != 1 {
		t.Errorf("wrapped: %+v %v", wrapped, err)
	}
	if _, err := ParseCerberusList([]byte(`nope`)); err == nil {
		t.Error("not JSON: no error")
	}
	rs, err := ParseCerberusProject([]byte(projectYAML))
	if err != nil {
		t.Fatal(err)
	}
	want := []Resource{
		{ID: "desk", Name: "Desk", Type: "process", Tags: []string{"desk", "surface"}, URL: "http://127.0.0.1:8300/", Binary: "desk"},
		{ID: "desk-worker", Binary: "desk-worker"},
	}
	if !reflect.DeepEqual(rs, want) {
		t.Errorf("project:\n%+v\nwant\n%+v", rs, want)
	}
	if _, err := ParseCerberusProject([]byte("kind: something/v1\n")); err == nil {
		t.Error("another kind: no error")
	}
}

// The list command gives status, the project files the binary; they merge by id.
func TestReadCerberus(t *testing.T) {
	dir := t.TempDir()
	list := filepath.Join(dir, "list.json")
	if err := os.WriteFile(list, []byte(`[{"id":"desk","status":"running","url":"http://127.0.0.1:8300/"},{"id":"other","status":"stopped"}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "desk"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "desk", "desk.cerberus.yaml"), []byte(projectYAML), 0o600); err != nil {
		t.Fatal(err)
	}
	cb, err := ReadCerberus(context.Background(), "cat "+list, filepath.Join(dir, "*", "desk.cerberus.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if len(cb.Resources) != 3 {
		t.Fatalf("resources: %+v", cb.Resources)
	}
	d := cb.Resources[0]
	if d.ID != "desk" || d.Status != "running" || d.Binary != "desk" || len(d.Tags) != 2 {
		t.Errorf("desk: %+v", d)
	}
	if !strings.Contains(cb.From, "2 resources from "+CerberusListEnv) || !strings.Contains(cb.From, "1 project files") {
		t.Errorf("from: %q", cb.From)
	}
	if _, err := ReadCerberus(context.Background(), "false", ""); err == nil || !strings.Contains(err.Error(), CerberusListEnv) {
		t.Errorf("a failing list command: %v", err)
	}
}

func TestCerberusFromEnv(t *testing.T) {
	t.Setenv(CerberusListEnv, "")
	t.Setenv(CerberusProjectsEnv, "")
	if CerberusFromEnv() != nil {
		t.Error("unset: not nil")
	}
	t.Setenv(CerberusProjectsEnv, filepath.Join(t.TempDir(), "*.yaml"))
	if CerberusFromEnv() == nil {
		t.Error("set: nil")
	}
}

// An entry of the instances file wins over the resource it names (by name or URL).
func TestPlanInstancesOverride(t *testing.T) {
	apps := []App{{ID: "desk", Key: "acme/desk:cmd/desk/manifold.yaml", Kind: KindApp, Deploy: &DeployInfo{App: "desk"}}}
	res := []Resource{
		{ID: "desk", Status: "running", URL: "http://127.0.0.1:8300/"},
		{ID: "desk-2", Status: "running", URL: "http://127.0.0.1:8301/"},
	}
	file := []InstanceConfig{
		{App: "desk", Name: "desk", URL: "https://desk.example.test"},
		{App: "desk", Name: "by-url", URL: "http://127.0.0.1:8301"},
		{App: "desk", Name: "extra", URL: "http://127.0.0.1:8302"},
	}
	plan := planInstances(res, file, apps, nil, DefaultCerberusTag)
	if len(plan) != 3 {
		t.Fatalf("plan: %+v", plan)
	}
	for i, want := range []struct{ name, url, resource string }{
		{"desk", "https://desk.example.test", "desk"},
		{"by-url", "http://127.0.0.1:8301", "desk-2"},
		{"extra", "http://127.0.0.1:8302", ""},
	} {
		p := plan[i]
		if !p.probe || p.cfg.Name != want.name || p.cfg.URL != want.url || p.inst.Source != SourceInstancesFile || p.inst.Resource != want.resource {
			t.Errorf("plan[%d]: %+v", i, p)
		}
	}
}

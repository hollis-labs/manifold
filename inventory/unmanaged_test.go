package inventory

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// mapRead reads from a map, as the scan reads blobs.
func mapRead(files map[string]string) ([]string, ReadFunc) {
	var paths []string
	for p := range files {
		paths = append(paths, p)
	}
	return paths, func(_ context.Context, p string) ([]byte, error) {
		s, ok := files[p]
		if !ok {
			return nil, errors.New("no file " + p)
		}
		return []byte(s), nil
	}
}

const surfaceMain = "package main\n\nimport \"github.com/hollis-labs/surface/app\"\n\nfunc main() { app.Main() }\n"

func TestDetectUnmanaged(t *testing.T) {
	for _, tc := range []struct {
		name  string
		files map[string]string
		want  string // a reason contains it; "" for none
	}{
		{"surface in go.mod and a main importing surface/app", map[string]string{
			"go.mod":          "module example.com/x\n\nrequire github.com/hollis-labs/surface v0.28.1\n",
			"cmd/x/main.go":   surfaceMain,
			"cmd/x/x_test.go": "package main",
		}, "go.mod requires github.com/hollis-labs/surface v0.28.1, and cmd/x/main.go (package main) imports github.com/hollis-labs/surface/app"},
		{"surface in a go.mod block and a cmd file importing surface/app", map[string]string{
			"go.mod":       "module example.com/x\n\nrequire (\n\tgithub.com/hollis-labs/surface v0.28.1\n\tgithub.com/hollis-labs/substrate v0.1.0\n)\n",
			"cmd/x/run.go": surfaceMain,
		}, "requires github.com/hollis-labs/surface v0.28.1, and cmd/x/run.go"},
		{"substrate only: a service, not a Surface app", map[string]string{
			"go.mod":       "module example.com/x\n\nrequire github.com/hollis-labs/substrate v0.1.0\n",
			"cmd/x/run.go": surfaceMain,
		}, ""},
		{"surface in go.mod, no main that runs an app", map[string]string{
			"go.mod":  "module example.com/x\n\nrequire github.com/hollis-labs/surface v0.28.1\n",
			"main.go": "package main\n\nimport \"fmt\"\n\nfunc main() { fmt.Println() }\n",
			"lib.go":  surfaceMain, // not a main.go nor in cmd/<name>/
		}, ""},
		{"a main importing surface/app, no Surface in go.mod", map[string]string{
			"go.mod":  "module example.com/x\n",
			"main.go": surfaceMain,
		}, ""},
		{"folio from a Surface preset", map[string]string{
			".folio.yaml": "presets:\n  - id: agent-dir\n  - id: surface-desk\n",
		}, ".folio.yaml was rendered from the surface-desk preset"},
		{"folio from another preset", map[string]string{
			".folio.yaml": "presets:\n  - id: go-service\n",
		}, ""},
		{"a fleet-deploy descriptor alone: an ordinary service", map[string]string{
			"deploy.yaml": "schema: fleet-deploy/v1\napp: x\n",
			"go.mod":      "module example.com/x\n\nrequire github.com/hollis-labs/substrate v0.1.0\n",
			"main.go":     "package main\n\nfunc main() {}\n",
		}, ""},
		{"a fleet-deploy descriptor supports a Surface sign", map[string]string{
			"deploy.yaml":  "schema: fleet-deploy/v1\napp: x\n",
			"package.json": `{"dependencies":{"@hollis-labs/surface-page":"0.28.1"}}`,
		}, "package.json depends on @hollis-labs/surface-page 0.28.1\nand it is deployed: deploy.yaml is a fleet-deploy/v1 descriptor"},
		{"another deploy.yaml", map[string]string{
			"deploy.yaml": "schema: something-else\n",
		}, ""},
		{"surface-page in package.json", map[string]string{
			"web/package.json": `{"dependencies":{"@hollis-labs/surface-page":"0.28.1"}}`,
		}, "web/package.json depends on @hollis-labs/surface-page 0.28.1"},
		{"surface-page only under node_modules", map[string]string{
			"node_modules/x/package.json": `{"dependencies":{"@hollis-labs/surface-page":"0.28.1"}}`,
		}, ""},
		{"nothing", map[string]string{"README.md": "hi"}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			paths, read := mapRead(tc.files)
			reasons, errs := DetectUnmanaged(context.Background(), paths, read)
			if len(errs) != 0 {
				t.Errorf("errors: %v", errs)
			}
			got := strings.Join(reasons, "\n")
			if tc.want == "" && got != "" {
				t.Errorf("reasons %q, want none", got)
			}
			if tc.want != "" && !strings.Contains(got, tc.want) {
				t.Errorf("reasons %q, want one with %q", got, tc.want)
			}
		})
	}
}

// The addendum's done-checks: a repository with Surface in go.mod and no manifest is listed as
// unmanaged with its reason, and a running Cerberus resource that looks like an app and has no
// manifest is listed as an instance with no manifest. Resources that match an app become its
// instances; each app is checked by the shape function.
func TestBuildUnmanagedAndCerberus(t *testing.T) {
	f := &fakeWeb{t: t, routes: map[string]fakeResp{}, lenient: true} // the line's routes are left out
	f.add(gh+"/orgs/lab/repos?type=all&per_page=100", fakeResp{body: `[` +
		`{"name":"surfaced","full_name":"lab/surfaced","default_branch":"main","html_url":"https://github.test/lab/surfaced"},` +
		`{"name":"plain","full_name":"lab/plain","default_branch":"main"},` +
		`{"name":"svc","full_name":"lab/svc","default_branch":"main"},` +
		`{"name":"app","full_name":"lab/app","default_branch":"main"}]`})
	f.repo("lab/surfaced", "main", deskSHA, []treeFile{
		{"go.mod", "module example.com/surfaced\n\ngo 1.26.11\n\nrequire github.com/hollis-labs/surface v0.28.1\n"},
		{"cmd/surfaced/main.go", surfaceMain},
	})
	f.repo("lab/plain", "main", otherSHA, []treeFile{{"README.md", "nothing here"}, {"go.mod", "module example.com/plain\n"}})
	// lab/svc: an ordinary deployed service, not a desk app.
	f.repo("lab/svc", "main", "4444444444444444444444444444444444444444", []treeFile{
		{"deploy.yaml", "schema: fleet-deploy/v1\napp: svc\n"},
		{"go.mod", "module example.com/svc\n\nrequire github.com/hollis-labs/substrate v0.1.0\n"},
		{"cmd/svc/main.go", "package main\n\nfunc main() {}\n"},
	})
	f.repo("lab/app", "main", surfSHA, []treeFile{
		{"cmd/app/manifold.yaml", "app: app\nmodules:\n  core: none\n  reason: test\n  add: [app]\n"},
		{"go.mod", "module example.com/app\n"},
		{"modules/app/app.go", "package app"},
		{"deploy.yaml", "schema: fleet-deploy/v1\napp: app\ntargets:\n  - id: t\n    binary: app\n    restart: [{via: cerberus, resource: app-svc}]\n"},
	})
	f.json(gh+"/repos/lab/app/actions/runs?branch=main&per_page=1", map[string]any{"workflow_runs": []any{}})
	f.add(gh+"/repos/lab/app/pulls?state=open&per_page=100", fakeResp{body: `[]`})
	f.add("http://127.0.0.1:8400/api/version", fakeResp{body: `{"app_revision":"` + surfSHA + `"}`})
	f.add("http://127.0.0.1:8401/api/version", fakeResp{body: `{"app_revision":"x","surface_go_version":"v0.28.1"}`})
	f.add("http://127.0.0.1:8403/api/version", fakeResp{body: `{"version":"1.0"}`})
	f.add("http://127.0.0.1:8402/api/version", fakeResp{status: 401})

	cfg := testConfig(t, f)
	cfg.Orgs, cfg.InstancesFile = []string{"lab"}, "-"
	var shaped []string
	cfg.Shape = func(_ context.Context, in ShapeInput) *Shape {
		shaped = append(shaped, in.App.Key)
		if len(in.Paths) != 4 {
			t.Errorf("shape paths: %v", in.Paths)
		}
		if raw, err := in.Read(context.Background(), "deploy.yaml"); err != nil || !strings.Contains(string(raw), "app-svc") {
			t.Errorf("shape read: %q %v", raw, err)
		}
		return &Shape{Status: ShapeWarn, Findings: []Finding{{ID: "x", Severity: ShapeWarn, Message: "m"}}}
	}
	cfg.Cerberus = func(context.Context) (Cerberus, error) {
		return Cerberus{From: "test", Resources: []Resource{
			{ID: "app-svc", Status: "running", URL: "http://127.0.0.1:8400/"},
			{ID: "app-old", Status: "stopped", Binary: "app"},
			{ID: "stray", Status: "running", URL: "http://127.0.0.1:8401/healthz", Tags: []string{"surface"}},
			{ID: "surfaced-svc", Status: "running", URL: "http://127.0.0.1:8402", Binary: "surfaced"},
			{ID: "stray-stopped", Status: "stopped", Tags: []string{"surface"}},
			{ID: "llama", Status: "running", URL: "http://127.0.0.1:8499"},
			{ID: "svc", Status: "running", URL: "http://127.0.0.1:8498", Binary: "svc"},
			{ID: "tagged-service", Status: "running", URL: "http://127.0.0.1:8403", Tags: []string{"surface"}},
		}}, nil
	}
	inv, err := Build(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	if len(inv.Unmanaged) != 1 || inv.Unmanaged[0].Repo != "lab/surfaced" || inv.Unmanaged[0].HeadSHA != deskSHA ||
		len(inv.Unmanaged[0].Reasons) != 1 || !strings.Contains(inv.Unmanaged[0].Reasons[0], "go.mod requires github.com/hollis-labs/surface v0.28.1, and cmd/surfaced/main.go (package main) imports github.com/hollis-labs/surface/app") {
		t.Errorf("unmanaged: %+v", inv.Unmanaged)
	}
	if len(inv.Apps) != 1 || inv.Apps[0].Shape == nil || inv.Apps[0].Shape.Status != ShapeWarn || len(shaped) != 1 {
		t.Fatalf("apps %+v shaped %v", inv.Apps, shaped)
	}
	if inv.Cerberus != "test" {
		t.Errorf("cerberus: %q", inv.Cerberus)
	}
	got := map[string]Instance{}
	for _, in := range inv.Instances {
		got[in.Name] = in
	}
	if len(got) != 4 {
		t.Errorf("instances (llama and svc are plain services, tagged-service answers as no Surface app, stray-stopped is not running): %+v", inv.Instances)
	}
	if in := got["app-svc"]; !in.Matched || in.Status != "ok" || in.AtHead == nil || !*in.AtHead || in.Source != SourceCerberus || in.MatchedBy != "deploy.yaml restarts resource app-svc" {
		t.Errorf("app-svc: %+v", in)
	}
	if in := got["app-old"]; !in.Matched || in.Status != "stopped" || in.MatchedBy != "binary app" {
		t.Errorf("app-old: %+v", in)
	}
	if in := got["stray"]; in.Matched || !in.NoManifest || in.Status != "ok" || in.URL != "http://127.0.0.1:8401" {
		t.Errorf("stray: %+v", in)
	}
	if in := got["surfaced-svc"]; in.Matched || !in.NoManifest || in.UnmanagedRepo != "lab/surfaced" || in.Status != "unauthorized" {
		t.Errorf("surfaced-svc: %+v", in)
	}
	if len(inv.Apps[0].Instances) != 2 {
		t.Errorf("app instances: %+v", inv.Apps[0].Instances)
	}
}

// A second build reads blobs from the cache, not GitHub.
func TestBlobCache(t *testing.T) {
	f := newFakeWeb(t)
	cfg := testConfig(t, f)
	cfg.Blobs = NewBlobCache(1 << 20)
	if _, err := Build(context.Background(), cfg); err != nil {
		t.Fatal(err)
	}
	blobs := func() int {
		n := 0
		f.mu.Lock()
		defer f.mu.Unlock()
		for _, u := range f.seen {
			if strings.Contains(u, "/git/blobs/") {
				n++
			}
		}
		return n
	}
	first := blobs()
	if _, err := Build(context.Background(), cfg); err != nil {
		t.Fatal(err)
	}
	if first == 0 || blobs() != first {
		t.Errorf("blob reads: %d on the first build, %d after the second", first, blobs())
	}
}

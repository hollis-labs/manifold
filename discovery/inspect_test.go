package discovery

import (
	"context"
	"encoding/json"
	"github.com/hollis-labs/manifold/manifest"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func writeFixture(t *testing.T, root, name, body string) {
	t.Helper()
	p := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func appFixture(t *testing.T, root string) {
	t.Helper()
	writeFixture(t, root, "cmd/demo/manifold.yaml", `app: demo
auth: identity
modules:
  core: none
  reason: app-owned feature
  sources: []
  add: [extra]
`)
	writeFixture(t, root, "modules/extra/extra.go", "package extra\n")
}

func TestInspectUnavailableGraphIsOfflinePartialAndReadOnly(t *testing.T) {
	var calls atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { calls.Add(1); http.Error(w, "not expected", 500) }))
	defer server.Close()
	t.Setenv("GOPROXY", server.URL)
	t.Setenv("GOSUMDB", server.URL)
	t.Setenv("GOFLAGS", "-mod=mod")
	t.Setenv("GOWORK", "/does/not/exist/go.work")
	t.Setenv("GOMODCACHE", t.TempDir())
	t.Setenv("GOTOOLCHAIN", "auto")
	t.Setenv("INSPECT_TEST_SECRET", "must-not-appear")
	root := t.TempDir()
	appFixture(t, root)
	original := "module example.com/demo\ngo 1.26.11\nrequire example.invalid/unavailable v1.0.0\n"
	writeFixture(t, root, "go.mod", original)
	r, err := Inspect(context.Background(), root, "")
	if err != nil {
		t.Fatal(err)
	}
	if r.Status != "partial" || r.App != "demo" || r.Auth != "identity" {
		t.Fatalf("unexpected report: %+v", r)
	}
	if calls.Load() != 0 {
		t.Fatal("offline inspection contacted a proxy/checksum service")
	}
	raw, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if err != nil || string(raw) != original {
		t.Fatal("inspection changed dependency selection")
	}
	if _, err := os.Stat(filepath.Join(root, "go.sum")); !os.IsNotExist(err) {
		t.Fatalf("inspection created checksum file: %v", err)
	}
	var found bool
	for _, m := range r.Modules {
		if m.ID == "extra" && m.Ownership == "app" && m.Status == "resolved" {
			found = true
		}
	}
	if !found {
		t.Fatalf("partial graph hid app-owned feature: %+v", r.Modules)
	}
	for _, d := range r.Diagnostics {
		if strings.Contains(d.Message, "must-not-appear") {
			t.Fatal("environment value leaked")
		}
	}
}

func TestInspectUsesAppGraphAndSeparateToolGraph(t *testing.T) {
	root := t.TempDir()
	appFixture(t, root)
	sdk := filepath.Join(root, "selected-sdk")
	tool := filepath.Join(root, "selected-tool")
	writeFixture(t, sdk, "go.mod", "module github.com/hollis-labs/surface\ngo 1.26.11\n")
	writeFixture(t, sdk, "README.md", "Selected older SDK source documentation.\n")
	writeFixture(t, tool, "go.mod", "module github.com/hollis-labs/manifold\ngo 1.26.11\n")
	writeFixture(t, root, "go.mod", `module example.com/demo
go 1.26.11
require github.com/hollis-labs/surface v0.28.9
replace github.com/hollis-labs/surface => ./selected-sdk
`)
	writeFixture(t, root, "tools/go.mod", `module example.com/demo/tools
go 1.26.11
require github.com/hollis-labs/manifold v0.1.0
replace github.com/hollis-labs/manifold => ../selected-tool
`)
	r, err := Inspect(context.Background(), root, "")
	if err != nil {
		t.Fatal(err)
	}
	var sdkFound, toolFound bool
	for _, c := range r.Runtime {
		if c.Module == "github.com/hollis-labs/surface" {
			sdkFound = c.Effective == "v0.28.9" && c.Replacement == "./selected-sdk" && c.Source == sdk
			for _, d := range c.Docs {
				if strings.Contains(d, "/tree/") {
					t.Fatalf("local replacement misrepresented as release docs: %s", d)
				}
			}
		}
		if c.Module == "github.com/hollis-labs/manifold" {
			t.Fatal("tool leaked into runtime")
		}
	}
	for _, c := range r.Tools {
		if c.Module == "github.com/hollis-labs/manifold" && c.Effective == "v0.1.0" {
			toolFound = true
		}
	}
	if !sdkFound || !toolFound {
		t.Fatalf("wrong selected contracts: %+v / %+v", r.Runtime, r.Tools)
	}
}

func TestSelectedDocumentationURL(t *testing.T) {
	for _, tc := range []struct{ path, version, want string }{
		{"github.com/hollis-labs/surface", "v0.28.9", "https://github.com/hollis-labs/surface/tree/v0.28.9"},
		{"github.com/hollis-labs/manifold/folio", "v0.1.0", "https://github.com/hollis-labs/manifold/tree/folio/v0.1.0/folio"},
		{"github.com/example/lib/v2", "v2.1.0", "https://github.com/example/lib/tree/v2.1.0"},
		{"github.com/hollis-labs/libs/core/store", "v0.0.0-20261201061028-6f985c952f12", "https://github.com/hollis-labs/libs/tree/6f985c952f12/core/store"},
		{"example.com/private/lib", "v1.0.0", ""},
	} {
		if got := selectedURL(tc.path, tc.version); got != tc.want {
			t.Errorf("%s@%s: %s", tc.path, tc.version, got)
		}
	}
}

func TestInspectWebMetadataIsLocalAndDoesNotExposeOtherConfiguration(t *testing.T) {
	root := t.TempDir()
	appFixture(t, root)
	writeFixture(t, root, "go.mod", "module example.com/demo\ngo 1.26.11\n")
	writeFixture(t, root, "package.json", `{"dependencies":{"@hollis-labs/surface-page":"0.29.0"},"scripts":{"private":"noncontract-fixture-value"}}`)
	writeFixture(t, root, "ui.lock.json", `{"ref":"v0.29.0","private":"noncontract-fixture-value"}`)
	r, err := Inspect(context.Background(), root, "")
	if err != nil {
		t.Fatal(err)
	}
	if r.Status != "partial" || len(r.Web) == 0 || r.Web[0].Status != "source_unavailable" || r.UIRegistryRef != "v0.29.0" {
		t.Fatalf("missing web source not diagnosed: %+v", r)
	}
	writeFixture(t, root, "node_modules/@hollis-labs/surface-page/package.json", `{"name":"@hollis-labs/surface-page","version":"0.29.0","private":"noncontract-fixture-value"}`)
	r, err = Inspect(context.Background(), root, "")
	if err != nil {
		t.Fatal(err)
	}
	if r.Web[0].Installed != "0.29.0" || r.Web[0].Status != "installed" {
		t.Fatalf("installed selection unavailable: %+v", r.Web)
	}
	raw, err := json.Marshal(r)
	if err != nil || strings.Contains(string(raw), "noncontract-fixture-value") {
		t.Fatalf("non-contract config leaked: %v", err)
	}
}

// A cold tool module created by go get -tool can list Manifold as indirect.
// Missing transitive metadata must not hide the declared CLI selection or turn
// that declaration into a claim about the unavailable effective graph.
func TestInspectRetainsIndirectToolDeclarationWhenGraphUnavailable(t *testing.T) {
	t.Setenv("GOMODCACHE", t.TempDir())
	root := t.TempDir()
	appFixture(t, root)
	writeFixture(t, root, "go.mod", "module example.com/demo\ngo 1.26.11\n")
	writeFixture(t, root, "tools/go.mod", `module example.com/demo/tools
go 1.26.11
require (
    github.com/hollis-labs/manifold v0.1.0 // indirect
    example.invalid/unavailable v1.0.0 // indirect
)
`)
	r, err := Inspect(context.Background(), root, "")
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, c := range r.Tools {
		if c.Module == "github.com/hollis-labs/manifold" {
			found = true
			if c.Declared != "v0.1.0" || c.Effective != "" || c.Status != "unknown" || c.Source != "" {
				t.Fatalf("declared CLI selection was lost or represented as resolved: %+v", c)
			}
		}
	}
	if !found || r.Status != "partial" {
		t.Fatalf("cold tool declaration/partial status missing: %+v", r)
	}
	var diagnosis bool
	for _, d := range r.Diagnostics {
		if d.Area == "tool_graph" && d.Status == "unknown" && d.NextAction != "" {
			diagnosis = true
		}
	}
	if !diagnosis {
		t.Fatal("unavailable tool graph has no actionable diagnosis")
	}
}

func TestOwnershipUsesSelectedModuleBoundary(t *testing.T) {
	graph := []manifest.GraphModule{{Path: "example.com/app"}, {Path: "example.com/app/shared"}}
	if got := owningModule("example.com/app/shared/modules/feature", graph); got != "example.com/app/shared" {
		t.Fatalf("separate nested module classified as parent app: %s", got)
	}
	if got := owningModule("example.com/app/modules/feature", graph); got != "example.com/app" {
		t.Fatalf("app-owned package lost: %s", got)
	}
	if got := owningModule("example.com/app-other/module", graph); got != "" {
		t.Fatalf("non-module prefix accepted: %s", got)
	}
}

func TestInspectLocalSelectionWithWebAlternative(t *testing.T) {
	root := t.TempDir()
	appFixture(t, root)
	writeFixture(t, root, "cmd/demo/manifold.yaml", `app: demo
modules:
  core: none
  reason: local adapter
  sources:
    - module: example.com/shared
      web_prefix: "@shared/modules/"
  add: [extra]
`)
	writeFixture(t, root, "go.mod", "module example.com/demo\ngo 1.26.11\nrequire example.com/shared v1.0.0\nreplace example.com/shared => ./shared\n")
	writeFixture(t, root, "shared/go.mod", "module example.com/shared\ngo 1.26.11\n")
	writeFixture(t, root, "shared/modules/extra/extra.go", "package extra\n")
	writeFixture(t, root, "shared/modules/extra/web/index.tsx", "export default {}\n")
	r, err := Inspect(context.Background(), root, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range r.Modules {
		if m.Import == "example.com/demo/modules/extra" && m.Web == "" && len(m.Missing) > 0 && m.Missing[0] == "web" {
			for _, alt := range m.Alternatives {
				if alt.Web == "@shared/modules/extra" {
					return
				}
			}
		}
	}
	t.Fatalf("expected local adapter with separate web option, got %+v", r.Modules)
}

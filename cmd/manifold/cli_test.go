package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/hollis-labs/manifold/inventory"
)

func fakeBuild(context.Context, inventory.Config) (*inventory.Inventory, error) {
	prs := 1
	return &inventory.Inventory{
		GeneratedAt: time.Date(2026, 11, 30, 6, 0, 0, 0, time.UTC),
		Line:        inventory.Line{Surface: "v0.27.3", ProxyLatest: "v0.27.2", Substrate: "v0.1.1-0.20261129211305-786189ce2e4c", NPM: map[string]string{"@hollis-labs/surface-page": "0.27.3"}},
		Repos:       []inventory.RepoStatus{{Repo: "acme/desk"}},
		Apps: []inventory.App{{
			ID: "desk", Key: "acme/desk:cmd/desk/surface.yaml", Kind: inventory.KindApp, Repo: "acme/desk",
			Go:        &inventory.GoPins{Surface: "v0.27.1"},
			Lock:      &inventory.LockPin{Ref: "v0.27.1"},
			Drift:     inventory.Drift{Status: inventory.DriftBehind, Version: "v0.27.1", PatchesBehind: 2, ReleasesBehind: 2, Pins: []inventory.PinSource{{Where: "go", Version: "v0.27.1", Exact: true}}},
			Substrate: inventory.SubstrateFit{Status: "differs", App: "v0.1.1-0.20261119145946-6a4bb696c942"},
			CI:        &inventory.CIRun{Status: "completed", Conclusion: "success"}, OpenPRs: &prs,
		}},
	}, nil
}

func TestCLI(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := runCLI(context.Background(), "apps", nil, &out, &errOut, fakeBuild); code != 0 {
		t.Fatalf("apps: %d %s", code, errOut.String())
	}
	for _, want := range []string{"Surface v0.27.3 (the Go proxy's @latest still says v0.27.2)", "desk", "v0.27.1 / - / v0.27.1", "differs 6a4bb696c942", "behind 2 patches (2 releases)", "success"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("apps output lacks %q:\n%s", want, out.String())
		}
	}

	out.Reset()
	if code := runCLI(context.Background(), "drift", nil, &out, &errOut, fakeBuild); code != 0 || !strings.Contains(out.String(), "behind at v0.27.1, 2 patches (2 releases) behind") {
		t.Errorf("drift: %d\n%s", code, out.String())
	}

	out.Reset()
	if code := runCLI(context.Background(), "apps", []string{"--json"}, &out, &errOut, fakeBuild); code != 0 {
		t.Fatal(code)
	}
	var inv inventory.Inventory
	if err := json.Unmarshal(out.Bytes(), &inv); err != nil || len(inv.Apps) != 1 {
		t.Errorf("apps --json: %v %s", err, out.String())
	}

	out.Reset()
	if code := runCLI(context.Background(), "drift", []string{"--json"}, &out, &errOut, fakeBuild); code != 0 || !strings.Contains(out.String(), `"status": "behind"`) {
		t.Errorf("drift --json: %s", out.String())
	}

	if code := runCLI(context.Background(), "apps", []string{"--nope"}, &out, &errOut, fakeBuild); code != 2 {
		t.Errorf("a bad flag: %d", code)
	}
	failing := func(context.Context, inventory.Config) (*inventory.Inventory, error) { return nil, errors.New("boom") }
	if code := runCLI(context.Background(), "apps", nil, &out, &errOut, failing); code != 1 {
		t.Errorf("a failed build: %d", code)
	}
}

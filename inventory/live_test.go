package inventory

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"
)

// TestLiveInventory runs the real inventory against GitHub, the Go proxy and npm. It is
// opt-in: MANIFOLD_LIVE=1 go test ./inventory -run Live -v. MANIFOLD_LIVE_OUT=<file> also
// writes the inventory as JSON.
func TestLiveInventory(t *testing.T) {
	if os.Getenv("MANIFOLD_LIVE") != "1" {
		t.Skip("set MANIFOLD_LIVE=1 to run against GitHub, the Go proxy and npm")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	inv, err := Build(ctx, Config{})
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range inv.Errors {
		t.Logf("inventory error: %s", e)
	}
	t.Logf("%d repos, %d manifests, line %s (proxy @latest %s), substrate %s, npm %v, took %d ms",
		len(inv.Repos), len(inv.Apps), inv.Line.Surface, inv.Line.ProxyLatest, inv.Line.Substrate, inv.Line.NPM, inv.Took)
	if inv.Line.Surface == "" {
		t.Errorf("no current Surface release: %v", inv.Line.Errors)
	}
	for _, want := range []string{"hollis-skunkworks/basalisk", "hollis-labs/exo"} {
		a, ok := inv.Find(want)
		if !ok {
			t.Errorf("%s not found among %d manifests", want, len(inv.Apps))
			continue
		}
		if a.Kind != KindApp || a.Go == nil || a.Go.Surface == "" || a.HeadSHA == "" {
			t.Errorf("%s: incomplete: kind %q go %+v head %q", want, a.Kind, a.Go, a.HeadSHA)
		}
		t.Logf("%s: app %s, %d modules, surface go %s, drift %s, ci %+v", want, a.ID, len(a.Modules), a.Go.Surface, a.Drift.Status, a.CI)
	}
	if demo, ok := inv.Find("hollis-labs/surface"); !ok || demo.Kind != KindFrameworkExample {
		t.Errorf("hollis-labs/surface examples/demo: found %v, kind %q", ok, demo.Kind)
	}
	if out := os.Getenv("MANIFOLD_LIVE_OUT"); out != "" {
		b, _ := json.MarshalIndent(inv, "", "  ")
		if err := os.WriteFile(out, b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

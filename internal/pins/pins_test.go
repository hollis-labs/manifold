package pins

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/hollis-labs/substrate/bom"
)

func write(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestVersion(t *testing.T) {
	for _, tc := range []struct {
		name, directive, want string
	}{
		{"exact", "require github.com/hollis-labs/substrate v0.2.3", "v0.2.3"},
		{"pseudo", "require github.com/hollis-labs/substrate v0.2.4-0.20260101000000-abcdef123456", "v0.2.4-0.20260101000000-abcdef123456"},
		{"absent", "", ""},
		{"invalid", "require github.com/hollis-labs/substrate latest", ""},
		{"local replacement", "require github.com/hollis-labs/substrate v0.2.3\nreplace github.com/hollis-labs/substrate => ./source", ""},
		{"version replacement", "require github.com/hollis-labs/substrate v0.2.3\nreplace github.com/hollis-labs/substrate v0.2.3 => github.com/hollis-labs/substrate v0.2.4", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			write(t, filepath.Join(root, "go.mod"), "module example.com/app\ngo 1.20\n"+tc.directive+"\n")
			got, err := Version(root)
			if tc.want == "" {
				if err == nil {
					t.Fatal("expected rejection")
				}
			} else if err != nil || got != tc.want {
				t.Fatalf("Version = %q, %v; want %q", got, err, tc.want)
			}
		})
	}
}

func TestSelectedBOMDriftAndRepair(t *testing.T) {
	root, source := t.TempDir(), t.TempDir()
	write(t, filepath.Join(root, "go.mod"), "module example.com/app\ngo 1.20\nrequire github.com/hollis-labs/substrate v0.2.3\n")
	// Deliberately unrelated to current repository pins: the selected source,
	// rather than a local version table, must determine every mirrored value.
	write(t, filepath.Join(source, "bom", "bom.yaml"), `toolchain:
  go_floor: "1.20.1"
  go_min: "1.20.2"
ci:
  actions_checkout: "v2"
  actions_setup_go: "v3"
  golangci_lint_action: "v4"
  golangci_lint_version: "v5.0.0"
  govulncheck_version: "v6.0.0"
`)
	b, v, err := load(context.Background(), root, func(_ context.Context, dir, version string) (string, error) {
		if dir != root || version != "v0.2.3" {
			t.Fatalf("selected %s at %s", version, dir)
		}
		return source, nil
	})
	if err != nil || v != "v0.2.3" {
		t.Fatalf("load: %s, %v", v, err)
	}
	write(t, filepath.Join(root, "folio", "platform-pins.yaml"), "outdated mirror\n")
	targets := Targets(root)
	for _, path := range targets.Workflows {
		write(t, path, "steps:\n  - uses: actions/checkout@v0\n  - uses: actions/setup-go@v0\n")
	}
	if diffs, err := bom.Check(b, targets); err != nil || len(diffs) == 0 {
		t.Fatalf("drift should fail: %v, %v", diffs, err)
	}
	if _, err := bom.Sync(b, targets); err != nil {
		t.Fatal(err)
	}
	if diffs, err := bom.Check(b, targets); err != nil || len(diffs) != 0 {
		t.Fatalf("repair should pass: %v, %v", diffs, err)
	}
	if changed, err := bom.Sync(b, targets); err != nil || len(changed) != 0 {
		t.Fatalf("second sync should be a no-op: %v, %v", changed, err)
	}
	// A changed BOM must be observed on the next load, without a new local pin table.
	write(t, filepath.Join(source, "bom", "bom.yaml"), "toolchain: {}\n")
	if _, _, err := load(context.Background(), root, func(context.Context, string, string) (string, error) { return source, nil }); err == nil {
		t.Fatal("invalid selected BOM accepted")
	}
}

func TestDownloadFailureDoesNotFallBack(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "go.mod"), "module example.com/app\nrequire github.com/hollis-labs/substrate v0.2.3\n")
	want := errors.New("source unavailable")
	_, _, err := load(context.Background(), root, func(context.Context, string, string) (string, error) { return "", want })
	if !errors.Is(err, want) {
		t.Fatalf("load = %v, want source failure", err)
	}
}

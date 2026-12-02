package manifest

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestEffectiveGraphIsReadOnly(t *testing.T) {
	root := t.TempDir()
	app := filepath.Join(root, "app")
	for _, entry := range []struct{ dir, body string }{
		{"old", "module example.com/sdk\ngo 1.26.11\n"},
		{"new", "module example.com/sdk\ngo 1.26.11\n"},
		{"collection", "module example.com/collection\ngo 1.26.11\nrequire example.com/sdk v1.1.0\n"},
	} {
		putSourceFile(t, root, entry.dir+"/go.mod", entry.body)
	}
	body := `module example.com/app
go 1.26.11
require (
 example.com/sdk v1.0.0
 example.com/collection v1.0.0
)
replace example.com/sdk v1.0.0 => ../old
replace example.com/sdk v1.1.0 => ../new
replace example.com/collection => ../collection
`
	putSourceFile(t, app, "go.mod", body)
	putSourceFile(t, app, "go.sum", "")
	// The old single-module query really does report the direct lower pin.
	c := exec.Command("go", "list", "-m", "-f", "{{.Dir}}", "example.com/sdk")
	c.Dir, c.Env = app, append(os.Environ(), "GOWORK=off", "GOFLAGS=")
	raw, err := c.CombinedOutput()
	if err != nil || strings.TrimSpace(string(raw)) != filepath.Join(root, "old") {
		t.Fatalf("lazy precondition: %s %v", raw, err)
	}
	t.Setenv("GOFLAGS", "-mod=mod") // The caller's mutation flag must not leak into inspection.
	find := CachedGoListDir()
	dir, err := find(app, "example.com/sdk")
	if err == nil {
		if dir != filepath.Join(root, "new") {
			t.Fatalf("trusted lazy pin: %s", dir)
		}
	} else if !strings.Contains(err.Error(), "effective Go graph read-only") {
		t.Fatalf("unclear repair error: %v", err)
	}
	t.Logf("stale direct pin: selected %q, error %v", dir, err)
	after, _ := os.ReadFile(filepath.Join(app, "go.mod"))
	sum, _ := os.ReadFile(filepath.Join(app, "go.sum"))
	if string(after) != body || len(sum) != 0 {
		t.Fatal("inspection edited app dependency files")
	}
	// Explicit app repair is separate from checking. A fresh resolver sees the fixed graph.
	putSourceFile(t, app, "go.mod", strings.Replace(body, "example.com/sdk v1.0.0\n", "example.com/sdk v1.1.0\n", 1))
	dir, err = CachedGoListDir()(app, "example.com/sdk")
	if err != nil || dir != filepath.Join(root, "new") {
		t.Fatalf("effective relative replacement: %s %v", dir, err)
	}
}

func TestGraphInspectionCannotCreateAppSums(t *testing.T) {
	app := t.TempDir()
	putSourceFile(t, app, "go.mod", "module example.com/app\ngo 1.26.11\nrequire example.invalid/unavailable v1.0.0\n")
	t.Setenv("GOPROXY", "off")
	t.Setenv("GOSUMDB", "off")
	t.Setenv("GOFLAGS", "-mod=mod")
	_, err := GoListDir(app, "example.invalid/unavailable")
	if err == nil || !strings.Contains(err.Error(), "read-only") {
		t.Fatalf("wanted explicit inspection failure: %v", err)
	}
	if _, err := os.Stat(filepath.Join(app, "go.sum")); !os.IsNotExist(err) {
		t.Fatalf("inspection created go.sum: %v", err)
	}
}

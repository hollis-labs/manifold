package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPinsUsage(t *testing.T) {
	for _, args := range [][]string{nil, {"unknown"}, {"check", "extra"}, {"sync", "--unknown"}} {
		var out, errs bytes.Buffer
		if code := runPins(context.Background(), args, &out, &errs); code != 2 {
			t.Fatalf("%v: code %d, %s", args, code, errs.String())
		}
	}
}

func TestPinsSubstrateVersionForCI(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module example.com/app\nrequire github.com/hollis-labs/substrate v0.2.3\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var out, errs bytes.Buffer
	if code := runPins(context.Background(), []string{"substrate-version", "--root", root}, &out, &errs); code != 0 || strings.TrimSpace(out.String()) != "v0.2.3" {
		t.Fatalf("code %d, out %q, err %s", code, out.String(), errs.String())
	}
}

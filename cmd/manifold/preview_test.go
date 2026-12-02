package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/hollis-labs/manifold/newapp"
)

func TestPreviewCLIColdStandalone(t *testing.T) {
	root := t.TempDir()
	temp := t.TempDir()
	t.Chdir(root)
	t.Setenv("TMPDIR", temp)
	t.Setenv("HOME", t.TempDir())
	// Success with no executable search path or working network proves the
	// compiled factory path needs no Go/npm process, app service or credentials.
	t.Setenv("PATH", "")
	t.Setenv("HTTP_PROXY", "http://127.0.0.1:1")
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:1")
	original := []byte("module example.invalid/standalone\ngo 1.26.11\n")
	if err := os.WriteFile("go.mod", original, 0600); err != nil {
		t.Fatal(err)
	}
	for _, shared := range []string{"", "notes"} {
		args := []string{"--json", "--input", "repo_name=standalone", "--input", "shared_modules=" + shared}
		var out, errOut bytes.Buffer
		if code := runPreview(context.Background(), args, &out, &errOut); code != 0 {
			t.Fatalf("exit%d: %s", code, errOut.String())
		}
		var got struct {
			newapp.Preview
			Effects previewEffects `json:"effects"`
		}
		if err := json.Unmarshal(out.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if got.Preset != "manifold-desk" || len(got.Errors) != 0 || len(got.Steps) == 0 {
			t.Fatalf("preview: %+v", got)
		}
		if !got.Effects.TemporaryFiles || got.Effects.WritesWorkspaceFiles || got.Effects.MayAccessNetwork || got.Effects.StartsService {
			t.Fatalf("effects: %+v", got.Effects)
		}
		if _, ok := got.File("cmd/standalone/manifold.yaml"); !ok {
			t.Fatal("missing composition")
		}
		left, err := os.ReadDir(temp)
		if err != nil || len(left) != 0 {
			t.Fatalf("temporary files remain: %v %v", left, err)
		}
	}
	after, err := os.ReadFile("go.mod")
	if err != nil || !bytes.Equal(original, after) {
		t.Fatal("preview mutated app module")
	}
	if _, err := os.Stat(filepath.Join(root, "standalone")); !os.IsNotExist(err) {
		t.Fatalf("created app destination: %v", err)
	}
}

func TestPreviewCLIListAndUsage(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := runPreview(context.Background(), []string{"--list", "--json"}, &out, &errOut); code != 0 {
		t.Fatal(code, errOut.String())
	}
	var list struct {
		Presets []newapp.Preset
		Effects previewEffects
	}
	if err := json.Unmarshal(out.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Presets) == 0 || list.Presets[0].ID != "manifold-desk" || list.Effects != (previewEffects{}) {
		t.Fatalf("list: %+v", list)
	}
	for _, args := range [][]string{
		{"--list", "--input", "repo_name=x"}, {"--list", "--preset", "surface-desk"},
		{"--input", "bad"}, {"--input", "repo_name=x", "--input", "repo_name=y"},
		{"--input", "repo_name=Bad App"}, {"--preset", "missing", "--json"},
		{"--json"}, {"positional"},
	} {
		out.Reset()
		errOut.Reset()
		if code := runPreview(context.Background(), args, &out, &errOut); code != 2 {
			t.Fatalf("%v: exit%d %s", args, code, errOut.String())
		}
	}
	out.Reset()
	errOut.Reset()
	if code := runPreview(context.Background(), []string{"--help"}, &out, &errOut); code != 0 {
		t.Fatal(code)
	}
}

func TestPreviewInputPreservesValue(t *testing.T) {
	var got previewInputs
	if err := got.Set("title=An app = useful; $(ignored)"); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, previewInputs{"title": "An app = useful; $(ignored)"}) {
		t.Fatalf("input: %+v", got)
	}
}

func TestPreviewCLIUnknownPresetNextAction(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := runPreview(context.Background(), []string{"--preset", "missing", "--json"}, &out, &errOut); code != 2 {
		t.Fatal(code)
	}
	var diagnostic struct {
		Field      string
		NextAction []string `json:"next_action"`
	}
	if err := json.Unmarshal(out.Bytes(), &diagnostic); err != nil {
		t.Fatal(err)
	}
	if diagnostic.Field != "preset" || !reflect.DeepEqual(diagnostic.NextAction, []string{"manifold", "preview", "--list"}) {
		t.Fatalf("diagnostic: %+v", diagnostic)
	}
}

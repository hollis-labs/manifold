package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/hollis-labs/manifold/newapp"
)

// runPreview adapts the compiled factory; it neither executes proposed steps nor
// boots the app. Dispatch/help is owned by cli.go.
func runPreview(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("manifold preview", flag.ContinueOnError)
	fs.SetOutput(stderr)
	preset := fs.String("preset", "manifold-desk", "compiled preset to preview")
	list := fs.Bool("list", false, "list compiled presets without rendering")
	asJSON := fs.Bool("json", false, "print machine-readable JSON")
	inputs := previewInputs{}
	fs.Var(&inputs, "input", "preset input key=value (repeatable)")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "usage: manifold preview [--preset manifold-desk] --input repo_name=my-app [--input key=value] [--json]")
		fmt.Fprintln(stderr, "       manifold preview --list [--json]")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	explicitPreset := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "preset" {
			explicitPreset = true
		}
	})
	if fs.NArg() != 0 || (*list && (len(inputs) != 0 || explicitPreset)) {
		fs.Usage()
		return 2
	}
	engine, err := newapp.New(newapp.Options{})
	if err != nil {
		fmt.Fprintln(stderr, "manifold preview:", err)
		return 1
	}
	defer engine.Close()
	if *list {
		presets := engine.Presets()
		if *asJSON {
			return writePreviewJSON(stdout, stderr, struct {
				Presets []newapp.Preset `json:"presets"`
				Effects previewEffects  `json:"effects"`
			}{Presets: presets})
		}
		for _, p := range presets {
			fmt.Fprintf(stdout, "%s\t%s\t%s\n", p.ID, p.Version, p.Description)
		}
		return 0
	}
	effects := previewEffects{TemporaryFiles: true}
	preview, err := engine.Preview(ctx, newapp.Request{Preset: *preset, Inputs: inputs})
	if err != nil {
		code := 1
		var inputErr *newapp.InputError
		if errors.As(err, &inputErr) {
			code = 2
		}
		if *asJSON {
			field := ""
			if inputErr != nil {
				field = inputErr.Field
			}
			if writePreviewJSON(stdout, stderr, struct {
				Error      string         `json:"error"`
				Field      string         `json:"field,omitempty"`
				NextAction []string       `json:"next_action,omitempty"`
				Effects    previewEffects `json:"effects"`
			}{err.Error(), field, previewPresetAction(inputErr), effects}) != 0 {
				return 1
			}
		} else {
			fmt.Fprintln(stderr, "manifold preview:", err)
		}
		if len(previewPresetAction(inputErr)) != 0 {
			fmt.Fprintln(stderr, "List compiled presets with manifold preview --list")
		}
		return code
	}
	if *asJSON {
		if writePreviewJSON(stdout, stderr, struct {
			*newapp.Preview
			Effects previewEffects `json:"effects"`
		}{preview, effects}) != 0 {
			return 1
		}
	} else {
		fmt.Fprintf(stdout, "Preview %s %s: %d files\n", preview.Preset, preview.Version, len(preview.Files))
		fmt.Fprintln(stdout, "Uses temporary files, then removes them; no app files, network or service.")
		for _, w := range preview.Warnings {
			fmt.Fprintln(stderr, "warning:", w)
		}
		for _, e := range preview.Errors {
			fmt.Fprintln(stderr, "error:", e)
		}
		for _, f := range preview.Files {
			fmt.Fprintln(stdout, f.Path)
		}
		for _, step := range preview.NextSteps {
			fmt.Fprintln(stdout, step)
		}
	}
	if len(preview.Errors) != 0 {
		return 1
	}
	return 0
}

// Potential effects concern this adapter, not a Go wrapper used to build/invoke its binary.
type previewEffects struct {
	TemporaryFiles       bool `json:"temporary_files"`
	WritesWorkspaceFiles bool `json:"writes_workspace_files"`
	MayAccessNetwork     bool `json:"may_access_network"`
	StartsService        bool `json:"starts_service"`
}

func writePreviewJSON(stdout, stderr io.Writer, v any) int {
	enc := json.NewEncoder(stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		fmt.Fprintln(stderr, "manifold preview:", err)
		return 1
	}
	return 0
}

type previewInputs map[string]any

func (p *previewInputs) String() string { return "" }
func (p *previewInputs) Set(raw string) error {
	key, value, ok := strings.Cut(raw, "=")
	if !ok || key == "" || strings.TrimSpace(key) != key {
		return fmt.Errorf("expected key=value")
	}
	if *p == nil {
		*p = previewInputs{}
	}
	if _, exists := (*p)[key]; exists {
		return fmt.Errorf("input %q was supplied twice", key)
	}
	(*p)[key] = value
	return nil
}

// The CLI supplies its own discoverable route without changing HTTP diagnostics.
func previewPresetAction(err *newapp.InputError) []string {
	if err != nil && err.Field == "preset" {
		return []string{"manifold", "preview", "--list"}
	}
	return nil
}

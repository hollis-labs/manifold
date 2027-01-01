// Package appreview exposes read-only tools without registering the compatibility desk.
package appreview

import (
	"context"
	"encoding/json"
	"errors"
	"path"
	"unicode/utf8"

	"github.com/hollis-labs/manifold/newapp"
	"github.com/hollis-labs/surface/module"
)

// newAppKeyFiles are the files the tool returns the contents of, by base name.
var newAppKeyFiles = map[string]bool{"manifold.yaml": true, "surface.yaml": true, "go.mod": true, "package.json": true, "deploy.yaml": true, ".cerberus.yaml": true}

// newAppToolContent caps each key file the tool returns.
const newAppToolContent = 4 << 10

// NewAppToolFile is one key file in the tool's answer.
type NewAppToolFile struct {
	Path      string `json:"path"`
	Size      int64  `json:"size"`
	Content   string `json:"content"`
	Truncated bool   `json:"truncated,omitempty"`
}

// NewAppToolResult is manifold_new_app_preview's answer: the preview without the file
// contents, plus the key files' contents.
type NewAppToolResult struct {
	Release     *newapp.DeskRelease `json:"release,omitempty"`
	Preset      string              `json:"preset"`
	Source      string              `json:"source"`
	Version     string              `json:"version"`
	Inputs      map[string]any      `json:"inputs"`
	Files       []NewAppToolEntry   `json:"files"`
	KeyFiles    []NewAppToolFile    `json:"key_files"`
	TreeSummary newapp.TreeSummary  `json:"tree_summary"`
	Warnings    []string            `json:"warnings"`
	Errors      []string            `json:"errors"`
	NextSteps   []string            `json:"next_steps"`
	Steps       []newapp.Step       `json:"steps"`
}

// NewAppToolEntry is one file in the tool's list.
type NewAppToolEntry struct {
	Path  string `json:"path"`
	Size  int64  `json:"size"`
	Layer string `json:"layer,omitempty"`
}

func ToolResult(p *newapp.Preview) NewAppToolResult {
	out := NewAppToolResult{
		Release: p.Release,
		Preset:  p.Preset, Source: p.Source, Version: p.Version, Inputs: p.Inputs,
		Files: []NewAppToolEntry{}, KeyFiles: []NewAppToolFile{}, TreeSummary: p.TreeSummary,
		Warnings: p.Warnings, Errors: p.Errors, NextSteps: p.NextSteps, Steps: p.Steps,
	}
	for _, f := range p.Files {
		out.Files = append(out.Files, NewAppToolEntry{Path: f.Path, Size: f.Size, Layer: f.Layer})
		if !newAppKeyFiles[path.Base(f.Path)] || !f.Text {
			continue
		}
		kf := NewAppToolFile{Path: f.Path, Size: f.Size, Content: f.Content, Truncated: f.Truncated}
		if len(kf.Content) > newAppToolContent {
			cut := newAppToolContent
			for cut > 0 && !utf8.RuneStart(kf.Content[cut]) {
				cut--
			}
			kf.Content, kf.Truncated = kf.Content[:cut], true
		}
		out.KeyFiles = append(out.KeyFiles, kf)
	}
	return out
}

// PreviewTools binds the preview to the engine lifecycle of the calling host.
func PreviewTools(preview func(context.Context, newapp.Request) (*newapp.Preview, error)) []module.Tool {
	return []module.Tool{{
		Name: "manifold_new_app_preview", Level: module.LevelRead,
		Description: "Preview the files a new Manifold app would start with: Folio renders a preset (manifold-desk for a maintained desk app, surface-desk for a legacy desk, surface-app for a plain web app) with its inputs " +
			"in a temporary directory that is removed afterwards. Returns every file's path and size, the contents of the key files (manifold.yaml, surface.yaml, go.mod, package.json, deploy.yaml, .cerberus.yaml; about 4 KB each), " +
			"warnings, errors and the commands a person would run to create it. Preview only: nothing is created, no repository, no remote, nothing on GitHub. " +
			"Each preset retains its compatible SDK default; app pins are independent.",
		Input: json.RawMessage(`{"type":"object","required":["preset","inputs"],"properties":{` +
			`"preset":{"type":"string","description":"Preset id: manifold-desk (maintained), surface-desk (legacy), or surface-app (GET /newapp/presets lists them with their inputs)."},` +
			`"source":{"type":"string","enum":["surface","folio"],"description":"Where the preset comes from; optional."},` +
			`"inputs":{"type":"object","description":"The preset's inputs by name, e.g. {\"repo_name\":\"demo\"}; missing ones take their defaults.","additionalProperties":true}}}`),
		Describe: func(in json.RawMessage) string {
			var a newapp.Request
			_ = json.Unmarshal(in, &a)
			name, _ := a.Inputs["repo_name"].(string)
			if name == "" {
				return "Preview a new app from " + a.Preset
			}
			return "Preview a new app " + name + " from " + a.Preset
		},
		Run: func(ctx context.Context, _ module.Host, in json.RawMessage) (any, error) {
			var req newapp.Request
			if err := json.Unmarshal(in, &req); err != nil {
				return nil, err
			}
			p, err := preview(ctx, req)
			if err != nil {
				var ie *newapp.InputError
				if errors.As(err, &ie) && ie.Field != "" {
					return nil, errors.New(ie.Field + ": " + ie.Message)
				}
				return nil, err
			}
			return ToolResult(p), nil
		},
	}}
}

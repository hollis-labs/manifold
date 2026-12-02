package manifold

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"path"
	"sync"
	"unicode/utf8"

	"github.com/hollis-labs/surface/module"

	"github.com/hollis-labs/manifold/newapp"
)

// New app preview: what scaffolding a new Manifold app from a preset would produce, rendered
// by Folio in a temporary directory that is removed afterwards. Preview only: nothing creates
// a repository, a remote or anything on GitHub.

// newAppEngine makes the preview engine at Start; tests replace it.
var newAppEngine = func() (*newapp.Engine, error) { return newapp.New(newapp.Options{}) }

// newApps holds each started module's engine (mod's fields are manifold.go's).
var newApps sync.Map // *mod -> *newapp.Engine

// newAppKeyFiles are the files the tool returns the contents of, by base name.
var newAppKeyFiles = map[string]bool{"manifold.yaml": true, "surface.yaml": true, "go.mod": true, "package.json": true, "deploy.yaml": true, ".cerberus.yaml": true}

// newAppToolContent caps each key file the tool returns.
const newAppToolContent = 4 << 10

// startNewApp registers the preview's routes at Start.
func (m *mod) startNewApp(h module.Host) {
	if _, err := m.newApp(); err != nil {
		h.Log().Error("manifold: new app preview", "err", err)
	}
	h.Handle("GET /newapp/presets", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		e, err := m.newApp()
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"presets": e.Presets()})
	}))
	h.Handle("POST /newapp/preview", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req newapp.Request
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, newapp.InputError{Field: "body", Message: "the body is not a preview request: " + err.Error()})
			return
		}
		p, err := m.previewNewApp(r.Context(), req)
		var ie *newapp.InputError
		switch {
		case errors.As(err, &ie):
			writeJSON(w, http.StatusBadRequest, ie)
		case errors.Is(err, newapp.ErrTimeout):
			writeErr(w, http.StatusGatewayTimeout, err)
		case err != nil:
			writeErr(w, http.StatusInternalServerError, err)
		default:
			writeJSON(w, http.StatusOK, p)
		}
	}))
}

// stopNewApp waits for any render still running to remove its directory.
func (m *mod) stopNewApp() {
	if e, ok := newApps.LoadAndDelete(m); ok {
		e.(*newapp.Engine).Close()
	}
}

// newApp is m's engine, made on first use.
func (m *mod) newApp() (*newapp.Engine, error) {
	if e, ok := newApps.Load(m); ok {
		return e.(*newapp.Engine), nil
	}
	e, err := newAppEngine()
	if err != nil {
		return nil, err
	}
	if prev, loaded := newApps.LoadOrStore(m, e); loaded {
		return prev.(*newapp.Engine), nil
	}
	return e, nil
}

func (m *mod) previewNewApp(ctx context.Context, req newapp.Request) (*newapp.Preview, error) {
	e, err := m.newApp()
	if err != nil {
		return nil, err
	}
	return e.Preview(ctx, req)
}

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
	Preset      string             `json:"preset"`
	Source      string             `json:"source"`
	Version     string             `json:"version"`
	Inputs      map[string]any     `json:"inputs"`
	Files       []NewAppToolEntry  `json:"files"`
	KeyFiles    []NewAppToolFile   `json:"key_files"`
	TreeSummary newapp.TreeSummary `json:"tree_summary"`
	Warnings    []string           `json:"warnings"`
	Errors      []string           `json:"errors"`
	NextSteps   []string           `json:"next_steps"`
	Steps       []newapp.Step      `json:"steps"`
}

// NewAppToolEntry is one file in the tool's list.
type NewAppToolEntry struct {
	Path  string `json:"path"`
	Size  int64  `json:"size"`
	Layer string `json:"layer,omitempty"`
}

func toolResult(p *newapp.Preview) NewAppToolResult {
	out := NewAppToolResult{
		Preset: p.Preset, Source: p.Source, Version: p.Version, Inputs: p.Inputs,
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

// newAppTools are the preview's agent tools.
func (m *mod) newAppTools() []module.Tool {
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
			p, err := m.previewNewApp(ctx, req)
			if err != nil {
				var ie *newapp.InputError
				if errors.As(err, &ie) && ie.Field != "" {
					return nil, errors.New(ie.Field + ": " + ie.Message)
				}
				return nil, err
			}
			return toolResult(p), nil
		},
	}}
}

// newAppViews are the preview's desk views.
func newAppViews() []module.View {
	return []module.View{{
		ID: "manifold.new", Title: "New app", Icon: "plus-square", Width: 1000, Height: 700, Menu: true, Bare: true,
		Render: module.Component("manifold/new"),
		Describe: func(context.Context, module.Host, module.Window) (module.WindowContext, error) {
			return module.WindowContext{Kind: "data", Ref: "manifold:new"}, nil
		},
	}}
}

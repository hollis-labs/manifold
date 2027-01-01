package manifold

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/hollis-labs/manifold/appreview"
	"net/http"
	"sync"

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

type NewAppToolFile = appreview.NewAppToolFile
type NewAppToolEntry = appreview.NewAppToolEntry
type NewAppToolResult = appreview.NewAppToolResult

func toolResult(p *newapp.Preview) NewAppToolResult { return appreview.ToolResult(p) }
func (m *mod) newAppTools() []module.Tool           { return appreview.PreviewTools(m.previewNewApp) }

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

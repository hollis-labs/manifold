// Package manifold is the Manifold app inventory module: every Manifold app across the orgs,
// what it pins and how far it is from the current Surface line, with CI, open pull requests
// and its running instances. This slice is read-only.
package manifold

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/hollis-labs/surface/module"

	"github.com/hollis-labs/manifold/conformance"
	"github.com/hollis-labs/manifold/inventory"
)

// Changed is published after an inventory is built, so open views reload.
const Changed = "manifold.changed"

// StoreFile is the last good inventory, in the module's data directory.
const StoreFile = "inventory.json"

// Snapshot is GET /apps: the cached inventory (null before the first build) and the cache's
// state.
type Snapshot struct {
	Inventory *inventory.Inventory `json:"inventory"`
	State     inventory.State      `json:"state"`
}

// newService makes the inventory service at Start; tests replace it. Each app's shape is its
// conformance (`manifold check`) on the files read over the API, all but generated.current.
var newService = func() *inventory.Service {
	return inventory.NewService(inventory.Config{Shape: conformance.InventoryShape(conformance.Options{})})
}

func init() { module.Register(&mod{}) }

type mod struct {
	module.Base
	svc *inventory.Service
	h   module.Host
}

func (m *mod) Manifest() module.Manifest {
	return module.Manifest{
		ID: "manifold", Title: "Manifold", Version: "0.1.0",
		About: "Every Manifold app across the orgs: its modules, its Surface and Substrate pins against the current line, CI, open pull requests and its running instances.",
		Views: append(append([]module.View{
			{
				ID: "manifold", Title: "Apps", Icon: "boxes", Width: 1100, Height: 680, Menu: true, Bare: true,
				Render: module.Component("manifold/apps"),
				Describe: func(_ context.Context, _ module.Host, w module.Window) (module.WindowContext, error) {
					if ref, _ := w.Args["app"].(string); ref != "" {
						return module.WindowContext{Kind: "data", Ref: "manifold:" + ref}, nil
					}
					return module.WindowContext{Kind: "data", Ref: "manifold:apps"}, nil
				},
			},
			{
				ID: "manifold.app", Title: "App", Icon: "box", Width: 820, Height: 680, Multi: true, Bare: true,
				Render: module.Component("manifold/app"),
				Describe: func(_ context.Context, _ module.Host, w module.Window) (module.WindowContext, error) {
					ref, _ := w.Args["app"].(string)
					if ref == "" {
						ref = w.Key
					}
					return module.WindowContext{Kind: "data", Ref: "manifold:" + ref}, nil
				},
			},
		}, catalogViews()...), append(planViews(), newAppViews()...)...),
		Commands: []module.Command{{
			ID: "manifold.open", Title: "Manifold: open apps", Section: "Manifold", Keywords: "apps drift surface versions",
			Run: func(ctx context.Context, h module.Host, args map[string]any) (any, error) {
				ref, _ := args["app"].(string)
				if ref = strings.TrimSpace(ref); ref == "" {
					return h.Desk().Open(ctx, "manifold", module.OpenOptions{Reason: "the Manifold apps"})
				}
				return h.Desk().Open(ctx, "manifold.app", module.OpenOptions{
					Key: ref, Args: map[string]any{"app": ref}, Title: ref, Reason: "a Manifold app",
				})
			},
		}},
		Tools: append(append([]module.Tool{
			{
				Name: "manifold_apps", Level: module.LevelRead,
				Description: "List every Manifold app (a repository with a manifold.yaml or surface.yaml) across the hollis-labs, hollis-skunkworks and hollis-projects orgs: " +
					"its Surface pins (Go module, npm packages, ui.lock.json ref), Substrate pin, drift from the current Surface release (current, behind, incoherent, unknown), " +
					"its shape (manifold check: ok, warn, incomplete or error, with the ids of the checks that found something), " +
					"CI on the default branch, open pull requests and what its running instances report (from Cerberus resources and the instances file). " +
					"Also lists unmanaged repositories (they look like Manifold apps but have no manifest, with the reason) and running instances with no manifest. " +
					"Answers at once from the cache (generated_at says how old it is; one older than 5 minutes is rebuilt in the background); refresh: true reads GitHub again and waits. " +
					"Use manifold_app for one app's modules, shape findings, deploy targets and instance details.",
				Input:    json.RawMessage(`{"type":"object","properties":{"refresh":{"type":"boolean","description":"Read GitHub, the Go proxy, npm and the instances again instead of the cache."}}}`),
				Describe: func(json.RawMessage) string { return "List the Manifold apps and their drift" },
				Run: func(ctx context.Context, _ module.Host, in json.RawMessage) (any, error) {
					var a struct{ Refresh bool }
					if len(in) > 0 {
						if err := json.Unmarshal(in, &a); err != nil {
							return nil, err
						}
					}
					inv, err := m.get(ctx, a.Refresh)
					if err != nil {
						return nil, err
					}
					return Summarize(inv), nil
				},
			},
			{
				Name: "manifold_app", Level: module.LevelRead,
				Description: "One Manifold app in full: its manifest (title, addr, modules and where each comes from), every Surface pin with its file, Substrate, " +
					"drift with notes, its shape (each manifold check finding with its id, severity and message, and the checks not run in the inventory), " +
					"deploy.yaml targets, CI, open pull requests and each running instance's /api/version (revision, modified, Surface versions, theme hash). " +
					"app is an app id (basalisk), a repository (hollis-skunkworks/basalisk or basalisk) or an inventory key.",
				Input:    json.RawMessage(`{"type":"object","required":["app"],"properties":{"app":{"type":"string","description":"App id, repository (owner/name or name) or key."},"refresh":{"type":"boolean"}}}`),
				Describe: func(in json.RawMessage) string { return "Show a Manifold app: " + appArg(in) },
				Run: func(ctx context.Context, _ module.Host, in json.RawMessage) (any, error) {
					var a struct {
						App     string
						Refresh bool
					}
					if err := json.Unmarshal(in, &a); err != nil {
						return nil, err
					}
					if strings.TrimSpace(a.App) == "" {
						return nil, errors.New("app is required: an app id, a repository or a key")
					}
					inv, err := m.get(ctx, a.Refresh)
					if err != nil {
						return nil, err
					}
					app, ok := inv.Find(a.App)
					if !ok {
						return nil, fmt.Errorf("no Manifold app %q among %d (manifold_apps lists them)", a.App, len(inv.Apps))
					}
					return AppDetail{App: app, Line: inv.Line, GeneratedAt: inv.GeneratedAt}, nil
				},
			},
		}, m.catalogTools()...), append(m.planTools(), m.newAppTools()...)...),
	}
}

func (m *mod) Start(_ context.Context, h module.Host) error {
	m.h = h
	m.svc = newService().WithStore(filepath.Join(h.DataDir(), StoreFile))
	// Every open view hears when a build starts and when it lands, whoever started it.
	m.svc.OnStart(func() { h.Events().Publish(Changed, map[string]any{"refreshing": true}) })
	m.svc.OnBuilt(func(inv *inventory.Inventory, err error) {
		data := map[string]any{"refreshing": false}
		if err != nil {
			data["error"] = err.Error()
		} else {
			data["generated_at"], data["apps"] = inv.GeneratedAt, len(inv.Apps)
		}
		h.Events().Publish(Changed, data)
	})
	// Warm the cache now, so the first view opened finds it (or the stored one) at once.
	m.svc.Revalidate(false)

	// The views never wait for a build: they get what is cached and its state, a stale cache
	// starts a rebuild in the background, and Changed tells them when it lands.
	h.Handle("GET /apps", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		st := m.svc.Revalidate(false)
		inv, _ := m.svc.Peek()
		writeJSON(w, http.StatusOK, Snapshot{Inventory: inv, State: st})
	}))
	h.Handle("GET /app", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ref := r.URL.Query().Get("ref")
		if ref == "" {
			writeErr(w, http.StatusBadRequest, errors.New("ref is required"))
			return
		}
		st := m.svc.Revalidate(false)
		inv, _ := m.svc.Peek()
		if inv == nil {
			writeErr(w, http.StatusServiceUnavailable, errors.New("the inventory is still being read"))
			return
		}
		app, ok := inv.Find(ref)
		if !ok {
			writeErr(w, http.StatusNotFound, fmt.Errorf("no Manifold app %q", ref))
			return
		}
		writeJSON(w, http.StatusOK, AppDetail{App: app, Line: inv.Line, GeneratedAt: inv.GeneratedAt, State: &st})
	}))
	// Refresh changes nothing but the cache: it is a POST so a view's button does not become
	// a link anything can prefetch. It starts a build and answers at once.
	h.Handle("POST /refresh", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusAccepted, m.svc.Revalidate(true))
	}))
	m.startCatalog(h)
	m.startPlans(h)
	m.startNewApp(h)
	return nil
}

func (m *mod) Stop(context.Context) error {
	m.stopNewApp()
	m.stopPlans()
	m.stopCatalog()
	if m.svc != nil {
		m.svc.Close()
	}
	return nil
}

// get is the tools' read. refresh builds and waits. Otherwise any cached inventory answers at
// once, even a stale one (a rebuild starts in the background and the answer says how old it
// is); only an empty cache waits for a build.
func (m *mod) get(ctx context.Context, refresh bool) (*inventory.Inventory, error) {
	if m.svc == nil {
		return nil, errors.New("manifold: not started")
	}
	if !refresh {
		m.svc.Revalidate(false)
		if inv, _ := m.svc.Peek(); inv != nil {
			return inv, nil
		}
	}
	// The build is shared by every caller and cached: a caller that goes away must not cancel
	// it for the others, so it runs on its own deadline.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), inventory.BuildTimeout)
	defer cancel()
	return m.svc.Get(ctx, refresh)
}

func appArg(in json.RawMessage) string {
	var a struct{ App string }
	_ = json.Unmarshal(in, &a)
	return a.App
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}

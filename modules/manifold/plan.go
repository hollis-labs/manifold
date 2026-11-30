package manifold

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/hollis-labs/surface/module"

	"github.com/hollis-labs/manifold/inventory"
	"github.com/hollis-labs/manifold/plan"
)

// Plans: a change to an app, run on a sandbox copy with the real tools, shown as a diff and
// checks; apply opens a pull request where that is allowed.

// PlanTopic is published on every plan status and step change: {id, status[, step,
// step_status]}.
const PlanTopic = plan.Topic

// PlanWait is how long manifold_plan waits for its plan to finish.
const PlanWait = 10 * time.Minute

// ModelDiff is how much of the diff manifold_plan hands the model.
const ModelDiff = 20 << 10

// newPlanConfig is the plans' configuration at Start; tests replace it.
var newPlanConfig = func(h module.Host) plan.Config {
	return plan.ConfigFromEnv(filepath.Join(h.DataDir(), "plans"))
}

// planManagers holds each started module's plan manager (the module's struct is in
// manifold.go, which this slice does not change).
var planManagers sync.Map // *mod -> *plan.Manager

func (m *mod) plans() (*plan.Manager, error) {
	if v, ok := planManagers.Load(m); ok {
		return v.(*plan.Manager), nil
	}
	return nil, errors.New("manifold: plans are not started")
}

// startPlans registers the plan routes and services at Start.
func (m *mod) startPlans(h module.Host) {
	cfg := newPlanConfig(h)
	cfg.Resolve = m.resolvePlanApp
	cfg.PrivateRepos = m.privateRepos
	cfg.OnChange = func(e plan.Event) { h.Events().Publish(PlanTopic, e) }
	if pm, err := plan.NewManager(cfg); err != nil {
		h.Log().Error("manifold: plans are not available", "err", err)
	} else {
		planManagers.Store(m, pm)
	}

	h.Handle("POST /plans", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		pm, err := m.plans()
		if err != nil {
			writeErr(w, http.StatusServiceUnavailable, err)
			return
		}
		var in planInput
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
		if err := dec.Decode(&in); err != nil {
			writeErr(w, http.StatusBadRequest, fmt.Errorf("body: %w", err))
			return
		}
		p, err := pm.Submit(in.App, in.Changes)
		if err != nil {
			writeErr(w, submitStatus(err), err)
			return
		}
		writeJSON(w, http.StatusAccepted, p)
	}))
	h.Handle("GET /plans", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		pm, err := m.plans()
		if err != nil {
			writeErr(w, http.StatusServiceUnavailable, err)
			return
		}
		list := pm.List()
		out := make([]plan.Summary, len(list))
		for i, p := range list {
			out[i] = plan.Summary{Plan: p}
		}
		writeJSON(w, http.StatusOK, map[string]any{"plans": out})
	}))
	h.Handle("GET /plans/{id}", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		pm, err := m.plans()
		if err != nil {
			writeErr(w, http.StatusServiceUnavailable, err)
			return
		}
		p, err := pm.Get(r.PathValue("id"))
		if err != nil {
			writeErr(w, http.StatusNotFound, err)
			return
		}
		writeJSON(w, http.StatusOK, p)
	}))
	h.Handle("POST /plans/{id}/apply", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		pm, err := m.plans()
		if err != nil {
			writeErr(w, http.StatusServiceUnavailable, err)
			return
		}
		p, err := pm.Apply(r.Context(), r.PathValue("id"))
		if err != nil {
			writeErr(w, applyStatus(err), err)
			return
		}
		writeJSON(w, http.StatusOK, p)
	}))
}

// stopPlans releases what startPlans holds.
func (m *mod) stopPlans() {
	if v, ok := planManagers.LoadAndDelete(m); ok {
		v.(*plan.Manager).Close()
	}
}

// resolvePlanApp finds the app a plan names in the cached inventory.
func (m *mod) resolvePlanApp(ref string) (inventory.App, inventory.Line, error) {
	if m.svc == nil {
		return inventory.App{}, inventory.Line{}, plan.ErrNoInventory
	}
	inv, _ := m.svc.Peek()
	if inv == nil {
		m.svc.Revalidate(false)
		return inventory.App{}, inventory.Line{}, plan.ErrNoInventory
	}
	app, ok := inv.Find(ref)
	if !ok {
		return inventory.App{}, inventory.Line{}, fmt.Errorf("%w: %q (manifold_apps lists them)", plan.ErrUnknownApp, ref)
	}
	return app, inv.Line, nil
}

type planInput struct {
	App     string        `json:"app"`
	Changes []plan.Change `json:"changes"`
}

func submitStatus(err error) int {
	switch {
	case errors.Is(err, plan.ErrBadInput):
		return http.StatusBadRequest
	case errors.Is(err, plan.ErrUnknownApp):
		return http.StatusNotFound
	case errors.Is(err, plan.ErrNoInventory):
		return http.StatusServiceUnavailable
	}
	return http.StatusInternalServerError
}

func applyStatus(err error) int {
	switch {
	case errors.Is(err, plan.ErrNotFound):
		return http.StatusNotFound
	case errors.Is(err, plan.ErrNotReady):
		return http.StatusConflict
	case errors.Is(err, plan.ErrNotAllowed):
		return http.StatusForbidden
	}
	return http.StatusBadGateway
}

// forModel cuts what a model is handed: the diff to ModelDiff, and the output of the steps
// that went well to their last lines.
func forModel(p plan.Plan) plan.Plan {
	if len(p.Diff) > ModelDiff {
		cut := p.Diff[:ModelDiff]
		if i := strings.LastIndexByte(cut, '\n'); i > 0 {
			cut = cut[:i+1]
		}
		p.Diff, p.DiffTruncated = cut, true
	}
	for i, s := range p.Steps {
		if s.Status == plan.StepOK && len(s.OutputTail) > 400 {
			p.Steps[i].OutputTail = "[...]\n" + s.OutputTail[len(s.OutputTail)-400:]
		}
	}
	return p
}

const changesSchema = `{"type":"array","minItems":1,"description":"The changes, applied in order.","items":{"type":"object","required":["kind"],"properties":{` +
	`"kind":{"type":"string","enum":["set_line","add_module","remove_module","set_field"],"description":"set_line moves the Surface pins (go.mod, every @hollis-labs/surface-* package exactly, ui.lock.json) and Substrate to a version, never down; add_module and remove_module edit surface.yaml's modules; set_field sets surface.yaml's title or addr."},` +
	`"surface":{"type":"string","description":"set_line: the Surface release (v0.27.3). Default: the current line."},` +
	`"substrate":{"type":"string","description":"set_line: the Substrate version (a release or pseudo-version). Default: the current line's."},` +
	`"module":{"type":"string","description":"add_module, remove_module: the module id."},` +
	`"field":{"type":"string","enum":["title","addr"]},` +
	`"value":{"type":"string","description":"set_field: the new value."}}}}`

// planTools are the plan agent tools.
func (m *mod) planTools() []module.Tool {
	return []module.Tool{
		{
			Name: "manifold_plan", Level: module.LevelAct,
			Description: "Plan a change to one Manifold app and show what it would do: move it to a Surface/Substrate line (set_line), add or remove a module, or set its title or addr. " +
				"The change is made on a throwaway sandbox copy of the app's repository at its default-branch head, with the real tools (go get, npm install, surface-ui sync, surface generate, go mod tidy), " +
				"then checked (go build, go vet, the copy gate, the typecheck). Returns the plan: each step, each check, the files changed and the unified diff (cut at about 20 KB here; GET the plan for all of it). " +
				"It changes nothing in any repository. Opening a pull request is the separate manifold_plan_apply, allowed only for the repositories on the apply allowlist (apply.allowed and apply.reason say). " +
				"Waits up to 10 minutes for the plan to finish.",
			Input: json.RawMessage(`{"type":"object","required":["app","changes"],"properties":{"app":{"type":"string","description":"App id, repository (owner/name or name) or inventory key."},"changes":` + changesSchema + `}}`),
			Describe: func(in json.RawMessage) string {
				return "Plan a change to the Manifold app " + appArg(in) + " (a sandbox preview)"
			},
			Run: func(ctx context.Context, _ module.Host, in json.RawMessage) (any, error) {
				var a planInput
				if err := json.Unmarshal(in, &a); err != nil {
					return nil, err
				}
				pm, err := m.plans()
				if err != nil {
					return nil, err
				}
				if strings.TrimSpace(a.App) == "" {
					return nil, errors.New("app is required: an app id, a repository or a key")
				}
				p, err := pm.Submit(a.App, a.Changes)
				if errors.Is(err, plan.ErrNoInventory) {
					// The first build: wait for it once, then ask again.
					if _, gerr := m.get(ctx, false); gerr == nil {
						p, err = pm.Submit(a.App, a.Changes)
					}
				}
				if err != nil {
					return nil, err
				}
				wctx, cancel := context.WithTimeout(ctx, PlanWait)
				defer cancel()
				p, err = pm.Wait(wctx, p.ID)
				if err != nil {
					return nil, err
				}
				return forModel(p), nil
			},
		},
		{
			Name: "manifold_plan_apply", Level: module.LevelWrite,
			Description: "Apply a ready plan: commit its diff on its base commit to the branch manifold/plan-<id> of the app's repository, push it and open a pull request. " +
				"Allowed only when the plan is ready, its checks passed, the repository is on the apply allowlist (MANIFOLD_APPLY_REPOS, default hollis-labs/manifold) and a write token exists for its org; " +
				"otherwise it fails with the reason (the plan's apply.reason). Returns the plan with apply.pr_url.",
			Input:    json.RawMessage(`{"type":"object","required":["id"],"properties":{"id":{"type":"string","description":"The plan id (manifold_plan returns it)."}}}`),
			Describe: func(in json.RawMessage) string { return "Open a pull request for the Manifold plan " + idArg(in) },
			Run: func(ctx context.Context, _ module.Host, in json.RawMessage) (any, error) {
				id := idArg(in)
				if id == "" {
					return nil, errors.New("id is required")
				}
				pm, err := m.plans()
				if err != nil {
					return nil, err
				}
				p, err := pm.Apply(ctx, id)
				if err != nil {
					return nil, err
				}
				return forModel(p), nil
			},
		},
	}
}

func idArg(in json.RawMessage) string {
	var a struct{ ID string }
	_ = json.Unmarshal(in, &a)
	return strings.TrimSpace(a.ID)
}

// planViews are the plan's desk views.
func planViews() []module.View {
	return []module.View{{
		ID: "manifold.plan", Title: "Plan", Icon: "git-pull-request", Width: 980, Height: 720, Multi: true, Bare: true,
		Render: module.Component("manifold/plan"),
		Describe: func(_ context.Context, _ module.Host, w module.Window) (module.WindowContext, error) {
			if id, _ := w.Args["plan"].(string); id != "" {
				return module.WindowContext{Kind: "data", Ref: "manifold:plan:" + id}, nil
			}
			// A plan window opened for an app, before it has a plan: the app.
			if ref, _ := w.Args["app"].(string); ref != "" {
				return module.WindowContext{Kind: "data", Ref: "manifold:" + ref}, nil
			}
			return module.WindowContext{Kind: "data", Ref: "manifold:plans"}, nil
		},
	}}
}

// privateRepos are the private repositories the inventory last saw: the Go modules a plan must
// fetch directly. Before the first inventory, every repository in the orgs counts as private.
func (m *mod) privateRepos() []string {
	if m.svc == nil {
		return nil
	}
	inv, _ := m.svc.Peek()
	if inv == nil {
		out := make([]string, 0, len(inventory.DefaultOrgs))
		for _, o := range inventory.DefaultOrgs {
			out = append(out, o)
		}
		return out
	}
	var out []string
	for _, r := range inv.Repos {
		if r.Private {
			out = append(out, r.Repo)
		}
	}
	return out
}

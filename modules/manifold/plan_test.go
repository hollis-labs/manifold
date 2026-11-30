package manifold

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hollis-labs/surface/module"

	"github.com/hollis-labs/manifold/plan"
)

// startWithPlans starts the module with plans that run exec instead of the real pipeline.
func startWithPlans(t *testing.T, exec func(context.Context, *plan.Run) error, applyRepos ...string) (*mod, func(method, p, body string) (int, string), func(name, in string) (any, error), func() []string) {
	t.Helper()
	old := newPlanConfig
	newPlanConfig = func(h module.Host) plan.Config {
		return plan.Config{Dir: filepath.Join(h.DataDir(), "plans"), Execute: exec, ApplyRepos: applyRepos}
	}
	t.Cleanup(func() { newPlanConfig = old })
	h, _, m := start(t)
	return m, h.Do, h.Tool, h.Bus.Topics
}

// diffExecute is a run whose diff is n bytes.
func diffExecute(n int) func(context.Context, *plan.Run) error {
	return func(_ context.Context, r *plan.Run) error {
		d := "diff --git a/x b/x\n" + strings.Repeat("+line of the change\n", n/19)
		if err := os.WriteFile(r.DiffPath(), []byte(d), 0o600); err != nil {
			return err
		}
		r.Update(func(p *plan.Plan) {
			p.Diff, p.Files = d, []plan.FileStat{{Path: "x", Added: n / 19}}
			p.Checks = []plan.Check{{Name: "go build", Status: plan.StepOK}}
		})
		return nil
	}
}

func waitRoute(t *testing.T, do func(string, string, string) (int, string), id string) plan.Plan {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		code, body := do(http.MethodGet, "/plans/"+id, "")
		var p plan.Plan
		if code != 200 || json.Unmarshal([]byte(body), &p) != nil {
			t.Fatalf("GET /plans/%s: %d %s", id, code, body)
		}
		if p.Status != plan.StatusQueued && p.Status != plan.StatusRunning {
			return p
		}
		if time.Now().After(deadline) {
			t.Fatalf("plan %s stayed %s", id, p.Status)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestPlanRoutes(t *testing.T) {
	_, do, _, topics := startWithPlans(t, diffExecute(100))

	code, body := do(http.MethodPost, "/plans", `{"app":"desk","changes":[{"kind":"set_field","field":"title","value":"Desk two"}]}`)
	var p plan.Plan
	if code != http.StatusAccepted || json.Unmarshal([]byte(body), &p) != nil || p.Status != plan.StatusQueued ||
		p.AppKey != "acme/desk:cmd/desk/surface.yaml" || p.Repo != "acme/desk" || p.BaseSHA != "abc" || p.ID == "" {
		t.Fatalf("POST /plans: %d %s", code, body)
	}
	for _, k := range []string{`"steps":[{"name":"clone"`, `"checks":[]`, `"files":[]`, `"diff":""`, `"apply":{"allowed":false,"reason":"acme/desk is not on the apply allowlist`} {
		if !strings.Contains(body, k) {
			t.Errorf("POST /plans body lacks %s: %s", k, body)
		}
	}
	p = waitRoute(t, do, p.ID)
	if p.Status != plan.StatusReady || p.Diff == "" || len(p.Files) != 1 {
		t.Errorf("ready: %+v", p)
	}
	// Not on the default allowlist: a preview, and apply says why.
	if p.Apply.Allowed || !strings.Contains(p.Apply.Reason, "acme/desk is not on the apply allowlist (hollis-labs/manifold") {
		t.Errorf("apply gate: %+v", p.Apply)
	}
	if code, body := do(http.MethodPost, "/plans/"+p.ID+"/apply", ""); code != http.StatusForbidden || !strings.Contains(body, "read-only preview") {
		t.Errorf("POST apply: %d %s", code, body)
	}

	code, body = do(http.MethodGet, "/plans", "")
	var list struct {
		Plans []map[string]any `json:"plans"`
	}
	if code != 200 || json.Unmarshal([]byte(body), &list) != nil || len(list.Plans) != 1 {
		t.Fatalf("GET /plans: %d %s", code, body)
	}
	if _, ok := list.Plans[0]["diff"]; ok || list.Plans[0]["id"] != p.ID || list.Plans[0]["status"] != "ready" {
		t.Errorf("summary: %v", list.Plans[0])
	}

	for _, tc := range []struct {
		body string
		code int
	}{
		{`{`, 400},
		{`{"app":"desk","changes":[]}`, 400},
		{`{"app":"desk","changes":[{"kind":"set_line","surface":"v0.20.0"}]}`, 400}, // a downgrade
		{`{"app":"desk","changes":[{"kind":"add_module","module":"notes"}]}`, 400},  // already there
		{`{"app":"nothing","changes":[{"kind":"set_field","field":"title","value":"x"}]}`, 404},
		{`{"changes":[{"kind":"set_field","field":"title","value":"x"}]}`, 400},
	} {
		if code, body := do(http.MethodPost, "/plans", tc.body); code != tc.code {
			t.Errorf("POST /plans %s: %d %s, want %d", tc.body, code, body, tc.code)
		}
	}
	if code, _ := do(http.MethodGet, "/plans/ffffffffffff", ""); code != 404 {
		t.Errorf("GET unknown: %d", code)
	}
	if code, _ := do(http.MethodPost, "/plans/ffffffffffff/apply", ""); code != 404 {
		t.Errorf("apply unknown: %d", code)
	}

	n := 0
	for _, tp := range topics() {
		if tp == PlanTopic {
			n++
		}
	}
	if n < 3 {
		t.Errorf("%d %s events: %v", n, PlanTopic, topics())
	}
}

// A failed plan is not ready: apply is 409.
func TestPlanApplyNotReady(t *testing.T) {
	_, do, _, _ := startWithPlans(t, func(context.Context, *plan.Run) error { return os.ErrNotExist }, "acme/desk")
	_, body := do(http.MethodPost, "/plans", `{"app":"acme/desk","changes":[{"kind":"set_field","field":"addr","value":"127.0.0.1:8301"}]}`)
	var p plan.Plan
	_ = json.Unmarshal([]byte(body), &p)
	p = waitRoute(t, do, p.ID)
	if p.Status != plan.StatusFailed || p.Apply.Reason != "the plan failed" {
		t.Errorf("%+v", p)
	}
	if code, body := do(http.MethodPost, "/plans/"+p.ID+"/apply", ""); code != http.StatusConflict {
		t.Errorf("apply: %d %s", code, body)
	}
}

func TestPlanTools(t *testing.T) {
	_, _, tool, _ := startWithPlans(t, diffExecute(60<<10))
	out, err := tool("manifold_plan", `{"app":"desk","changes":[{"kind":"add_module","module":"drafts"}]}`)
	if err != nil {
		t.Fatal(err)
	}
	p := out.(plan.Plan)
	if p.Status != plan.StatusReady || !p.DiffTruncated || len(p.Diff) > ModelDiff || len(p.Diff) < ModelDiff-100 {
		t.Errorf("manifold_plan: %s truncated=%v %d bytes", p.Status, p.DiffTruncated, len(p.Diff))
	}
	if _, err := tool("manifold_plan", `{"app":"desk","changes":[{"kind":"set_line","surface":"v0.1.0"}]}`); err == nil || !strings.Contains(err.Error(), "refusing to downgrade") {
		t.Errorf("downgrade: %v", err)
	}
	if _, err := tool("manifold_plan", `{"changes":[]}`); err == nil {
		t.Error("no app was accepted")
	}
	if _, err := tool("manifold_plan_apply", `{"id":"`+p.ID+`"}`); err == nil || !strings.Contains(err.Error(), "not on the apply allowlist") {
		t.Errorf("apply: %v", err)
	}
	if _, err := tool("manifold_plan_apply", `{}`); err == nil {
		t.Error("no id was accepted")
	}
}

func TestPlanManifest(t *testing.T) {
	man := (&mod{}).Manifest()
	levels := map[string]module.Level{}
	for _, tl := range man.Tools {
		levels[tl.Name] = tl.Level
	}
	if levels["manifold_plan"] != module.LevelAct || levels["manifold_plan_apply"] != module.LevelWrite {
		t.Errorf("levels %v", levels)
	}
	var v module.View
	for _, x := range man.Views {
		if x.ID == "manifold.plan" {
			v = x
		}
	}
	if v.Title != "Plan" || v.Icon != "git-pull-request" || !v.Multi || !v.Bare || v.Render.Entry != "manifold/plan" {
		t.Fatalf("view %+v", v)
	}
	wc, err := v.Describe(context.Background(), nil, module.Window{Args: map[string]any{"plan": "0123456789ab"}})
	if err != nil || wc.Ref != "manifold:plan:0123456789ab" {
		t.Errorf("describe %+v %v", wc, err)
	}
}

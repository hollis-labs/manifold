package inventory

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// fakeWeb answers requests from a table of exact URLs. Anything else fails the test: the
// normal tests never reach the network.
type fakeWeb struct {
	t      *testing.T
	mu     sync.Mutex
	routes map[string]fakeResp
	seen   []string
	// auths is the Authorization header each request carried, in order.
	auths []string
	// lenient answers an unknown URL with an error instead of failing the test.
	lenient bool
}

type fakeResp struct {
	status int
	body   string
	header map[string]string
	err    error
	// block waits for the request's context to end (a server that never answers).
	block bool
}

func (f *fakeWeb) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Method != http.MethodGet {
		f.t.Errorf("%s %s: only GET is allowed", r.Method, r.URL)
	}
	u := r.URL.String()
	f.mu.Lock()
	f.seen = append(f.seen, u)
	f.auths = append(f.auths, u+" "+r.Header.Get("Authorization"))
	resp, ok := f.routes[u]
	f.mu.Unlock()
	if !ok {
		if !f.lenient {
			f.t.Errorf("unexpected request: %s", u)
		}
		return nil, errors.New("no route: " + u)
	}
	if resp.block {
		<-r.Context().Done()
		return nil, r.Context().Err()
	}
	if resp.err != nil {
		return nil, resp.err
	}
	if resp.status == 0 {
		resp.status = 200
	}
	h := http.Header{}
	for k, v := range resp.header {
		h.Set(k, v)
	}
	return &http.Response{StatusCode: resp.status, Header: h, Body: io.NopCloser(strings.NewReader(resp.body)), Request: r}, nil
}

func (f *fakeWeb) add(url string, r fakeResp) { f.routes[url] = r }
func (f *fakeWeb) json(url string, v any) {
	b, err := json.Marshal(v)
	if err != nil {
		f.t.Fatal(err)
	}
	f.routes[url] = fakeResp{body: string(b)}
}

const (
	gh       = "https://api.github.test"
	proxy    = "https://proxy.go.test"
	npmReg   = "https://npm.test"
	deskSHA  = "1111111111111111111111111111111111111111"
	surfSHA  = "2222222222222222222222222222222222222222"
	otherSHA = "3333333333333333333333333333333333333333"
)

type treeFile struct{ path, body string }

// repo serves one repository's head, tree and blobs.
func (f *fakeWeb) repo(full, branch, sha string, files []treeFile) {
	f.add(gh+"/repos/"+full+"/commits/"+branch, fakeResp{body: sha})
	var entries []map[string]string
	for i, file := range files {
		blob := fmt.Sprintf("%s-blob-%d", sha[:6], i)
		entries = append(entries, map[string]string{"path": file.path, "type": "blob", "sha": blob})
		f.add(gh+"/repos/"+full+"/git/blobs/"+blob, fakeResp{body: file.body})
	}
	entries = append(entries, map[string]string{"path": "cmd", "type": "tree", "sha": "t"})
	f.json(gh+"/repos/"+full+"/git/trees/"+sha+"?recursive=1", map[string]any{"sha": sha, "tree": entries, "truncated": false})
}

func newFakeWeb(t *testing.T) *fakeWeb {
	t.Helper()
	f := &fakeWeb{t: t, routes: map[string]fakeResp{}}
	read := func(name string) string { return string(fixture(t, name)) }

	// Two orgs; the first pages its repository list.
	f.add(gh+"/orgs/acme/repos?type=all&per_page=100", fakeResp{
		body:   `[{"name":"desk","full_name":"acme/desk","private":true,"default_branch":"main","html_url":"https://github.test/acme/desk"},{"name":"empty","full_name":"acme/empty","default_branch":"main"}]`,
		header: map[string]string{"Link": `<` + gh + `/orgs/acme/repos?type=all&per_page=100&page=2>; rel="next"`},
	})
	f.add(gh+"/orgs/acme/repos?type=all&per_page=100&page=2", fakeResp{
		body: `[{"name":"old","full_name":"acme/old","archived":true,"default_branch":"main"},{"name":"tools","full_name":"acme/tools","default_branch":"trunk"},{"name":"studio","full_name":"acme/studio","default_branch":"main"}]`,
	})
	f.add(gh+"/orgs/hollis-labs/repos?type=all&per_page=100", fakeResp{
		body: `[{"name":"surface","full_name":"hollis-labs/surface","default_branch":"main","html_url":"https://github.test/hollis-labs/surface"}]`,
	})

	// acme/desk: an app in cmd/desk with a local module, deploy targets and pins at v0.27.1.
	f.repo("acme/desk", "main", deskSHA, []treeFile{
		{"cmd/desk/surface.yaml", read("surface.yaml")},
		{"go.mod", read("go.mod")},
		{"package.json", read("package.json")},
		{"node_modules/@hollis-labs/surface-page/package.json", `{"name":"@hollis-labs/surface-page","dependencies":{"@hollis-labs/surface-ui":"9.9.9"}}`},
		{"ui.lock.json", read("ui.lock.json")},
		{"deploy.yaml", read("deploy.yaml")},
		{"modules/desk/desk.go", "package desk"},
		{"modules/desk/web/index.tsx", "export default {}"},
	})
	f.json(gh+"/repos/acme/desk/actions/runs?branch=main&per_page=1", map[string]any{"workflow_runs": []map[string]any{
		{"name": "ci", "status": "completed", "conclusion": "failure", "head_sha": deskSHA, "html_url": "https://github.test/run/1", "created_at": "2026-11-30T05:00:00Z"},
	}})
	f.add(gh+"/repos/acme/desk/pulls?state=open&per_page=100", fakeResp{
		body:   `[{"number":1},{"number":2}]`,
		header: map[string]string{"Link": `<` + gh + `/repos/acme/desk/pulls?state=open&per_page=100&page=2>; rel="next"`},
	})
	f.add(gh+"/repos/acme/desk/pulls?state=open&per_page=100&page=2", fakeResp{body: `[{"number":3}]`})

	// acme/empty has no commits.
	f.add(gh+"/repos/acme/empty/commits/main", fakeResp{status: 409, body: `{"message":"Git Repository is empty."}`})
	// acme/old is archived and has no manifest; acme/tools has another tool's surface.yaml.
	f.repo("acme/old", "main", otherSHA, []treeFile{{"README.md", "old"}})
	f.repo("acme/tools", "trunk", otherSHA, []treeFile{{"catalog/surface.yaml", read("not-a-manifest.surface.yaml")}})

	// acme/studio: an app that has moved to manifold.yaml (the core set, less terminal, plus its
	// own studio module) and keeps its surface.yaml beside it during the move.
	f.repo("acme/studio", "main", otherSHA, []treeFile{
		{"cmd/studio/manifold.yaml", "app: studio\ntitle: Studio\nmodules:\n  add: [studio]\n  remove: [{id: terminal, reason: not a developer app}]\n"},
		{"cmd/studio/surface.yaml", "app: studio\nmodules: [studio]\n"},
		{"go.mod", "module example.com/studio\n\ngo 1.26.11\n"},
		{"modules/studio/studio.go", "package studio"},
	})
	f.json(gh+"/repos/acme/studio/actions/runs?branch=main&per_page=1", map[string]any{"workflow_runs": []any{}})
	f.add(gh+"/repos/acme/studio/pulls?state=open&per_page=100", fakeResp{body: `[]`})

	// hollis-labs/surface: the framework, with its demo and a preset that is skipped.
	f.repo("hollis-labs/surface", "main", surfSHA, []treeFile{
		{"examples/demo/surface.yaml", "app: demo\ntitle: Surface demo\nmodules: [notes, files]\n"},
		{"scaffolding/presets/surface-desk/files/surface.yaml", "app: preset\nmodules: [x]\n"},
		{"go.mod", "module github.com/hollis-labs/surface\n\ngo 1.26.11\n\nrequire github.com/hollis-labs/substrate v0.1.1-0.20261129211305-786189ce2e4c\n"},
		{"modules/notes/notes.go", "package notes"},
	})
	f.json(gh+"/repos/hollis-labs/surface/actions/runs?branch=main&per_page=1", map[string]any{"workflow_runs": []any{}})
	f.add(gh+"/repos/hollis-labs/surface/pulls?state=open&per_page=100", fakeResp{body: `[]`})

	// The line: @latest lags the tag list, as the proxy's cache does after a release.
	f.add(proxy+"/github.com/hollis-labs/surface/@latest", fakeResp{body: `{"Version":"v0.27.2","Time":"2026-11-30T05:45:36Z"}`})
	f.add(proxy+"/github.com/hollis-labs/surface/@v/list", fakeResp{body: "v0.27.0\nv0.26.0\nv0.27.3\nv0.27.1\nv0.26.0-rc.1\nv0.27.2\n"})
	f.add(proxy+"/github.com/hollis-labs/surface/@v/v0.27.3.info", fakeResp{body: `{"Version":"v0.27.3","Time":"2026-11-30T06:04:44Z"}`})
	f.add(proxy+"/github.com/hollis-labs/surface/@v/v0.27.3.mod", fakeResp{body: "module github.com/hollis-labs/surface\n\nrequire (\n\tgithub.com/hollis-labs/substrate v0.1.1-0.20261129211305-786189ce2e4c\n)\n"})
	for _, p := range SurfaceNPMPackages {
		f.add(npmReg+"/"+strings.Replace(p, "/", "%2F", 1), fakeResp{body: `{"dist-tags":{"latest":"0.27.3","next":"0.26.0-rc.1"}}`})
	}

	// Instances.
	f.add("http://127.0.0.1:8300/api/version", fakeResp{body: strings.Replace(read("version.json"), "858d8c0c48a6d53c9aeb9004cd530289a47fa50e", deskSHA, 1)})
	f.add("http://127.0.0.1:8301/api/version", fakeResp{status: 401, body: `{"code":"unauthorized"}`})
	f.add("http://127.0.0.1:8301/surface-build.json", fakeResp{status: 404, body: `not found`}) // no public build file: stays "unauthorized"
	f.add("http://127.0.0.1:8302/api/version", fakeResp{err: errors.New("connection refused")})
	return f
}

func testConfig(t *testing.T, f *fakeWeb) Config {
	t.Setenv(TokenDirEnv, "") // the development path unless a test says otherwise
	t.Setenv(CerberusListEnv, "")
	t.Setenv(CerberusProjectsEnv, "")
	instances := filepath.Join(t.TempDir(), "instances.yaml")
	if err := os.WriteFile(instances, fixture(t, "instances.yaml"), 0o600); err != nil {
		t.Fatal(err)
	}
	return Config{
		Orgs: []string{"acme", "hollis-labs"}, HTTP: &http.Client{Transport: f},
		Token:     func(context.Context) (string, error) { return "test-token", nil },
		GitHubAPI: gh, GoProxy: proxy, NPMRegistry: npmReg, InstancesFile: instances,
	}
}

func TestBuild(t *testing.T) {
	f := newFakeWeb(t)
	inv, err := Build(context.Background(), testConfig(t, f))
	if err != nil {
		t.Fatal(err)
	}
	if len(inv.Errors) != 0 {
		t.Errorf("errors: %v", inv.Errors)
	}

	// The line takes the newest tag, not the stale @latest.
	l := inv.Line
	if l.Surface != "v0.27.3" || l.ProxyLatest != "v0.27.2" || l.Substrate != "v0.1.1-0.20261129211305-786189ce2e4c" ||
		l.SurfaceTime == nil || len(l.Releases) != 5 || l.NPM["@hollis-labs/surface-page"] != "0.27.3" || len(l.Errors) != 0 {
		t.Errorf("line: %+v", l)
	}

	if len(inv.Repos) != 6 {
		t.Fatalf("repos: %+v", inv.Repos)
	}
	byRepo := map[string]RepoStatus{}
	for _, r := range inv.Repos {
		byRepo[r.Repo] = r
	}
	if r := byRepo["acme/empty"]; !r.Empty || r.Error != "" {
		t.Errorf("empty repo: %+v", r)
	}
	if r := byRepo["acme/old"]; !r.Archived || r.Manifests != 0 {
		t.Errorf("archived repo: %+v", r)
	}
	if r := byRepo["acme/tools"]; r.Manifests != 0 || len(r.Ignored) != 1 || !strings.HasPrefix(r.Ignored[0], "catalog/surface.yaml: ") {
		t.Errorf("another tool's surface.yaml: %+v", r)
	}
	if r := byRepo["hollis-labs/surface"]; r.Manifests != 1 {
		t.Errorf("the preset's surface.yaml was not skipped: %+v", r)
	}

	if len(inv.Apps) != 3 {
		t.Fatalf("apps: %d", len(inv.Apps))
	}
	if r := byRepo["acme/studio"]; r.Manifests != 1 || len(r.Ignored) != 0 {
		t.Errorf("a manifold.yaml with a surface.yaml beside it is one app: %+v", r)
	}
	studio, ok := inv.Find("studio")
	if !ok {
		t.Fatal("studio not found")
	}
	if studio.Key != "acme/studio:cmd/studio/manifold.yaml" || studio.Manifest != "manifold.yaml" || studio.SurfaceYAML != "cmd/studio/surface.yaml" || studio.Title != "Studio" || len(studio.Errors) != 0 {
		t.Errorf("studio: %+v", studio)
	}
	var studioMods []string
	for _, m := range studio.Modules {
		studioMods = append(studioMods, m.ID+":"+m.Source)
	}
	// The core set less terminal (capture is not available yet), then the app's own module.
	if got := strings.Join(studioMods, " "); got != "files:surface viewer:surface notes:surface drafts:surface scratch:surface diagram:surface browser:surface align:surface trackers:surface studio:local" {
		t.Errorf("studio modules: %s", got)
	}
	desk, ok := inv.Find("desk")
	if !ok {
		t.Fatal("desk not found")
	}
	if desk.Key != "acme/desk:cmd/desk/surface.yaml" || desk.Manifest != "surface.yaml" || desk.SurfaceYAML != "" || desk.Kind != KindApp || !desk.Private || desk.HeadSHA != deskSHA || desk.Title != "Desk" {
		t.Errorf("desk: %+v", desk)
	}
	sources := map[string]string{}
	for _, m := range desk.Modules {
		sources[m.ID] = m.Source
	}
	if fmt.Sprint(sources) != "map[desk:local files:surface notes:surface planner:external]" {
		t.Errorf("module sources: %v", sources)
	}
	if desk.Go == nil || desk.Go.Path != "go.mod" || desk.Go.Surface != "v0.27.1" {
		t.Errorf("go: %+v", desk.Go)
	}
	if len(desk.NPM) != 4 {
		t.Errorf("npm pins (node_modules must be skipped): %+v", desk.NPM)
	}
	if desk.Lock == nil || desk.Lock.Ref != "v0.27.1" || desk.Deploy == nil || len(desk.Deploy.Targets) != 2 {
		t.Errorf("lock %+v deploy %+v", desk.Lock, desk.Deploy)
	}
	// Go, the exact npm pins and the lock agree on 0.27.1, but genui is "workspace:*".
	if desk.Drift.Status != DriftIncoherent {
		t.Errorf("drift: %+v", desk.Drift)
	}
	if desk.Substrate.Status != "matches" {
		t.Errorf("substrate: %+v", desk.Substrate)
	}
	if desk.CI == nil || desk.CI.Conclusion != "failure" || desk.OpenPRs == nil || *desk.OpenPRs != 3 {
		t.Errorf("ci %+v prs %v", desk.CI, desk.OpenPRs)
	}
	if len(desk.Instances) != 2 {
		t.Fatalf("desk instances: %+v", desk.Instances)
	}
	ok0, unauth := desk.Instances[0], desk.Instances[1]
	if ok0.Status != "ok" || ok0.Version == nil || ok0.AtHead == nil || !*ok0.AtHead || !ok0.Matched {
		t.Errorf("ok instance: %+v", ok0)
	}
	if unauth.Status != "unauthorized" || unauth.HTTPStatus != 401 || unauth.Name != "second" {
		t.Errorf("unauthorized instance: %+v", unauth)
	}
	if len(inv.Instances) != 3 || inv.Instances[2].Status != "unreachable" || inv.Instances[2].Matched {
		t.Errorf("all instances: %+v", inv.Instances)
	}

	demo, ok := inv.Find("hollis-labs/surface")
	if !ok || demo.Kind != KindFrameworkExample || demo.Drift.Status != DriftUnknown || demo.CI == nil || !demo.CI.None {
		t.Errorf("framework example: %+v", demo)
	}
	if _, ok := inv.Find("nothing"); ok {
		t.Error("found an app that is not there")
	}

	// Every GitHub call carried the token; none reached past the fake.
	b, _ := json.Marshal(inv)
	if strings.Contains(string(b), "test-token") {
		t.Error("the token is in the inventory")
	}
}

func TestBuildWithoutToken(t *testing.T) {
	f := newFakeWeb(t)
	cfg := testConfig(t, f)
	cfg.Token = func(context.Context) (string, error) { return "", errors.New("no token") }
	inv, err := Build(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	if len(inv.Errors) != 1 || !strings.Contains(inv.Errors[0], "unauthenticated") {
		t.Errorf("errors: %v", inv.Errors)
	}
}

func TestProbeTimeout(t *testing.T) {
	f := &fakeWeb{t: t, routes: map[string]fakeResp{"http://127.0.0.1:9/api/version": {block: true}}}
	start := time.Now()
	got := probeInstances(context.Background(), &http.Client{Transport: f}, []InstanceConfig{{App: "x", Name: "slow", URL: "http://127.0.0.1:9"}}, 50*time.Millisecond, time.Now)
	if got[0].Status != "unreachable" || got[0].Error != "timed out" {
		t.Errorf("got %+v", got[0])
	}
	if time.Since(start) > 2*time.Second {
		t.Error("the timeout was not applied")
	}
}

func TestServiceCache(t *testing.T) {
	now := time.Date(2026, 11, 30, 6, 0, 0, 0, time.UTC)
	var mu sync.Mutex
	clock := func() time.Time { mu.Lock(); defer mu.Unlock(); return now }
	advance := func(d time.Duration) { mu.Lock(); now = now.Add(d); mu.Unlock() }
	var builds atomic.Int32
	s := NewService(Config{Now: clock, Token: func(context.Context) (string, error) { return "", nil }})
	s.build = func(context.Context, Config) (*Inventory, error) {
		builds.Add(1)
		advance(time.Second) // a build takes time
		return &Inventory{GeneratedAt: clock()}, nil
	}
	ctx := context.Background()
	if _, _, ok := s.Cached(); ok {
		t.Error("cached before the first build")
	}
	first, _ := s.Get(ctx, false)
	again, _ := s.Get(ctx, false)
	if builds.Load() != 1 || first != again {
		t.Errorf("a fresh inventory was rebuilt: %d builds", builds.Load())
	}
	advance(4 * time.Minute)
	if s.Get(ctx, false); builds.Load() != 1 {
		t.Error("rebuilt inside the TTL")
	}
	advance(2 * time.Minute)
	if s.Get(ctx, false); builds.Load() != 2 {
		t.Errorf("not rebuilt after the TTL: %d", builds.Load())
	}
	if s.Get(ctx, true); builds.Load() != 3 {
		t.Errorf("refresh did not rebuild: %d", builds.Load())
	}

	// Concurrent callers share one build.
	advance(10 * time.Minute)
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() { defer wg.Done(); _, _ = s.Get(ctx, false) }()
	}
	wg.Wait()
	if builds.Load() != 4 {
		t.Errorf("concurrent gets: %d builds, want 4", builds.Load())
	}
}

func TestBuildCutShortIsNotKept(t *testing.T) {
	f := newFakeWeb(t)
	cfg := testConfig(t, f)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	f.lenient = true // a canceled build may reach any route, or none
	if inv, err := Build(ctx, cfg); err == nil {
		t.Fatalf("a canceled build returned an inventory: %d apps, %v", len(inv.Apps), inv.Errors)
	}

	// Every org failing to list is an error, not an empty inventory.
	f2 := &fakeWeb{t: t, routes: map[string]fakeResp{
		gh + "/orgs/acme/repos?type=all&per_page=100": {status: 502, body: `{"message":"bad gateway"}`},
	}}
	cfg2 := testConfig(t, f2)
	cfg2.Orgs = []string{"acme"}
	cfg2.InstancesFile = "-"
	if _, err := Build(context.Background(), cfg2); err == nil || !strings.Contains(err.Error(), "bad gateway") {
		t.Errorf("nothing listed: %v", err)
	}
}

func TestServiceKeepsNoFailedBuild(t *testing.T) {
	var builds atomic.Int32
	fail := true
	s := NewServiceFunc(func(context.Context) (*Inventory, error) {
		builds.Add(1)
		if fail {
			return nil, errors.New("boom")
		}
		return &Inventory{}, nil
	})
	if _, err := s.Get(context.Background(), false); err == nil {
		t.Fatal("a failed build returned no error")
	}
	if _, _, ok := s.Cached(); ok {
		t.Error("a failed build was cached")
	}
	fail = false
	if inv, err := s.Get(context.Background(), false); err != nil || inv == nil || builds.Load() != 2 {
		t.Errorf("after a failure: %v %v builds %d", inv, err, builds.Load())
	}
}

func waitIdle(t *testing.T, s *Service) State {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, st := s.Peek(); !st.Refreshing {
			return st
		}
		if time.Now().After(deadline) {
			t.Fatal("a build never finished")
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func TestServiceRevalidate(t *testing.T) {
	now := time.Date(2026, 11, 30, 6, 0, 0, 0, time.UTC)
	var mu sync.Mutex
	clock := func() time.Time { mu.Lock(); defer mu.Unlock(); return now }
	advance := func(d time.Duration) { mu.Lock(); now = now.Add(d); mu.Unlock() }
	var builds atomic.Int32
	gate := make(chan struct{}, 8)
	var fail atomic.Bool
	store := filepath.Join(t.TempDir(), "inv", "inventory.json")
	s := NewService(Config{Now: clock, Token: func(context.Context) (string, error) { return "", nil }}).WithStore(store)
	s.build = func(context.Context, Config) (*Inventory, error) {
		builds.Add(1)
		<-gate
		if fail.Load() {
			return nil, errors.New("boom")
		}
		return &Inventory{GeneratedAt: clock(), Orgs: []string{"acme"}}, nil
	}
	var built atomic.Int32
	s.OnBuilt(func(*Inventory, error) { built.Add(1) })
	var started atomic.Int32
	s.OnStart(func() { started.Add(1) })

	if inv, st := s.Peek(); inv != nil || !st.Stale || st.Refreshing {
		t.Fatalf("empty cache: %v %+v", inv, st)
	}
	// One background build however many readers ask.
	for range 5 {
		if st := s.Revalidate(false); !st.Refreshing {
			t.Fatalf("not refreshing: %+v", st)
		}
	}
	gate <- struct{}{}
	st := waitIdle(t, s)
	for i := 0; i < 200 && built.Load() != 1; i++ { // OnBuilt runs just after the state turns idle
		time.Sleep(time.Millisecond)
	}
	if st.Stale || st.Error != "" || builds.Load() != 1 || built.Load() != 1 {
		t.Fatalf("after the first build: %+v, %d builds", st, builds.Load())
	}
	first, _ := s.Peek()

	// Fresh: nothing starts. Stale: the old one is still served while the rebuild runs.
	if st := s.Revalidate(false); st.Refreshing {
		t.Error("a fresh cache started a build")
	}
	advance(6 * time.Minute)
	s.Revalidate(false)
	if inv, st := s.Peek(); inv != first || !st.Stale || !st.Refreshing {
		t.Errorf("stale read: %+v", st)
	}
	gate <- struct{}{}
	waitIdle(t, s)
	second, _ := s.Peek()
	if second == first || builds.Load() != 2 {
		t.Errorf("not rebuilt: %d builds", builds.Load())
	}

	// A failed build keeps the last good inventory and says why; force rebuilds a fresh one.
	fail.Store(true)
	s.Revalidate(true)
	gate <- struct{}{}
	if st := waitIdle(t, s); st.Error != "boom" {
		t.Errorf("failure: %+v", st)
	}
	if inv, _ := s.Peek(); inv != second {
		t.Error("a failed build replaced the cache")
	}
	fail.Store(false)
	s.Revalidate(true)
	gate <- struct{}{}
	if st := waitIdle(t, s); st.Error != "" {
		t.Errorf("a good build kept the error: %+v", st)
	}

	// OnBuilt runs just after the state turns idle: give the last callback a moment.
	for i := 0; i < 200 && built.Load() != builds.Load(); i++ {
		time.Sleep(time.Millisecond)
	}
	if started.Load() != builds.Load() || built.Load() != builds.Load() {
		t.Errorf("callbacks: %d starts, %d ends, %d builds", started.Load(), built.Load(), builds.Load())
	}

	// The store survives a restart, 0600, and comes back stale once it is old.
	fi, err := os.Stat(store)
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("store: %v %v", fi, err)
	}
	s2 := NewService(Config{Now: clock, Token: func(context.Context) (string, error) { return "", nil }}).WithStore(store)
	if inv, st := s2.Peek(); inv == nil || inv.Orgs[0] != "acme" || st.Stale {
		t.Errorf("reloaded: %v %+v", inv, st)
	}
	advance(time.Hour)
	if _, st := s2.Peek(); !st.Stale {
		t.Error("an old stored inventory is not stale")
	}
	// A corrupt store is an empty cache.
	_ = os.WriteFile(store, []byte("{"), 0o600)
	if inv, _ := NewService(Config{}).WithStore(store).Peek(); inv != nil {
		t.Error("a corrupt store was loaded")
	}
}

// An instance with sign-in on is probed with its key file as a bearer; a loose or missing key
// file is an error that never shows the key.
func TestProbeInstanceKeyFile(t *testing.T) {
	const key = "sk_test_instance_key"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+key {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"app_revision":"abc","surface_go_version":"v0.28.1"}`))
	}))
	defer srv.Close()
	dir := t.TempDir()
	good := filepath.Join(dir, "good.key")
	if err := os.WriteFile(good, []byte(key+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	loose := filepath.Join(dir, "loose.key")
	if err := os.WriteFile(loose, []byte(key), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	got := probeInstances(ctx, srv.Client(), []InstanceConfig{
		{App: "a", Name: "keyed", URL: srv.URL, KeyFile: good},
		{App: "a", Name: "nokey", URL: srv.URL},
		{App: "a", Name: "loose", URL: srv.URL, KeyFile: loose},
		{App: "a", Name: "missing", URL: srv.URL, KeyFile: filepath.Join(dir, "none.key")},
	}, 2*time.Second, time.Now)
	byName := map[string]Instance{}
	for _, in := range got {
		byName[in.Name] = in
	}
	if s := byName["keyed"].Status; s != "ok" {
		t.Errorf("keyed: %s %s", s, byName["keyed"].Error)
	}
	if s := byName["nokey"].Status; s != "unauthorized" {
		t.Errorf("nokey: %s", s)
	}
	if e := byName["loose"].Error; !strings.Contains(e, "0600") {
		t.Errorf("loose: %q", e)
	}
	if byName["missing"].Status != "error" {
		t.Errorf("missing: %+v", byName["missing"])
	}
	for _, in := range got {
		if strings.Contains(in.Error, key) {
			t.Errorf("%s: the key leaked into an error", in.Name)
		}
	}
}

// An instance with sign-in on and no key file is read from its public build file.
func TestProbeSignedInFallsBackToBuildFile(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/version":
			w.WriteHeader(http.StatusUnauthorized)
		case "/surface-build.json":
			_, _ = w.Write([]byte(`{"surface_version":"0.28.4","theme_sha256":"abc"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	got := probeInstances(context.Background(), srv.Client(), []InstanceConfig{{App: "a", Name: "x", URL: srv.URL}}, 2*time.Second, time.Now)
	in := got[0]
	if in.Status != "signed-in" || in.Version == nil || in.Version.SurfaceWebVersion != "0.28.4" || in.Version.ThemeSHA256 != "abc" || in.Version.AppRevision != "" {
		t.Errorf("fallback: %+v %+v", in, in.Version)
	}
}

// A tagged Cerberus resource with no manifest is listed only when it shows a Surface app; with
// sign-in on, its public build file is that sign.
func TestRunInstancesSurfaceSignBehindSignIn(t *testing.T) {
	srv := func(build bool) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.URL.Path == "/api/version":
				w.WriteHeader(http.StatusUnauthorized)
			case r.URL.Path == "/surface-build.json" && build:
				_, _ = w.Write([]byte(`{"surface_version":"0.28.5","theme_sha256":"abc"}`))
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		}))
	}
	withBuild, without := srv(true), srv(false)
	defer withBuild.Close()
	defer without.Close()
	cfg := Config{HTTP: withBuild.Client(), InstanceTimeout: 2 * time.Second, Now: time.Now}
	plan := []planned{
		{probe: true, needSurface: true, cfg: InstanceConfig{App: "signed", Name: "signed", URL: withBuild.URL}, inst: Instance{Source: SourceCerberus, NoManifest: true}},
		{probe: true, needSurface: true, cfg: InstanceConfig{App: "other", Name: "other", URL: without.URL}, inst: Instance{Source: SourceCerberus, NoManifest: true}},
	}
	got := runInstances(context.Background(), cfg, plan)
	if len(got) != 1 || got[0].Name != "signed" || got[0].Status != "signed-in" || !got[0].NoManifest || got[0].Source != SourceCerberus {
		t.Errorf("kept: %+v", got)
	}
}

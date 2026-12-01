package plan

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hollis-labs/manifold/inventory"
)

// Test tokens: short and plainly fake.
const (
	readTok  = "tok-READ-0123"
	writeTok = "tok-WRITE-4567"
)

func needUnix(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fake tools are shell scripts")
	}
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
}

// gitT runs git for the test's own setup, with no user or system configuration.
func gitT(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + t.TempDir(), "GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=Test", "GIT_AUTHOR_EMAIL=test@example.com", "GIT_COMMITTER_NAME=Test", "GIT_COMMITTER_EMAIL=test@example.com"}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// fakeRemote is a bare repository holding testdata/repo on main, and its head.
func fakeRemote(t *testing.T) (string, string) {
	t.Helper()
	bare := filepath.Join(t.TempDir(), "desk.git")
	gitT(t, filepath.Dir(bare), "init", "-q", "--bare", "-b", "main", bare)
	gitT(t, bare, "config", "uploadpack.allowAnySHA1InWant", "true")
	work := t.TempDir()
	if err := os.CopyFS(work, os.DirFS("testdata/repo")); err != nil {
		t.Fatal(err)
	}
	gitT(t, work, "init", "-q", "-b", "main")
	gitT(t, work, "add", "-A")
	gitT(t, work, "commit", "-q", "-m", "desk")
	gitT(t, work, "push", "-q", bare, "main")
	return bare, gitT(t, work, "rev-parse", "HEAD")
}

// fakeTools are go, npm and npx stand-ins that do what the real ones would to the files, log
// their environment and print the token and the git config, so the test sees the scrubbing.
func fakeTools(t *testing.T, envLog string) string {
	t.Helper()
	bin := t.TempDir()
	common := "#!/bin/sh\necho \"$(basename \"$0\") $*\"\nenv >> '" + envLog + "'\necho 'the token is " + readTok + "'\n" +
		"grep extraHeader \"$HOME/.gitconfig\" 2>/dev/null\n"
	scripts := map[string]string{
		"go": common + `case "$1" in
get) printf '// %s\n' "$2" >> go.mod ;;
tool|run) mkdir -p gen && echo "// generated: $*" > gen/desk.go ;;
esac
`,
		"npm": common + `case "$1" in
install) mkdir -p node_modules/.bin && touch node_modules/.bin/surface-ui && echo '{"lockfileVersion": 3}' > package-lock.json ;;
esac
`,
		"npx": common + `case "$3" in
--help) echo "usage: ui.mjs init | add <item...> | sync | verify | status" ;;
sync) mkdir -p src/components/ui && echo "synced" > src/components/ui/button.tsx ;;
esac
`,
	}
	for name, body := range scripts {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(body), 0o755); err != nil { //nolint:gosec // a test script
			t.Fatal(err)
		}
	}
	return bin
}

func tokenDir(t *testing.T, org, tok string) string {
	t.Helper()
	d := t.TempDir()
	if err := os.WriteFile(filepath.Join(d, org), []byte(tok+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return d
}

type events struct {
	mu  sync.Mutex
	all []Event
}

func (e *events) add(ev Event) { e.mu.Lock(); e.all = append(e.all, ev); e.mu.Unlock() }
func (e *events) list() []Event {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]Event(nil), e.all...)
}

func newManager(t *testing.T, cfg Config) *Manager {
	t.Helper()
	m, err := NewManager(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	return m
}

func wait(t *testing.T, m *Manager, id string) Plan {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	p, err := m.Wait(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if !p.terminal() {
		t.Fatalf("plan still %s", p.Status)
	}
	return p
}

// The whole run against a local remote with stand-in tools, then Apply against a fake
// GitHub API: the clone, the edits, every step and check, the diff, the scrubbing of every
// output, the clean environment, the sandbox's removal, and the pull request.
func TestPipelineAndApply(t *testing.T) {
	needUnix(t)
	t.Setenv("GITHUB_TOKEN", "do-not-inherit")
	bare, sha := fakeRemote(t)
	envLog := filepath.Join(t.TempDir(), "env.log")
	bin := fakeTools(t, envLog)

	var prReq struct {
		auth string
		path string
		body map[string]any
	}
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		prReq.auth, prReq.path = r.Header.Get("Authorization"), r.Method+" "+r.URL.Path
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &prReq.body)
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"html_url":"https://github.example/acme/desk/pull/7","number":7}`))
	}))
	defer api.Close()

	var ev events
	dir := t.TempDir()
	m := newManager(t, Config{
		Dir:           dir,
		Resolve:       func(string) (inventory.App, inventory.Line, error) { return testApp(sha), testLine, nil },
		TokenDir:      tokenDir(t, "acme", readTok),
		WriteTokenDir: tokenDir(t, "acme", writeTok),
		ApplyRepos:    []string{"acme/desk"},
		Author:        "Plan Bot <plan-bot@example.com>",
		Orgs:          []string{"acme"},
		GitHubAPI:     api.URL,
		GitURL:        func(string) string { return "file://" + bare },
		PATH:          bin + ":/usr/bin:/bin",
		StepTimeout:   30 * time.Second,
		OnChange:      ev.add,
	})
	q, err := m.Submit("desk", []Change{
		{Kind: KindSetLine},
		{Kind: KindSetField, Field: "title", Value: "Desk (plan test)"},
		{Kind: KindAddModule, Module: "notes"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if q.Status != StatusQueued || q.BaseSHA != sha || q.Apply.Allowed || q.Apply.Reason != "the plan is still queued" {
		t.Errorf("queued: %+v", q)
	}
	p := wait(t, m, q.ID)
	if p.Status != StatusReady {
		t.Fatalf("status %s: %s\n%+v", p.Status, p.Error, p.Steps)
	}

	want := map[string]string{
		stepClone: StepOK, stepEdit: StepOK, stepGetSurf: StepOK, // Substrate already on the line: no step
		stepNPM: StepOK, stepUISync: StepOK, stepGenerate: StepOK, stepTidy: StepOK,
		stepGoGen: StepSkipped, // testdata/repo has no //go:generate
	}
	for _, s := range p.Steps {
		if want[s.Name] != s.Status {
			t.Errorf("step %s: %s, want %s\n%s", s.Name, s.Status, want[s.Name], s.OutputTail)
		}
		if s.Status == StepOK && s.Name != stepEdit && s.Name != stepClone {
			// Every tool printed the token and the git config's header: both are scrubbed.
			if !strings.Contains(s.OutputTail, "the token is [redacted]") || !strings.Contains(s.OutputTail, "Authorization: Basic [redacted]") {
				t.Errorf("step %s output not scrubbed as expected:\n%s", s.Name, s.OutputTail)
			}
		}
	}
	if len(p.Steps) != len(want) {
		t.Errorf("%d steps", len(p.Steps))
	}
	for _, c := range p.Checks {
		if c.Status != StepOK {
			t.Errorf("check %s: %s %s", c.Name, c.Status, c.Detail)
		}
	}
	if len(p.Checks) != 6 { // go build, go vet, go test, ui:verify, typecheck, web build
		t.Errorf("checks %+v", p.Checks)
	}
	files := map[string]FileStat{}
	for _, f := range p.Files {
		files[f.Path] = f
	}
	for _, f := range []string{"cmd/desk/surface.yaml", "go.mod", "package.json", "package-lock.json", "ui.lock.json", "gen/desk.go", "src/components/ui/button.tsx"} {
		if _, ok := files[f]; !ok {
			t.Errorf("%s not in the diff: %+v", f, p.Files)
		}
	}
	if f := files["cmd/desk/surface.yaml"]; f.Added != 2 || f.Removed != 1 {
		t.Errorf("surface.yaml counts %+v", f)
	}
	for _, s := range []string{"+title: Desk (plan test)", "+  - notes", `+    "@hollis-labs/surface-page": "0.27.3"`, `+  "ref": "v0.27.3"`, "+// github.com/hollis-labs/surface@v0.27.3"} {
		if !strings.Contains(p.Diff, s) {
			t.Errorf("diff lacks %q", s)
		}
	}
	if strings.Contains(p.Diff, "node_modules") {
		t.Error("node_modules entered the diff")
	}

	// Nothing kept carries a token; the sandbox is gone; the record and the diff stay.
	secretForms := []string{readTok, writeTok, base64.StdEncoding.EncodeToString([]byte("x-access-token:" + readTok))}
	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		b, _ := os.ReadFile(path)
		for _, s := range secretForms {
			if strings.Contains(string(b), s) {
				t.Errorf("%s holds a token", path)
			}
		}
		return nil
	})
	if _, err := os.Stat(filepath.Join(dir, p.ID)); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the sandbox was not removed: %v", err)
	}
	for _, f := range []string{p.ID + ".json", p.ID + ".diff"} {
		if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
			t.Errorf("%s: %v", f, err)
		}
	}
	// The tools' environment: no token of any kind, nothing inherited but PATH.
	envs, _ := os.ReadFile(envLog)
	for _, s := range append(secretForms, "do-not-inherit", "GITHUB_TOKEN") {
		if strings.Contains(string(envs), s) {
			t.Errorf("the tools' environment carried %q", s)
		}
	}
	for _, s := range []string{"GOFLAGS=-mod=mod", "GOPRIVATE=github.com/acme", "GONOSUMDB=github.com/acme", "HOME=" + filepath.Join(dir, p.ID, "home")} {
		if !strings.Contains(string(envs), s) {
			t.Errorf("the tools' environment lacks %q", s)
		}
	}

	// Events: queued, running, each step's changes, ready.
	got := ev.list()
	if got[0].Status != StatusQueued || got[len(got)-1].Status != StatusReady {
		t.Errorf("events %+v", got)
	}
	steps := 0
	for _, e := range got {
		if e.Step != "" {
			steps++
		}
	}
	if steps < len(want) {
		t.Errorf("%d step events", steps)
	}

	// Apply: allowed, pushes the branch, opens the pull request with the write token.
	if !p.Apply.Allowed || p.Apply.Reason != "" {
		t.Fatalf("apply gate: %+v", p.Apply)
	}
	a, err := m.Apply(context.Background(), p.ID)
	if err != nil {
		t.Fatal(err)
	}
	branch := "manifold/plan-" + p.ID
	if a.Status != StatusApplied || a.Apply.PRURL != "https://github.example/acme/desk/pull/7" || a.Apply.Branch != branch || a.Apply.Allowed {
		t.Errorf("applied: %+v", a.Apply)
	}
	if prReq.auth != "Bearer "+writeTok || prReq.path != "POST /repos/acme/desk/pulls" ||
		prReq.body["head"] != branch || prReq.body["base"] != "main" {
		t.Errorf("pull request call: %s %+v", prReq.path, prReq.body)
	}
	body, _ := prReq.body["body"].(string)
	if !strings.Contains(body, "| go build | ok |") || !strings.Contains(body, "| web build | ok | npm run build") || !strings.HasSuffix(strings.TrimSpace(body), "Generated by the Manifold App Manager (plan "+p.ID+").") {
		t.Errorf("pull request body:\n%s", body)
	}
	if title, _ := prReq.body["title"].(string); !strings.HasPrefix(title, "Move Surface to v0.27.3") {
		t.Errorf("title %q", title)
	}
	if author := gitT(t, bare, "log", "-1", "--format=%an <%ae>", branch); author != "Plan Bot <plan-bot@example.com>" {
		t.Errorf("author %q", author)
	}
	if parent := gitT(t, bare, "rev-parse", branch+"^"); parent != sha {
		t.Errorf("the commit's parent is %s, want the base %s", parent, sha)
	}
	if y := gitT(t, bare, "show", branch+":cmd/desk/surface.yaml"); !strings.Contains(y, "title: Desk (plan test)") || !strings.Contains(y, "  - notes") {
		t.Errorf("pushed surface.yaml:\n%s", y)
	}
	if _, err := m.Apply(context.Background(), p.ID); !errors.Is(err, ErrNotReady) {
		t.Errorf("a second apply: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, p.ID)); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the apply sandbox was not removed: %v", err)
	}
}

// A clone without a usable token fails, and says why in the plan's error.
func TestPipelineCloneFailureSaysWhy(t *testing.T) {
	needUnix(t)
	m := newManager(t, Config{
		Dir: t.TempDir(),
		Resolve: func(string) (inventory.App, inventory.Line, error) {
			return testApp("0123456789abcdef0123456789abcdef01234567"), testLine, nil
		},
		TokenDir: t.TempDir(), // no file for acme
		Orgs:     []string{"acme"},
		GitURL:   func(string) string { return "file://" + filepath.Join(t.TempDir(), "missing.git") },
	})
	q, err := m.Submit("desk", []Change{{Kind: KindSetField, Field: "title", Value: "X"}})
	if err != nil {
		t.Fatal(err)
	}
	p := wait(t, m, q.ID)
	if p.Status != StatusFailed || !strings.Contains(p.Error, "clone") || !strings.Contains(p.Error, "acme does not exist") {
		t.Errorf("%s: %s", p.Status, p.Error)
	}
	if p.Steps[0].Status != StepFailed || p.Steps[1].Status != StepSkipped {
		t.Errorf("steps %+v", p.Steps)
	}
	if p.Apply.Allowed {
		t.Error("a failed plan may be applied")
	}
}

func TestRunCmdScrubs(t *testing.T) {
	needUnix(t)
	var sec secrets
	sec.add(readTok)
	b64 := base64.StdEncoding.EncodeToString([]byte("x-access-token:" + readTok))
	res := runCmd(context.Background(), t.TempDir(), []string{"PATH=/usr/bin:/bin"}, 10*time.Second, sec,
		"sh", "-c", "echo token "+readTok+"; echo header "+b64+"; echo failing >&2; exit 3")
	if res.Err == nil || res.Err.Error() != "exit status 3" {
		t.Errorf("err %v", res.Err)
	}
	if strings.Contains(res.Output, readTok) || strings.Contains(res.Output, b64) ||
		!strings.Contains(res.Output, "token [redacted]") || !strings.Contains(res.Output, "header [redacted]") || !strings.Contains(res.Output, "failing") {
		t.Errorf("output %q", res.Output)
	}
	// Long output keeps its tail, scrubbed, and says it was cut.
	res = runCmd(context.Background(), t.TempDir(), []string{"PATH=/usr/bin:/bin"}, 10*time.Second, sec,
		"sh", "-c", "i=0; while [ $i -lt 3000 ]; do echo line $i "+readTok+"; i=$((i+1)); done")
	if len(res.Output) > TailBytes+100 || strings.Contains(res.Output, readTok) ||
		!strings.HasPrefix(res.Output, "[... earlier output not kept]") || !strings.Contains(res.Output, "line 2999 [redacted]") {
		t.Errorf("tail: %d bytes, %q", len(res.Output), res.Output[:min(200, len(res.Output))])
	}
	// The time limit kills it.
	res = runCmd(context.Background(), t.TempDir(), []string{"PATH=/usr/bin:/bin"}, 200*time.Millisecond, sec, "sh", "-c", "sleep 30")
	if res.Err == nil || !strings.Contains(res.Err.Error(), "timed out") || res.Took > 10*time.Second {
		t.Errorf("timeout: %v after %s", res.Err, res.Took)
	}
}

// A plan starts from the default branch as it is now, not the head the inventory cached.
func TestPlanBasesOnLiveHead(t *testing.T) {
	needUnix(t)
	bare, cached := fakeRemote(t)
	work := t.TempDir()
	gitT(t, work, "clone", "-q", bare, ".")
	if err := os.WriteFile(filepath.Join(work, "NEWER.md"), []byte("a commit after the inventory read\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitT(t, work, "add", "-A")
	gitT(t, work, "commit", "-q", "-m", "newer")
	gitT(t, work, "push", "-q", "origin", "main")
	live := gitT(t, work, "rev-parse", "HEAD")

	m := newManager(t, Config{
		Dir:         t.TempDir(),
		Resolve:     func(string) (inventory.App, inventory.Line, error) { return testApp(cached), testLine, nil },
		Orgs:        []string{"acme"},
		GitURL:      func(string) string { return "file://" + bare },
		PATH:        fakeTools(t, filepath.Join(t.TempDir(), "env.log")) + ":/usr/bin:/bin",
		StepTimeout: 30 * time.Second,
	})
	q, err := m.Submit("desk", []Change{{Kind: KindSetField, Field: "title", Value: "Desk (live head)"}})
	if err != nil {
		t.Fatal(err)
	}
	p := wait(t, m, q.ID)
	if p.Status != StatusReady {
		t.Fatalf("status %s: %s\n%+v", p.Status, p.Error, p.Steps)
	}
	if p.BaseSHA != live {
		t.Errorf("base %s, want the branch's tip %s (cached %s)", p.BaseSHA, live, cached)
	}
}

func TestHasGoGenerate(t *testing.T) {
	dir := t.TempDir()
	write := func(rel, body string) {
		t.Helper()
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("main.go", "package main\n\nfunc main() {}\n")
	write("node_modules/x/gen.go", "package x\n\n//go:generate echo no\n")
	write(".hidden/gen.go", "package h\n\n//go:generate echo no\n")
	if hasGoGenerate(dir) {
		t.Error("found a directive in node_modules or a dot-directory")
	}
	write("catalog/catalog.go", "package catalog\n\n//go:generate go run ./gen\n")
	if !hasGoGenerate(dir) {
		t.Error("missed catalog/catalog.go's directive")
	}
	dir2 := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir2, "a.go"), []byte("//go:generate echo first line\npackage a\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !hasGoGenerate(dir2) {
		t.Error("missed a directive on the first line")
	}
}

// Only the private repositories go to GitHub directly; the rest come through the module proxy.
func TestToolEnvPrivate(t *testing.T) {
	get := func(env []string, key string) string {
		for _, e := range env {
			if strings.HasPrefix(e, key+"=") {
				return strings.TrimPrefix(e, key+"=")
			}
		}
		return "<unset>"
	}
	env := toolEnv(Config{Orgs: []string{"acme", "beta"}}, "/h", "/t", "/c")
	if got := get(env, "GOPRIVATE"); got != "github.com/acme,github.com/beta" {
		t.Errorf("orgs: GOPRIVATE=%s", got)
	}
	env = toolEnv(Config{Orgs: []string{"acme"}, PrivateRepos: func() []string { return []string{"acme/secret", "acme/app"} }}, "/h", "/t", "/c")
	if got, nosum := get(env, "GOPRIVATE"), get(env, "GONOSUMDB"); got != "github.com/acme/secret,github.com/acme/app" || nosum != "github.com/acme" {
		t.Errorf("repos: GOPRIVATE=%s GONOSUMDB=%s", got, nosum)
	}
	for _, e := range env {
		if strings.HasPrefix(e, "GOPROXY=") || strings.HasPrefix(e, "GONOPROXY=") {
			t.Errorf("%s: the default proxy must apply", e)
		}
	}
}

func TestSurfaceSubmodules(t *testing.T) {
	mod := []byte("module example.com/desk\n\nrequire github.com/hollis-labs/surface/extra v0.0.0-1\n\nrequire (\n\tgithub.com/hollis-labs/surface v0.27.3\n\tgithub.com/hollis-labs/surface/scaffolding v0.0.0-20261130060444-53c45ae08051\n\tgithub.com/hollis-labs/surfaceother v1.0.0\n\tgithub.com/hollis-labs/surface/scaffolding v0.0.0-20261130060444-53c45ae08051 // indirect\n)\n")
	got := surfaceSubmodules(mod)
	if strings.Join(got, ",") != "github.com/hollis-labs/surface/extra,github.com/hollis-labs/surface/scaffolding" {
		t.Errorf("submodules: %v", got)
	}
	if got := surfaceSubmodules([]byte("module x\n\nrequire github.com/hollis-labs/surface v0.27.3\n")); len(got) != 0 {
		t.Errorf("none expected: %v", got)
	}
}

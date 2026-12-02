package plan

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hollis-labs/manifold/inventory"
)

// fakeExecute is a run that changes one file and passes its checks, without git or tools.
func fakeExecute(ctx context.Context, r *Run) error {
	if err := os.WriteFile(r.DiffPath(), []byte("diff --git a/x b/x\n"), 0o600); err != nil {
		return err
	}
	r.Update(func(p *Plan) {
		p.Files = []FileStat{{Path: "x", Added: 1}}
		p.Diff = "diff --git a/x b/x\n"
		p.Checks = []Check{{Name: "go build", Status: StepOK}}
	})
	return nil
}

func resolveRepo(repo string) func(string) (inventory.App, inventory.Line, error) {
	return func(ref string) (inventory.App, inventory.Line, error) {
		if ref == "nothing" {
			return inventory.App{}, inventory.Line{}, ErrUnknownApp
		}
		a := testApp("abc")
		a.Repo = repo
		return a, testLine, nil
	}
}

func submitReady(t *testing.T, m *Manager) Plan {
	t.Helper()
	q, err := m.Submit("desk", []Change{{Kind: KindSetField, Field: "title", Value: "X"}})
	if err != nil {
		t.Fatal(err)
	}
	p := wait(t, m, q.ID)
	if p.Status != StatusReady {
		t.Fatalf("%s: %s", p.Status, p.Error)
	}
	return p
}

// apply.allowed and apply.reason say why a plan cannot be applied, and Apply refuses with
// the same reason.
func TestApplyGate(t *testing.T) {
	// Not on the allowlist (the default one): a read-only preview, whatever the tokens.
	m := newManager(t, Config{Dir: t.TempDir(), Resolve: resolveRepo("hollis-labs/exo"), Execute: fakeExecute,
		WriteTokenDir: tokenDir(t, "hollis-labs", writeTok)})
	p := submitReady(t, m)
	if p.Apply.Allowed || !strings.Contains(p.Apply.Reason, "hollis-labs/exo is not on the apply allowlist (hollis-labs/manifold, from MANIFOLD_APPLY_REPOS)") {
		t.Errorf("not allowlisted: %+v", p.Apply)
	}
	if _, err := m.Apply(context.Background(), p.ID); !errors.Is(err, ErrNotAllowed) || !strings.Contains(err.Error(), "read-only preview") {
		t.Errorf("apply: %v", err)
	}

	// Allowlisted, no write-token directory.
	m = newManager(t, Config{Dir: t.TempDir(), Resolve: resolveRepo("hollis-labs/manifold"), Execute: fakeExecute})
	p = submitReady(t, m)
	if p.Apply.Allowed || p.Apply.Reason != "github token for hollis-labs: no GitHub token: MANIFOLD_GITHUB_WRITE_TOKEN_DIR is not set" {
		t.Errorf("no write dir: %+v", p.Apply)
	}
	if _, err := m.Apply(context.Background(), p.ID); !errors.Is(err, ErrNotAllowed) {
		t.Errorf("apply: %v", err)
	}

	// Allowlisted, a directory without the org's file.
	m = newManager(t, Config{Dir: t.TempDir(), Resolve: resolveRepo("hollis-labs/manifold"), Execute: fakeExecute,
		WriteTokenDir: tokenDir(t, "hollis-skunkworks", writeTok)})
	p = submitReady(t, m)
	if p.Apply.Allowed || !strings.Contains(p.Apply.Reason, "MANIFOLD_GITHUB_WRITE_TOKEN_DIR/hollis-labs does not exist") {
		t.Errorf("no write token: %+v", p.Apply)
	}

	// Allowlisted with a token: allowed. The token never shows.
	m = newManager(t, Config{Dir: t.TempDir(), Resolve: resolveRepo("hollis-labs/manifold"), Execute: fakeExecute,
		WriteTokenDir: tokenDir(t, "hollis-labs", writeTok)})
	p = submitReady(t, m)
	if !p.Apply.Allowed || p.Apply.Reason != "" {
		t.Errorf("allowed: %+v", p.Apply)
	}
	b, _ := json.Marshal(p)
	if strings.Contains(string(b), writeTok) {
		t.Error("the plan carries the write token")
	}

	// The allowlist from the environment.
	t.Setenv(ApplyReposEnv, " acme/desk , hollis-labs/exo")
	t.Setenv(WriteTokenDirEnv, tokenDir(t, "hollis-labs", writeTok))
	cfg := ConfigFromEnv(t.TempDir())
	cfg.Resolve, cfg.Execute = resolveRepo("hollis-labs/exo"), fakeExecute
	m = newManager(t, cfg)
	if p = submitReady(t, m); !p.Apply.Allowed {
		t.Errorf("env allowlist: %+v", p.Apply)
	}

	// A failed check blocks it; a failed plan is not ready (409).
	m = newManager(t, Config{Dir: t.TempDir(), Resolve: resolveRepo("hollis-labs/manifold"), WriteTokenDir: tokenDir(t, "hollis-labs", writeTok),
		Execute: func(ctx context.Context, r *Run) error {
			if err := fakeExecute(ctx, r); err != nil {
				return err
			}
			r.Update(func(p *Plan) { p.Checks = append(p.Checks, Check{Name: "go vet", Status: StepFailed}) })
			return nil
		}})
	if p = submitReady(t, m); p.Apply.Allowed || p.Apply.Reason != "the check go vet failed" {
		t.Errorf("failed check: %+v", p.Apply)
	}
	m = newManager(t, Config{Dir: t.TempDir(), Resolve: resolveRepo("hollis-labs/manifold"), WriteTokenDir: tokenDir(t, "hollis-labs", writeTok),
		Execute: func(context.Context, *Run) error { return errors.New("boom") }})
	q, _ := m.Submit("desk", []Change{{Kind: KindSetField, Field: "title", Value: "X"}})
	p = wait(t, m, q.ID)
	if p.Status != StatusFailed || p.Error != "boom" || p.Apply.Reason != "the plan failed" {
		t.Errorf("failed: %+v", p)
	}
	if _, err := m.Apply(context.Background(), p.ID); !errors.Is(err, ErrNotReady) {
		t.Errorf("apply a failed plan: %v", err)
	}
	if _, err := m.Apply(context.Background(), "000000000000"); !errors.Is(err, ErrNotFound) {
		t.Errorf("apply unknown: %v", err)
	}
}

// Plans run one at a time, in order; the list is newest first; a restart keeps the records
// and fails what was interrupted.
func TestQueueListAndRestart(t *testing.T) {
	dir := t.TempDir()
	release := make(chan struct{})
	running := make(chan string, 4)
	var ev events
	var mu sync.Mutex
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	tick := func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		now = now.Add(time.Second)
		return now
	}
	m, err := NewManager(Config{Dir: dir, Resolve: resolveRepo("acme/desk"), OnChange: ev.add, Now: tick,
		Execute: func(ctx context.Context, r *Run) error {
			running <- r.ID
			select {
			case <-release:
			case <-ctx.Done():
				return ctx.Err()
			}
			return fakeExecute(ctx, r)
		}})
	if err != nil {
		t.Fatal(err)
	}
	a, _ := m.Submit("desk", []Change{{Kind: KindSetField, Field: "title", Value: "A"}})
	b, _ := m.Submit("desk", []Change{{Kind: KindSetField, Field: "title", Value: "B"}})
	if got := <-running; got != a.ID {
		t.Fatalf("ran %s first", got)
	}
	if p, _ := m.Get(b.ID); p.Status != StatusQueued {
		t.Errorf("b is %s while a runs", p.Status)
	}
	list := m.List()
	if len(list) != 2 || list[0].ID != b.ID || list[1].Status != StatusRunning {
		t.Errorf("list %+v", list)
	}
	// Stop while a runs and b waits: both are failed on the next start.
	m.Close()
	m2 := newManager(t, Config{Dir: dir, Resolve: resolveRepo("acme/desk"), Execute: fakeExecute})
	for _, id := range []string{a.ID, b.ID} {
		p, err := m2.Get(id)
		if err != nil || p.Status != StatusFailed || !strings.HasPrefix(p.Error, "interrupted") {
			t.Errorf("%s after restart: %+v %v", id, p, err)
		}
		for _, s := range p.Steps {
			if s.Status == StepPending || s.Status == StepRunning {
				t.Errorf("step %s left %s", s.Name, s.Status)
			}
		}
	}
	if _, err := m2.Get("ffffffffffff"); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown: %v", err)
	}
	// Submit errors.
	if _, err := m2.Submit("nothing", []Change{{Kind: KindSetField, Field: "title", Value: "A"}}); !errors.Is(err, ErrUnknownApp) {
		t.Errorf("unknown app: %v", err)
	}
	if _, err := m2.Submit("desk", nil); !errors.Is(err, ErrBadInput) {
		t.Errorf("no changes: %v", err)
	}
	if got := ev.list(); len(got) < 3 || got[0] != (Event{ID: a.ID, Status: StatusQueued}) {
		t.Errorf("events %+v", got)
	}
}

func TestSummaryOmitsDiffAndOutput(t *testing.T) {
	p := Plan{ID: "abc", Diff: "diff --git", Steps: []Step{{Name: "clone", Status: StepOK, OutputTail: "long output"}}}
	b, err := json.Marshal(Summary{Plan: p})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), `"diff"`) || strings.Contains(string(b), "long output") || !strings.Contains(string(b), `"name":"clone"`) {
		t.Errorf("%s", b)
	}
	// The plan itself keeps both.
	if p.Steps[0].OutputTail != "long output" {
		t.Error("Summary changed the plan")
	}
	full, _ := json.Marshal(p)
	if !strings.Contains(string(full), `"diff":"diff --git"`) || !strings.Contains(string(full), `"apply":{"allowed":false}`) {
		t.Errorf("%s", full)
	}
}

func TestReadToken(t *testing.T) {
	d := t.TempDir()
	_ = os.WriteFile(filepath.Join(d, "empty"), []byte("\n"), 0o600)
	_ = os.WriteFile(filepath.Join(d, "two"), []byte("a b"), 0o600)
	for org, want := range map[string]string{
		"empty": "is empty", "two": "does not hold a single token", "none": "does not exist", "../x": "not an org name",
	} {
		if _, err := readToken(d, WriteTokenDirEnv, org); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", org, err)
		}
	}
}

// A worker finishing another plan must not overtake a blocked queued callback.
func TestQueueWaitsForPublication(t *testing.T) {
	firstRelease := make(chan struct{})
	queued := make(chan struct{})
	publishRelease := make(chan struct{})
	started := make(chan string, 3)
	var once sync.Once
	t.Cleanup(func() { once.Do(func() { close(publishRelease) }) })
	var m *Manager
	m = newManager(t, Config{Dir: t.TempDir(), Resolve: resolveRepo("acme/desk"),
		OnChange: func(e Event) {
			if e.Status == StatusQueued {
				// Callbacks remain outside the manager lock.
				if _, err := m.Get(e.ID); err != nil {
					t.Error(err)
				}
				if len(m.List()) == 2 {
					close(queued)
					<-publishRelease
				}
			}
		},
		Execute: func(ctx context.Context, r *Run) error {
			started <- r.ID
			if r.Changes[0].Value == "A" {
				select {
				case <-firstRelease:
				case <-ctx.Done():
					return ctx.Err()
				}
			}
			return nil
		},
	})
	a, err := m.Submit("desk", []Change{{Kind: KindSetField, Field: "title", Value: "A"}})
	if err != nil {
		t.Fatal(err)
	}
	if got := <-started; got != a.ID {
		t.Fatalf("first start: %s", got)
	}
	second := make(chan Plan, 1)
	go func() {
		p, err := m.Submit("desk", []Change{{Kind: KindSetField, Field: "title", Value: "B"}})
		if err != nil {
			t.Error(err)
		}
		second <- p
	}()
	<-queued
	close(firstRelease)
	if p := wait(t, m, a.ID); p.Status != StatusReady {
		t.Fatalf("first: %+v", p)
	}
	select {
	case id := <-started:
		t.Errorf("plan %s ran before queued callback returned", id)
	case <-time.After(50 * time.Millisecond):
	}
	once.Do(func() { close(publishRelease) })
	b := <-second
	if p := wait(t, m, b.ID); p.Status != StatusReady {
		t.Fatalf("second: %+v", p)
	}
}

func TestQueuePublicationCanCloseManager(t *testing.T) {
	var m *Manager
	m = newManager(t, Config{Dir: t.TempDir(), Resolve: resolveRepo("acme/desk"),
		OnChange: func(e Event) {
			if e.Status == StatusQueued {
				m.Close()
			}
		},
		Execute: func(context.Context, *Run) error { t.Error("ran after callback closed manager"); return nil },
	})
	done := make(chan struct{})
	go func() {
		defer close(done)
		if _, err := m.Submit("desk", []Change{{Kind: KindSetField, Field: "title", Value: "X"}}); err != nil {
			t.Error(err)
		}
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Close blocked in queued callback")
	}
}

func TestQueuePublicationPanicReleasesWorker(t *testing.T) {
	var id string
	m := newManager(t, Config{Dir: t.TempDir(), Resolve: resolveRepo("acme/desk"),
		OnChange: func(e Event) {
			if e.Status == StatusQueued {
				id = e.ID
				panic("notification failed")
			}
		},
		Execute: func(context.Context, *Run) error { return nil },
	})
	func() {
		defer func() {
			if recover() != "notification failed" {
				t.Error("missing callback panic")
			}
		}()
		_, _ = m.Submit("desk", []Change{{Kind: KindSetField, Field: "title", Value: "X"}})
	}()
	if p := wait(t, m, id); p.Status != StatusReady {
		t.Fatalf("after recovered callback panic: %+v", p)
	}
}

func TestQueuePublicationCanSubmitInOrder(t *testing.T) {
	started := make(chan string, 2)
	var m *Manager
	var second Plan
	m = newManager(t, Config{Dir: t.TempDir(), Resolve: resolveRepo("acme/desk"),
		OnChange: func(e Event) {
			if e.Status != StatusQueued {
				return
			}
			p, err := m.Get(e.ID)
			if err != nil {
				t.Error(err)
				return
			}
			if p.Changes[0].Value == "A" {
				second, err = m.Submit("desk", []Change{{Kind: KindSetField, Field: "title", Value: "B"}})
				if err != nil {
					t.Error(err)
				}
			}
		},
		Execute: func(_ context.Context, r *Run) error { started <- r.ID; return nil },
	})
	first, err := m.Submit("desk", []Change{{Kind: KindSetField, Field: "title", Value: "A"}})
	if err != nil {
		t.Fatal(err)
	}
	if p := wait(t, m, second.ID); p.Status != StatusReady {
		t.Fatalf("second: %+v", p)
	}
	if a, b := <-started, <-started; a != first.ID || b != second.ID {
		t.Fatalf("execution order: %s, %s", a, b)
	}
}

package plan

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/hollis-labs/manifold/inventory"
)

// StepTimeout bounds each tool run and each check.
const StepTimeout = 5 * time.Minute

// ErrNotFound is an unknown plan id.
var ErrNotFound = errors.New("no such plan")

// ErrNotReady is an apply of a plan that is not ready (409).
var ErrNotReady = errors.New("the plan is not ready")

// ErrNotAllowed is an apply the gate refuses (403); the error says why.
var ErrNotAllowed = errors.New("apply is not allowed")

var idRe = regexp.MustCompile(`^[0-9a-f]{12}$`)

// Config is where plans live and what they may use.
type Config struct {
	// Dir holds the plan records (<id>.json), the full diffs (<id>.diff), the sandboxes
	// (<id>/, removed when a run ends) and the tools' caches (.cache/).
	Dir string
	// Resolve names an app and gives the current line. It returns ErrUnknownApp or
	// ErrNoInventory.
	Resolve func(ref string) (inventory.App, inventory.Line, error)
	// TokenDir is the read-token directory (inventory.TokenDirEnv). Unset: clone without a
	// token (public repositories only). There is no other fallback.
	TokenDir string
	// WriteTokenDir is the write-token directory (WriteTokenDirEnv). Unset: nothing can be
	// applied.
	WriteTokenDir string
	// ApplyRepos are the repositories Apply may open pull requests on.
	ApplyRepos []string
	// Author is Apply's commit author, "Name <email>".
	Author string
	// Orgs are the orgs whose read tokens the sandbox's git may use for private Go modules.
	Orgs []string
	// PrivateRepos are the private repositories ("owner/name") in those orgs, which Go must
	// fetch directly with a token. Everything else comes through the public module proxy, which
	// also serves versions of repositories since removed from GitHub. Nil: every repository in
	// Orgs is treated as private.
	PrivateRepos func() []string
	// GitHubAPI is the REST base URL (default inventory.DefaultGitHubAPI).
	GitHubAPI string
	// GitURL is the clone URL of owner/name (default https://github.com/<repo>.git).
	GitURL func(repo string) string
	// PATH is the tools' PATH (default the server's).
	PATH string
	// StepTimeout bounds each step and check (default StepTimeout).
	StepTimeout time.Duration
	HTTP        *http.Client
	Now         func() time.Time
	// OnChange is told every status and step change.
	OnChange func(Event)
	// Execute runs one plan; nil is the real pipeline. Tests replace it.
	Execute func(ctx context.Context, r *Run) error
}

// ConfigFromEnv is the service's configuration: the token directories, the allowlist and
// the author from the environment.
func ConfigFromEnv(dir string) Config {
	c := Config{
		Dir:           dir,
		TokenDir:      os.Getenv(inventory.TokenDirEnv),
		WriteTokenDir: os.Getenv(WriteTokenDirEnv),
		Author:        os.Getenv(AuthorEnv),
	}
	for _, r := range strings.Split(os.Getenv(ApplyReposEnv), ",") {
		if r = strings.TrimSpace(r); r != "" {
			c.ApplyRepos = append(c.ApplyRepos, r)
		}
	}
	return c
}

func (c Config) withDefaults() Config {
	if len(c.ApplyRepos) == 0 {
		c.ApplyRepos = DefaultApplyRepos
	}
	if !authorRe.MatchString(strings.TrimSpace(c.Author)) {
		c.Author = DefaultAuthor
	}
	if len(c.Orgs) == 0 {
		c.Orgs = inventory.DefaultOrgs
	}
	if c.GitHubAPI == "" {
		c.GitHubAPI = inventory.DefaultGitHubAPI
	}
	c.GitHubAPI = strings.TrimRight(c.GitHubAPI, "/")
	if c.GitURL == nil {
		c.GitURL = func(repo string) string { return "https://github.com/" + repo + ".git" }
	}
	if c.PATH == "" {
		c.PATH = os.Getenv("PATH")
	}
	if c.StepTimeout <= 0 {
		c.StepTimeout = StepTimeout
	}
	if c.HTTP == nil {
		c.HTTP = &http.Client{Timeout: 60 * time.Second}
	}
	if c.Now == nil {
		c.Now = time.Now
	}
	return c
}

// Manager keeps the plans, runs them one at a time and applies them.
type Manager struct {
	cfg Config

	mu      sync.Mutex
	plans   map[string]*Plan
	done    map[string]chan struct{}
	queue   []queuedPlan
	applies map[string]bool
	// apps carries each queued plan's app from Submit to its run: the record keeps only the
	// app's key, the run needs its pins as the inventory read them.
	apps map[string]inventory.App

	wake   chan struct{}
	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

// queuedPlan becomes runnable only after its queued notification returns.
// The worker waits outside mu so callbacks can read, submit, or close the manager.
type queuedPlan struct {
	id        string
	published <-chan struct{}
}

// NewManager loads the stored plans and starts the worker. A plan that was queued or running
// when the server stopped is failed: its sandbox is gone.
func NewManager(cfg Config) (*Manager, error) {
	cfg = cfg.withDefaults()
	if cfg.Dir == "" {
		return nil, errors.New("plan: no directory")
	}
	if err := os.MkdirAll(cfg.Dir, 0o700); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	m := &Manager{cfg: cfg, plans: map[string]*Plan{}, done: map[string]chan struct{}{}, applies: map[string]bool{}, apps: map[string]inventory.App{},
		wake: make(chan struct{}, 1), ctx: ctx, cancel: cancel}
	m.load()
	m.wg.Add(1)
	go m.worker()
	return m, nil
}

// Close stops the worker; a running plan is canceled and fails.
func (m *Manager) Close() {
	m.cancel()
	m.wg.Wait()
}

func (m *Manager) load() {
	entries, _ := os.ReadDir(m.cfg.Dir)
	now := m.cfg.Now().UTC()
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() {
			if idRe.MatchString(name) {
				removeAll(filepath.Join(m.cfg.Dir, name)) // a sandbox left by a stop
			}
			continue
		}
		id, ok := strings.CutSuffix(name, ".json")
		if !ok || !idRe.MatchString(id) {
			continue
		}
		b, err := os.ReadFile(filepath.Join(m.cfg.Dir, name))
		if err != nil {
			continue
		}
		var p Plan
		if json.Unmarshal(b, &p) != nil || p.ID != id {
			continue
		}
		if !p.terminal() {
			p.Status, p.Error, p.FinishedAt = StatusFailed, "interrupted: the server stopped while the plan was "+p.Status, &now
			for i := range p.Steps {
				if p.Steps[i].Status == StepRunning || p.Steps[i].Status == StepPending {
					p.Steps[i].Status = StepSkipped
				}
			}
			m.persist(&p)
		}
		m.plans[id] = &p
		ch := make(chan struct{})
		close(ch)
		m.done[id] = ch
	}
}

// Submit checks the request, records a queued plan and queues it.
func (m *Manager) Submit(ref string, changes []Change) (Plan, error) {
	if m.cfg.Resolve == nil {
		return Plan{}, ErrNoInventory
	}
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return Plan{}, badf("app is required: an app id, a repository or a key")
	}
	app, line, err := m.cfg.Resolve(ref)
	if err != nil {
		return Plan{}, err
	}
	norm, err := Normalize(app, line, changes)
	if err != nil {
		return Plan{}, err
	}
	id, err := newID()
	if err != nil {
		return Plan{}, err
	}
	p := &Plan{
		ID: id, AppKey: app.Key, AppID: app.ID, Repo: app.Repo, Path: app.Path, BaseSHA: app.HeadSHA,
		DefaultBranch: app.DefaultBranch, Changes: norm, Status: StatusQueued,
		Steps: plannedSteps(app, norm), Checks: []Check{}, Files: []FileStat{},
		CreatedAt: m.cfg.Now().UTC(),
	}
	m.mu.Lock()
	m.plans[id] = p
	m.done[id] = make(chan struct{})
	published := make(chan struct{})
	m.queue = append(m.queue, queuedPlan{id: id, published: published})
	m.apps[id] = app
	m.persist(p)
	out := m.view(p)
	m.mu.Unlock()
	// Release the worker even if a caller recovers a notification panic.
	defer func() {
		close(published)
		select {
		case m.wake <- struct{}{}:
		default:
		}
	}()
	m.publish(Event{ID: id, Status: StatusQueued})
	return out, nil
}

// Get is one plan.
func (m *Manager) Get(id string) (Plan, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.plans[id]
	if !ok {
		return Plan{}, ErrNotFound
	}
	return m.view(p), nil
}

// List is every plan, newest first.
func (m *Manager) List() []Plan {
	m.mu.Lock()
	out := make([]Plan, 0, len(m.plans))
	for _, p := range m.plans {
		out = append(out, m.view(p))
	}
	m.mu.Unlock()
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.After(out[j].CreatedAt)
		}
		return out[i].ID > out[j].ID
	})
	return out
}

// Wait waits until the plan is ready, failed or applied, or ctx ends, and returns it.
func (m *Manager) Wait(ctx context.Context, id string) (Plan, error) {
	m.mu.Lock()
	ch, ok := m.done[id]
	m.mu.Unlock()
	if !ok {
		return Plan{}, ErrNotFound
	}
	select {
	case <-ch:
	case <-ctx.Done():
	}
	return m.Get(id)
}

// view is a copy of p with the apply gate filled in. m.mu is held.
func (m *Manager) view(p *Plan) Plan {
	c := p.clone()
	c.Apply.Allowed, c.Apply.Reason = m.gate(p)
	return c
}

// update changes a plan under the lock, stores it and tells the listeners.
func (m *Manager) update(id string, fn func(p *Plan), ev func(p *Plan) Event) {
	m.mu.Lock()
	p, ok := m.plans[id]
	if !ok {
		m.mu.Unlock()
		return
	}
	fn(p)
	m.persist(p)
	e := ev(p)
	m.mu.Unlock()
	m.publish(e)
}

func statusEvent(p *Plan) Event { return Event{ID: p.ID, Status: p.Status} }

func (m *Manager) publish(e Event) {
	if m.cfg.OnChange != nil {
		m.cfg.OnChange(e)
	}
}

// persist writes the record, atomically. m.mu is held (or the plan is not shared yet).
func (m *Manager) persist(p *Plan) {
	b, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return
	}
	path := filepath.Join(m.cfg.Dir, p.ID+".json")
	tmp := path + ".tmp"
	if os.WriteFile(tmp, b, 0o600) == nil {
		_ = os.Rename(tmp, path)
	}
}

func (m *Manager) worker() {
	defer m.wg.Done()
	for {
		m.mu.Lock()
		var next queuedPlan
		if len(m.queue) > 0 {
			next, m.queue = m.queue[0], m.queue[1:]
		}
		m.mu.Unlock()
		if next.id == "" {
			select {
			case <-m.ctx.Done():
				return
			case <-m.wake:
				continue
			}
		}
		select {
		case <-m.ctx.Done():
			return
		case <-next.published:
		}
		if m.ctx.Err() != nil {
			return
		}
		m.runOne(next.id)
	}
}

// runOne runs a queued plan to ready or failed.
func (m *Manager) runOne(id string) {
	m.mu.Lock()
	app := m.apps[id]
	delete(m.apps, id)
	m.mu.Unlock()
	now := m.cfg.Now().UTC()
	var changes []Change
	m.update(id, func(p *Plan) {
		p.Status, p.StartedAt = StatusRunning, &now
		changes = append([]Change(nil), p.Changes...)
	}, statusEvent)
	r := &Run{m: m, ID: id, App: app, Changes: changes}
	exec := m.cfg.Execute
	if exec == nil {
		exec = runPipeline
	}
	err := func() (err error) {
		defer func() {
			if v := recover(); v != nil {
				err = fmt.Errorf("plan run panicked: %v", v)
			}
		}()
		return exec(m.ctx, r)
	}()
	end := m.cfg.Now().UTC()
	m.update(id, func(p *Plan) {
		p.FinishedAt = &end
		for i := range p.Steps {
			if p.Steps[i].Status == StepPending || p.Steps[i].Status == StepRunning {
				p.Steps[i].Status = StepSkipped
			}
		}
		if m.ctx.Err() != nil {
			p.Status, p.Error = StatusFailed, "interrupted: the server stopped while the plan was running"
		} else if err != nil {
			p.Status, p.Error = StatusFailed, r.sec.scrub(err.Error())
		} else {
			p.Status = StatusReady
		}
	}, statusEvent)
	m.mu.Lock()
	if ch, ok := m.done[id]; ok {
		select {
		case <-ch:
		default:
			close(ch)
		}
	}
	m.mu.Unlock()
}

func newID() (string, error) {
	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// Run is one plan's run, as Execute sees it.
type Run struct {
	m       *Manager
	ID      string
	App     inventory.App
	Changes []Change
	sec     secrets
}

// Update changes the plan (steps, checks, files, diff) and tells the listeners.
func (r *Run) Update(fn func(p *Plan)) { r.m.update(r.ID, fn, statusEvent) }

// SetStep sets step i's fields and publishes the step change.
func (r *Run) SetStep(i int, fn func(s *Step)) {
	r.m.update(r.ID, func(p *Plan) {
		if i >= 0 && i < len(p.Steps) {
			fn(&p.Steps[i])
		}
	}, func(p *Plan) Event {
		e := statusEvent(p)
		if i >= 0 && i < len(p.Steps) {
			e.Step, e.StepStatus = p.Steps[i].Name, p.Steps[i].Status
		}
		return e
	})
}

// DiffPath is where the full diff (binary parts included) is kept for Apply.
func (r *Run) DiffPath() string { return filepath.Join(r.m.cfg.Dir, r.ID+".diff") }

func removeAll(dir string) {
	if os.RemoveAll(dir) == nil {
		return
	}
	// A read-only tree (a module cache someone wrote into it): make it writable and retry.
	_ = filepath.Walk(dir, func(p string, info os.FileInfo, err error) error {
		if err == nil {
			_ = os.Chmod(p, info.Mode()|0o700)
		}
		return nil
	})
	_ = os.RemoveAll(dir)
}

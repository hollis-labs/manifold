package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/hollis-labs/manifold/inventory"
)

// DefaultTTL is how long a built catalog counts as fresh. Presets move with releases, not by
// the minute; an older catalog is still served and only starts a rebuild in the background.
const DefaultTTL = 30 * time.Minute

// BuildTimeout bounds one build, which may wait for the inventory's version line first.
const BuildTimeout = inventory.BuildTimeout + time.Minute

// State is the cache's state, as the inventory's: built_at, stale, refreshing, error.
type State = inventory.State

// Service keeps the last catalog in memory, and on disk when it has a store path, so a
// restart serves it at once. It is inventory.Service's pattern: readers that must not wait
// use Peek and Revalidate; Get builds in the caller's time when the cache is stale;
// concurrent builds are shared.
type Service struct {
	ttl   time.Duration
	now   func() time.Time
	build func(context.Context) (*Catalog, error)
	store string

	buildMu sync.Mutex // held while building
	mu      sync.Mutex // guards everything below
	last    *Catalog
	at      time.Time
	gen     int
	running int
	lastErr string
	onBuilt func(*Catalog, error)
	onStart func()

	ctx    context.Context
	cancel context.CancelFunc
	bg     sync.WaitGroup // background builds, which Close waits for
}

// NewService returns a Service that builds with cfg.
func NewService(cfg Config) *Service {
	cfg = cfg.withDefaults()
	s := NewServiceFunc(func(ctx context.Context) (*Catalog, error) { return Build(ctx, cfg) })
	s.now = cfg.Now
	return s
}

// NewServiceFunc is a Service whose builds call build.
func NewServiceFunc(build func(context.Context) (*Catalog, error)) *Service {
	ctx, cancel := context.WithCancel(context.Background())
	return &Service{ttl: DefaultTTL, now: time.Now, build: build, ctx: ctx, cancel: cancel}
}

// WithTTL sets how long a catalog counts as fresh.
func (s *Service) WithTTL(d time.Duration) *Service { s.ttl = d; return s }

// WithStore keeps the last good catalog in the file at path (0600) and loads it now. A
// missing or unreadable file is an empty cache.
func (s *Service) WithStore(path string) *Service {
	s.store = path
	b, err := os.ReadFile(path) //nolint:gosec // the module's own data directory
	if err != nil {
		return s
	}
	var c Catalog
	if json.Unmarshal(b, &c) != nil || c.GeneratedAt.IsZero() {
		return s
	}
	s.mu.Lock()
	if s.last == nil {
		s.last, s.at = &c, c.GeneratedAt
	}
	s.mu.Unlock()
	return s
}

// OnBuilt is called after every build, good or failed, from the goroutine that ran it.
func (s *Service) OnBuilt(fn func(*Catalog, error)) {
	s.mu.Lock()
	s.onBuilt = fn
	s.mu.Unlock()
}

// OnStart is called when a build starts, from the goroutine that runs it.
func (s *Service) OnStart(fn func()) {
	s.mu.Lock()
	s.onStart = fn
	s.mu.Unlock()
}

// Close cancels a background build in progress and waits for it to end, so nothing writes
// the store after it returns.
func (s *Service) Close() {
	s.cancel()
	s.bg.Wait()
}

// Peek is the last catalog (nil when there is none) and the cache's state. It never builds.
func (s *Service) Peek() (*Catalog, State) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.last, s.stateLocked()
}

func (s *Service) stateLocked() State {
	return State{
		BuiltAt:    s.at,
		Stale:      s.last == nil || s.now().Sub(s.at) >= s.ttl,
		Refreshing: s.running > 0,
		Error:      s.lastErr,
	}
}

// Revalidate starts a build in the background when the cache is stale, or whatever it holds
// when force is set, unless one is already running. It returns the state after the call.
func (s *Service) Revalidate(force bool) State {
	s.mu.Lock()
	st := s.stateLocked()
	if st.Refreshing || (!force && !st.Stale) {
		s.mu.Unlock()
		return st
	}
	s.running++
	st.Refreshing = true
	gen := s.gen
	s.mu.Unlock()
	s.bg.Add(1)
	go func() {
		defer s.bg.Done()
		ctx, cancel := context.WithTimeout(s.ctx, BuildTimeout)
		defer cancel()
		s.buildMu.Lock()
		defer s.buildMu.Unlock()
		// A build (a Get's) that finished while this one waited for the lock is as new as
		// the one it would run, unless it failed or a rebuild was asked for.
		s.mu.Lock()
		if !force && s.gen != gen && s.last != nil && s.lastErr == "" {
			s.running--
			s.mu.Unlock()
			return
		}
		s.mu.Unlock()
		_, _ = s.runBuild(ctx)
	}()
	return st
}

// Get returns the cached catalog while it is fresh, else builds one and waits for it.
// refresh builds one whatever the cache holds.
func (s *Service) Get(ctx context.Context, refresh bool) (*Catalog, error) {
	if !refresh {
		if c, ok := s.fresh(); ok {
			return c, nil
		}
	}
	s.mu.Lock()
	gen := s.gen
	s.running++
	s.mu.Unlock()
	s.buildMu.Lock()
	defer s.buildMu.Unlock()
	s.mu.Lock()
	if s.gen != gen && s.last != nil {
		c := s.last
		s.running--
		s.mu.Unlock()
		return c, nil
	}
	s.mu.Unlock()
	if !refresh {
		if c, ok := s.fresh(); ok {
			s.mu.Lock()
			s.running--
			s.mu.Unlock()
			return c, nil
		}
	}
	return s.runBuild(ctx)
}

// runBuild builds with buildMu held and one count in running, which it releases.
func (s *Service) runBuild(ctx context.Context) (*Catalog, error) {
	s.mu.Lock()
	start := s.onStart
	s.mu.Unlock()
	if start != nil {
		start()
	}
	c, err := s.build(ctx)
	if err == nil && c == nil {
		err = errors.New("the build returned no catalog")
	}
	s.mu.Lock()
	s.running--
	s.gen++
	if err != nil {
		s.lastErr = err.Error()
	} else {
		s.last, s.at, s.lastErr = c, s.now(), ""
	}
	fn := s.onBuilt
	s.mu.Unlock()
	if err == nil {
		s.save(c)
	}
	if fn != nil {
		fn(c, err)
	}
	if err != nil {
		return nil, err
	}
	return c, nil
}

// save writes the catalog to the store; a failure only costs the next restart its cache.
func (s *Service) save(c *Catalog) {
	if s.store == "" {
		return
	}
	b, err := json.Marshal(c)
	if err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(s.store), 0o700); err != nil {
		return
	}
	tmp := s.store + ".tmp"
	if os.WriteFile(tmp, b, 0o600) == nil {
		_ = os.Rename(tmp, s.store)
	}
}

func (s *Service) fresh() (*Catalog, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.last != nil && s.now().Sub(s.at) < s.ttl {
		return s.last, true
	}
	return nil, false
}

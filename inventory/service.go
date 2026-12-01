package inventory

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// DefaultTTL is how long a built inventory counts as fresh. An older one is still served; it
// only starts a rebuild in the background.
const DefaultTTL = 5 * time.Minute

// BuildTimeout bounds one build.
const BuildTimeout = 3 * time.Minute

// State is what the cache holds, without building anything.
type State struct {
	// BuiltAt is when the cached inventory was built (zero when there is none).
	BuiltAt time.Time `json:"built_at,omitzero"`
	// Stale is true when there is no inventory or it is older than the TTL.
	Stale bool `json:"stale"`
	// Refreshing is true while a build runs.
	Refreshing bool `json:"refreshing"`
	// Error is the last build's failure; a good build clears it.
	Error string `json:"error,omitempty"`
}

// Service keeps the last inventory in memory, and on disk when it has a store path, so a
// restart serves the last one at once. Readers that must not wait use Peek and Revalidate:
// the cached inventory now, a rebuild in the background. Get builds in the caller's time
// when the cache is stale; concurrent builds are shared.
type Service struct {
	cfg   Config
	ttl   time.Duration
	build func(context.Context, Config) (*Inventory, error)
	store string

	buildMu sync.Mutex // held while building
	mu      sync.Mutex // guards everything below
	last    *Inventory
	at      time.Time
	gen     int // builds finished
	running int // builds in progress or queued
	lastErr string
	onBuilt func(*Inventory, error)
	onStart func()

	ctx    context.Context // background builds run on it; Close cancels it
	cancel context.CancelFunc
	bg     sync.WaitGroup // background builds, which Close waits for
}

// NewService returns a Service over cfg with the default TTL.
func NewService(cfg Config) *Service {
	ctx, cancel := context.WithCancel(context.Background())
	if cfg.Blobs == nil {
		cfg.Blobs = NewBlobCache(DefaultBlobCacheBytes)
	}
	return &Service{cfg: cfg.withDefaults(), ttl: DefaultTTL, build: Build, ctx: ctx, cancel: cancel}
}

// WithTTL sets how long an inventory counts as fresh (for tests and tools).
func (s *Service) WithTTL(d time.Duration) *Service { s.ttl = d; return s }

// WithStore keeps the last good inventory in the file at path and loads it now, so a new
// process serves it before its first build. A missing or unreadable file is an empty cache.
// The loaded inventory keeps its own GeneratedAt, so it is stale once it is older than the TTL.
func (s *Service) WithStore(path string) *Service {
	s.store = path
	b, err := os.ReadFile(path)
	if err != nil {
		return s
	}
	var inv Inventory
	if json.Unmarshal(b, &inv) != nil || inv.GeneratedAt.IsZero() {
		return s
	}
	s.mu.Lock()
	if s.last == nil {
		s.last, s.at = &inv, inv.GeneratedAt
	}
	s.mu.Unlock()
	return s
}

// OnBuilt is called after every build, good or failed, from the goroutine that ran it.
func (s *Service) OnBuilt(fn func(*Inventory, error)) {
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

// Cached is the last inventory and when it was built, without building one.
func (s *Service) Cached() (*Inventory, time.Time, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.last, s.at, s.last != nil
}

// Peek is the last inventory (nil when there is none) and the cache's state. It never builds.
func (s *Service) Peek() (*Inventory, State) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.last, s.stateLocked()
}

func (s *Service) stateLocked() State {
	return State{
		BuiltAt:    s.at,
		Stale:      s.last == nil || s.cfg.Now().Sub(s.at) >= s.ttl,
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
	s.mu.Unlock()
	s.bg.Add(1)
	go func() {
		defer s.bg.Done()
		ctx, cancel := context.WithTimeout(s.ctx, BuildTimeout)
		defer cancel()
		s.buildMu.Lock()
		defer s.buildMu.Unlock()
		s.runBuild(ctx, false)
	}()
	return st
}

// Get returns the cached inventory while it is fresh, else builds one and waits for it.
// refresh builds one whatever the cache holds.
func (s *Service) Get(ctx context.Context, refresh bool) (*Inventory, error) {
	if !refresh {
		if inv, ok := s.fresh(); ok {
			return inv, nil
		}
	}
	s.mu.Lock()
	gen := s.gen
	s.running++
	s.mu.Unlock()
	s.buildMu.Lock()
	defer s.buildMu.Unlock()
	// A build that finished while this caller waited is as new as one it would start.
	s.mu.Lock()
	if s.gen != gen && s.last != nil {
		inv := s.last
		s.running--
		s.mu.Unlock()
		return inv, nil
	}
	s.mu.Unlock()
	if !refresh {
		if inv, ok := s.fresh(); ok {
			s.mu.Lock()
			s.running--
			s.mu.Unlock()
			return inv, nil
		}
	}
	return s.runBuild(ctx, true)
}

// runBuild builds with buildMu held and one count in running, which it releases.
func (s *Service) runBuild(ctx context.Context, returnErr bool) (*Inventory, error) {
	s.mu.Lock()
	start := s.onStart
	s.mu.Unlock()
	if start != nil {
		start()
	}
	inv, err := s.build(ctx, s.cfg)
	if err == nil && inv == nil {
		err = errors.New("the build returned no inventory")
	}
	s.mu.Lock()
	s.running--
	s.gen++
	if err != nil {
		s.lastErr = err.Error()
	} else {
		s.last, s.at, s.lastErr = inv, s.cfg.Now(), ""
	}
	fn := s.onBuilt
	s.mu.Unlock()
	if err == nil {
		s.save(inv)
	}
	if fn != nil {
		fn(inv, err)
	}
	if err != nil && returnErr {
		return nil, err
	}
	return inv, nil
}

// save writes the inventory to the store; a failure only costs the next restart its cache.
func (s *Service) save(inv *Inventory) {
	if s.store == "" {
		return
	}
	b, err := json.Marshal(inv)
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

func (s *Service) fresh() (*Inventory, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.last != nil && s.cfg.Now().Sub(s.at) < s.ttl {
		return s.last, true
	}
	return nil, false
}

// NewServiceFunc is a Service whose builds call build: for a caller's tests, or an inventory
// that comes from somewhere other than Build.
func NewServiceFunc(build func(context.Context) (*Inventory, error)) *Service {
	s := NewService(Config{Token: func(context.Context) (string, error) { return "", nil }})
	s.build = func(ctx context.Context, _ Config) (*Inventory, error) { return build(ctx) }
	return s
}

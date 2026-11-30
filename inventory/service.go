package inventory

import (
	"context"
	"sync"
	"time"
)

// DefaultTTL is how long a built inventory is served from memory.
const DefaultTTL = 5 * time.Minute

// Service keeps the last inventory in memory for TTL. Get with refresh builds a new one.
// Concurrent callers share one build.
type Service struct {
	cfg   Config
	ttl   time.Duration
	build func(context.Context, Config) (*Inventory, error)

	buildMu sync.Mutex // held while building
	mu      sync.Mutex // guards last, at and gen
	last    *Inventory
	at      time.Time
	gen     int // builds finished
}

// NewService returns a Service over cfg with the default TTL.
func NewService(cfg Config) *Service {
	return &Service{cfg: cfg.withDefaults(), ttl: DefaultTTL, build: Build}
}

// WithTTL sets the cache lifetime (for tests and tools).
func (s *Service) WithTTL(d time.Duration) *Service { s.ttl = d; return s }

// Cached is the last inventory and when it was built, without building one.
func (s *Service) Cached() (*Inventory, time.Time, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.last, s.at, s.last != nil
}

// Get returns the cached inventory while it is fresh, else builds one. refresh builds one
// whatever the cache holds.
func (s *Service) Get(ctx context.Context, refresh bool) (*Inventory, error) {
	if !refresh {
		if inv, ok := s.fresh(); ok {
			return inv, nil
		}
	}
	s.mu.Lock()
	gen := s.gen
	s.mu.Unlock()
	s.buildMu.Lock()
	defer s.buildMu.Unlock()
	// A build that finished while this caller waited is as new as one it would start.
	s.mu.Lock()
	if s.gen != gen && s.last != nil {
		inv := s.last
		s.mu.Unlock()
		return inv, nil
	}
	s.mu.Unlock()
	if !refresh {
		if inv, ok := s.fresh(); ok {
			return inv, nil
		}
	}
	inv, err := s.build(ctx, s.cfg)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	s.last, s.at = inv, s.cfg.Now()
	s.gen++
	s.mu.Unlock()
	return inv, nil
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

package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func waitIdle(t *testing.T, s *Service) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, st := s.Peek(); !st.Refreshing {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("a build never finished")
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func TestServiceStoreAndRevalidate(t *testing.T) {
	var builds atomic.Int32
	var fail atomic.Bool
	path := filepath.Join(t.TempDir(), "sub", "catalog.json")
	s := NewServiceFunc(func(context.Context) (*Catalog, error) {
		builds.Add(1)
		if fail.Load() {
			return nil, errors.New("boom")
		}
		return &Catalog{GeneratedAt: time.Now().UTC(), Presets: []Preset{{ID: "p"}}}, nil
	}).WithStore(path)
	defer s.Close()
	var started, ended atomic.Int32
	s.OnStart(func() { started.Add(1) })
	s.OnBuilt(func(*Catalog, error) { ended.Add(1) })

	if c, st := s.Peek(); c != nil || !st.Stale || st.Refreshing {
		t.Fatalf("empty cache: %v %+v", c, st)
	}
	if st := s.Revalidate(false); !st.Refreshing {
		t.Fatalf("revalidate: %+v", st)
	}
	waitIdle(t, s)
	c, st := s.Peek()
	if c == nil || st.Stale || st.BuiltAt.IsZero() || builds.Load() != 1 || started.Load() != 1 || ended.Load() != 1 {
		t.Fatalf("after a build: %v %+v %d", c, st, builds.Load())
	}
	if st := s.Revalidate(false); st.Refreshing || builds.Load() != 1 {
		t.Errorf("a fresh cache was rebuilt: %+v", st)
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("store: %v %v", info, err)
	}

	// A failed build keeps the last good catalog and says why.
	fail.Store(true)
	s.Revalidate(true)
	waitIdle(t, s)
	if c2, st := s.Peek(); c2 != c || st.Error != "boom" {
		t.Errorf("after a failure: %v %+v", c2, st)
	}

	// A new process serves the stored catalog at once, stale once it is old.
	b, _ := json.Marshal(Catalog{GeneratedAt: time.Now().Add(-time.Hour).UTC()})
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	s2 := NewServiceFunc(func(context.Context) (*Catalog, error) { return nil, errors.New("not now") }).WithStore(path)
	defer s2.Close()
	if c, st := s2.Peek(); c == nil || !st.Stale {
		t.Errorf("stored: %v %+v", c, st)
	}
}

func TestServiceGetShares(t *testing.T) {
	release := make(chan struct{})
	var builds atomic.Int32
	s := NewServiceFunc(func(context.Context) (*Catalog, error) {
		builds.Add(1)
		<-release
		return &Catalog{GeneratedAt: time.Now()}, nil
	})
	defer s.Close()
	s.Revalidate(false)
	for builds.Load() == 0 { // the background build holds the build lock
		time.Sleep(time.Millisecond)
	}
	done := make(chan *Catalog)
	go func() { c, _ := s.Get(context.Background(), false); done <- c }()
	close(release)
	if c := <-done; c == nil || builds.Load() != 1 {
		t.Errorf("Get did not share the running build: %v, %d builds", c, builds.Load())
	}
}

// A Revalidate and a Get on an empty cache build once, whichever takes the build lock first.
func TestServiceRevalidateThenGetBuildsOnce(t *testing.T) {
	for range 50 {
		var builds atomic.Int32
		s := NewServiceFunc(func(context.Context) (*Catalog, error) {
			builds.Add(1)
			return &Catalog{GeneratedAt: time.Now()}, nil
		})
		s.Revalidate(false)
		if c, err := s.Get(context.Background(), false); err != nil || c == nil {
			t.Fatal(err)
		}
		waitIdle(t, s)
		if n := builds.Load(); n != 1 {
			t.Fatalf("%d builds, want one", n)
		}
		s.Revalidate(true)
		waitIdle(t, s)
		if n := builds.Load(); n != 2 {
			t.Fatalf("a forced rebuild did not run: %d builds", n)
		}
		s.Close()
	}
}

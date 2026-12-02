package manifest

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
)

// CachedGoListDir resolves the full app graph once per root for one inspection/generation.
// There is no process-global cache: a subsequent check observes changed app pins.
func CachedGoListDir() GoModuleDir {
	type result struct {
		dirs map[string]string
		err  error
	}
	var mu sync.Mutex
	roots := map[string]result{}
	return func(root, module string) (string, error) {
		mu.Lock()
		defer mu.Unlock()
		r, ok := roots[root]
		if !ok {
			r.dirs, r.err = moduleDirs(root)
			roots[root] = r
		}
		if r.err != nil {
			return "", r.err
		}
		dir, ok := r.dirs[module]
		if !ok {
			return "", fmt.Errorf("module %s is absent from the app's effective Go graph", module)
		}
		if dir == "" {
			return "", fmt.Errorf("module %s source is not downloaded; download the app's dependencies before checking or generating", module)
		}
		return dir, nil
	}
}

// GoListDir uses the full effective graph, not a lazy query of the direct requirement.
// Inspection cannot edit app go.mod/go.sum, even when Go needs additional checksums.
func GoListDir(root, module string) (string, error) { return CachedGoListDir()(root, module) }

func moduleDirs(root string) (map[string]string, error) {
	tmp, err := os.MkdirTemp("", "manifold-graph-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	for _, name := range []string{"go.mod", "go.sum"} {
		raw, err := os.ReadFile(filepath.Join(root, name))
		if name == "go.sum" && os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if err := os.WriteFile(filepath.Join(tmp, name), raw, 0o600); err != nil {
			return nil, err
		}
	}
	// -modfile keeps any Go bookkeeping in the disposable copy. CWD stays at the app
	// root so relative replacements still mean what they mean to an app build.
	c := exec.Command("go", "list", "-mod=readonly", "-modfile="+filepath.Join(tmp, "go.mod"), "-m", "-json", "all")
	c.Dir = root
	c.Env = appGoEnv()
	var stderr strings.Builder
	c.Stderr = &stderr
	raw, err := c.Output()
	if err != nil {
		return nil, fmt.Errorf("inspect app's effective Go graph read-only (resolve dependency/pin or checksum requirements explicitly before retrying): %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	dirs := map[string]string{}
	dec := json.NewDecoder(bytes.NewReader(raw))
	for {
		var m struct {
			Path, Dir string
			Error     *struct{ Err string }
		}
		if err := dec.Decode(&m); err == io.EOF {
			break
		} else if err != nil {
			return nil, err
		}
		if m.Error != nil {
			return nil, fmt.Errorf("inspect %s: %s", m.Path, m.Error.Err)
		}
		dirs[m.Path] = m.Dir
	}
	return dirs, nil
}

// appGoEnv is the deliberate app-module boundary for inspection, generation and the
// generator's child Go commands. A nonempty GOFLAGS also overrides Go's persisted
// defaults; no inherited -modfile, -overlay or workspace selection can redirect them.
// Keep toolchain, proxy/cache settings and ordinary application environment intact.
func appGoEnv() []string {
	return append(os.Environ(), "GOWORK=off", "GO111MODULE=on", "GOFLAGS=-mod=readonly")
}

package manifest

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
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

// GraphModule is metadata from Go's effective module graph, including replacements.
// Dir is empty when the selected source is not cached.
type GraphModule struct {
	Path    string
	Version string
	Dir     string
	Main    bool
	Replace *GraphModule
	Error   *struct{ Err string }
}

// InspectGraph resolves the selected app graph offline, without modifying its modfiles.
// It never downloads a toolchain or module; callers must report unavailable graph/source
// metadata as unknown rather than substituting the tool's graph.
func InspectGraph(ctx context.Context, root string) ([]GraphModule, error) {
	return readGraph(ctx, root, true)
}

func moduleDirs(root string) (map[string]string, error) {
	modules, err := readGraph(context.Background(), root, false)
	if err != nil {
		return nil, err
	}
	dirs := map[string]string{}
	for _, m := range modules {
		dirs[m.Path] = m.Dir
	}
	return dirs, nil
}

func readGraph(ctx context.Context, root string, offline bool) ([]GraphModule, error) {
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
	// CWD remains the app root: relative replacements keep their build meaning.
	c := exec.CommandContext(ctx, "go", "list", "-mod=readonly", "-modfile="+filepath.Join(tmp, "go.mod"), "-m", "-json", "all")
	c.Dir, c.Env = root, appGoEnv()
	if offline {
		// Offline metadata inspection is not a build or dependency preparation. No
		// proxy/VCS/toolchain/telemetry or checksum-server contact is permitted.
		c.Env = append(c.Env, "GOPROXY=off", "GONOPROXY=none", "GOSUMDB=off", "GOVCS=*:off", "GOTOOLCHAIN=local", "GOTELEMETRY=off")
	}
	var stderr strings.Builder
	c.Stderr = &stderr
	raw, err := c.Output()
	// The go on PATH can be an older launcher even when the exact compiler
	// used to build this CLI is installed. Retain every offline restriction.
	// Never select an executable from the inspected repository.
	if offline && err != nil && strings.Contains(stderr.String(), "requires go >=") && os.Getenv("GOROOT") == "" {
		if dir := runtime.GOROOT(); filepath.IsAbs(dir) {
			tool := filepath.Join(dir, "bin", "go")
			if runtime.GOOS == "windows" {
				tool += ".exe"
			}
			if tool != c.Path {
				if _, statErr := os.Stat(tool); statErr == nil {
					retry := exec.CommandContext(ctx, tool, c.Args[1:]...)
					stderr.Reset()
					retry.Dir, retry.Env, retry.Stderr = c.Dir, c.Env, &stderr
					raw, err = retry.Output()
				}
			}
		}
	}
	if err != nil {
		return nil, fmt.Errorf("inspect app's effective Go graph read-only (resolve dependency/pin or checksum requirements explicitly before retrying): %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	var modules []GraphModule
	dec := json.NewDecoder(bytes.NewReader(raw))
	for {
		var m GraphModule
		if err := dec.Decode(&m); err == io.EOF {
			break
		} else if err != nil {
			return nil, err
		}
		if m.Error != nil {
			return nil, fmt.Errorf("inspect %s: %s", m.Path, m.Error.Err)
		}
		modules = append(modules, m)
	}
	return modules, nil
}

// appGoEnv is the deliberate app-module boundary for inspection, generation and the
// generator's child Go commands. A nonempty GOFLAGS also overrides Go's persisted
// defaults; no inherited -modfile, -overlay or workspace selection can redirect them.
// Keep toolchain, proxy/cache settings and ordinary application environment intact.
func appGoEnv() []string {
	return append(os.Environ(), "GOWORK=off", "GO111MODULE=on", "GOFLAGS=-mod=readonly")
}

package inventory

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"gopkg.in/yaml.v3"
)

// InstanceConfig is one entry of the instances file.
type InstanceConfig struct {
	App  string `yaml:"app" json:"app"`
	Name string `yaml:"name" json:"name"`
	URL  string `yaml:"url" json:"url"`
	// KeyFile is a file holding an API key (app.read) for an instance whose app has sign-in on:
	// sent as a bearer on /api/version. It must be readable by its owner only (0600); its
	// contents never appear in errors or output.
	KeyFile string `yaml:"key_file,omitempty" json:"key_file,omitempty"`
}

// DefaultInstancesFile is ~/.config/manifold/instances.yaml (the user's config directory),
// or what MANIFOLD_INSTANCES names.
func DefaultInstancesFile() string {
	if p := os.Getenv("MANIFOLD_INSTANCES"); p != "" {
		return p
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "manifold", "instances.yaml")
}

// LoadInstances reads an instances file: a list of {app, name, url}, at the top level or
// under "instances:". A missing file is no instances and no error.
func LoadInstances(path string) ([]InstanceConfig, bool, error) {
	if path == "" {
		return nil, false, nil
	}
	raw, err := os.ReadFile(path) //nolint:gosec // the operator's own config file
	if errors.Is(err, fs.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	list, err := ParseInstances(raw)
	return list, true, err
}

// ParseInstances reads the instances file's bytes.
func ParseInstances(raw []byte) ([]InstanceConfig, error) {
	var list []InstanceConfig
	if err := yaml.Unmarshal(raw, &list); err != nil {
		var wrapped struct {
			Instances []InstanceConfig `yaml:"instances"`
		}
		if err2 := yaml.Unmarshal(raw, &wrapped); err2 != nil {
			return nil, fmt.Errorf("instances: %w", err)
		}
		list = wrapped.Instances
	}
	out := list[:0]
	for i, in := range list {
		if in.URL == "" {
			return nil, fmt.Errorf("instances: entry %d has no url", i+1)
		}
		u, err := url.Parse(in.URL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return nil, fmt.Errorf("instances: entry %d: %q is not an http(s) URL", i+1, in.URL)
		}
		if in.Name == "" {
			in.Name = u.Host
		}
		out = append(out, in)
	}
	return out, nil
}

// probeInstances asks every instance for /api/version, each with its own timeout.
func probeInstances(ctx context.Context, hc *http.Client, list []InstanceConfig, timeout time.Duration, now func() time.Time) []Instance {
	out := make([]Instance, len(list))
	var wg sync.WaitGroup
	for i, in := range list {
		wg.Add(1)
		go func(i int, in InstanceConfig) {
			defer wg.Done()
			out[i] = probe(ctx, hc, in, timeout, now)
		}(i, in)
	}
	wg.Wait()
	return out
}

func probe(ctx context.Context, hc *http.Client, in InstanceConfig, timeout time.Duration, now func() time.Time) Instance {
	inst := Instance{App: in.App, Name: in.Name, URL: in.URL, CheckedAt: now().UTC()}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(in.URL, "/")+"/api/version", nil)
	if err != nil {
		inst.Status, inst.Error = "unreachable", err.Error()
		return inst
	}
	req.Header.Set("Accept", "application/json")
	if in.KeyFile != "" {
		key, err := readInstanceKey(in.KeyFile)
		if err != nil {
			inst.Status, inst.Error = "error", err.Error()
			return inst
		}
		req.Header.Set("Authorization", "Bearer "+key)
	}
	resp, err := hc.Do(req)
	if err != nil {
		inst.Status, inst.Error = "unreachable", shortErr(err)
		return inst
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	inst.HTTPStatus = resp.StatusCode
	switch {
	case (resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden) && in.KeyFile == "":
		// Sign-in is on. The page's public build file still says which Surface it runs and its
		// theme; the revision needs /api/version, which Surface is to serve without sign-in.
		if v, ok := probeBuildFile(ctx, hc, in.URL); ok {
			inst.Status, inst.Version = "signed-in", v
			inst.Error = "sign-in on: Surface version and theme from /surface-build.json; the revision needs /api/version"
		} else {
			inst.Status, inst.Error = "unauthorized", "answers, but /api/version needs a sign-in"
		}
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		inst.Status, inst.Error = "unauthorized", "its key_file was refused by /api/version"
	case resp.StatusCode != http.StatusOK:
		inst.Status, inst.Error = "error", fmt.Sprintf("/api/version: HTTP %d", resp.StatusCode)
	default:
		v, err := ParseVersionReport(body)
		if err != nil {
			inst.Status, inst.Error = "error", err.Error()
			return inst
		}
		inst.Status, inst.Version = "ok", &v
	}
	return inst
}

// shortErr drops the "Get "<url>": " prefix net/http puts on a transport error.
func shortErr(err error) string {
	var ue *url.Error
	if errors.As(err, &ue) {
		if errors.Is(ue.Err, context.DeadlineExceeded) {
			return "timed out"
		}
		return ue.Err.Error()
	}
	return err.Error()
}

// readInstanceKey reads an instance's API key file: owner-only, one non-empty line. Errors name
// the file, never its contents.
func readInstanceKey(path string) (string, error) {
	if strings.HasPrefix(path, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			path = filepath.Join(home, path[2:])
		}
	}
	fi, err := os.Stat(path)
	if err != nil {
		return "", fmt.Errorf("key_file %s: %v", path, errors.Unwrap(err))
	}
	if fi.Mode().Perm()&0o077 != 0 {
		return "", fmt.Errorf("key_file %s is mode %04o: make it 0600", path, fi.Mode().Perm())
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("key_file %s: cannot read", path)
	}
	key := strings.TrimSpace(string(b))
	if key == "" || strings.ContainsAny(key, "\r\n") {
		return "", fmt.Errorf("key_file %s: want one non-empty line", path)
	}
	return key, nil
}

// probeBuildFile reads an app page's public /surface-build.json: the Surface web version and
// theme hash, for an app whose /api/version needs a sign-in.
func probeBuildFile(ctx context.Context, hc *http.Client, base string) (*VersionReport, bool) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(base, "/")+"/surface-build.json", nil)
	if err != nil {
		return nil, false
	}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, false
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, false
	}
	var b struct {
		SurfaceVersion string `json:"surface_version"`
		ThemeSHA256    string `json:"theme_sha256"`
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 1<<16)).Decode(&b) != nil || b.SurfaceVersion == "" {
		return nil, false
	}
	return &VersionReport{SurfaceWebVersion: b.SurfaceVersion, ThemeSHA256: b.ThemeSHA256}, true
}

package inventory

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// The settings that say where Cerberus resources are read from. Neither has a default: with
// both unset the inventory reads no Cerberus resources, and instances come from the instances
// file alone.
const (
	// CerberusListEnv is a command that prints the resources as JSON, run without a shell
	// (split on spaces), for example `cerberus resource list -o json`. It gives each
	// resource's id, status, URL and tags.
	CerberusListEnv = "MANIFOLD_CERBERUS_LIST"
	// CerberusProjectsEnv is one or more glob patterns of Cerberus project files
	// (cerberus-project/v1), separated by the OS's path list separator; a leading ~/ is the
	// home directory. They give each resource's command, so its binary's name.
	CerberusProjectsEnv = "MANIFOLD_CERBERUS_PROJECTS"
	// CerberusTagEnv is the resource tag that marks a Manifold app (default "surface"): a
	// running resource with it that matches no app is asked for /api/version, and listed as
	// "no manifest" when the answer shows a Surface app (a Surface Go version).
	CerberusTagEnv = "MANIFOLD_CERBERUS_TAG"
)

// DefaultCerberusTag is the tag of a Cerberus resource that runs a Manifold app.
const DefaultCerberusTag = "surface"

// cerberusTimeout bounds the list command.
const cerberusTimeout = 20 * time.Second

// Resource is one Cerberus resource, from the list command and the project files.
type Resource struct {
	ID      string   `json:"id"`
	Name    string   `json:"name,omitempty"`
	Project string   `json:"project,omitempty"`
	Type    string   `json:"type,omitempty"`
	Status  string   `json:"status,omitempty"`
	URL     string   `json:"url,omitempty"`
	Tags    []string `json:"tags,omitempty"`
	// Binary is the base name of the command it runs ("" when no project file says).
	Binary string `json:"binary,omitempty"`
}

// Cerberus is what was read of Cerberus: the resources by id, and where they came from.
type Cerberus struct {
	Resources []Resource
	// From says what was read, for the inventory's cerberus field.
	From string
}

// CerberusFunc reads the Cerberus resources. A nil one reads none.
type CerberusFunc func(ctx context.Context) (Cerberus, error)

// CerberusFromEnv reads Cerberus as CerberusListEnv and CerberusProjectsEnv say, or is nil when
// neither is set.
func CerberusFromEnv() CerberusFunc {
	list, projects := strings.TrimSpace(os.Getenv(CerberusListEnv)), strings.TrimSpace(os.Getenv(CerberusProjectsEnv))
	if list == "" && projects == "" {
		return nil
	}
	return func(ctx context.Context) (Cerberus, error) { return ReadCerberus(ctx, list, projects) }
}

// ReadCerberus runs the list command (when given) and reads the project files the patterns
// match (when given), and merges them by resource id: the list's status and URL, the project
// files' binary. An error from one source is returned with what the other gave.
func ReadCerberus(ctx context.Context, listCmd, projectGlobs string) (Cerberus, error) {
	byID := map[string]*Resource{}
	var order []string
	var from []string
	var errs []error
	add := func(r Resource) *Resource {
		if have, ok := byID[r.ID]; ok {
			return have
		}
		byID[r.ID] = &r
		order = append(order, r.ID)
		return byID[r.ID]
	}
	if listCmd != "" {
		raw, err := runList(ctx, listCmd)
		if err == nil {
			var list []Resource
			list, err = ParseCerberusList(raw)
			for _, r := range list {
				add(r)
			}
			from = append(from, fmt.Sprintf("%d resources from %s", len(list), CerberusListEnv))
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("cerberus list (%s): %w", CerberusListEnv, err))
		}
	}
	if projectGlobs != "" {
		files, err := globAll(projectGlobs)
		if err != nil {
			errs = append(errs, fmt.Errorf("cerberus projects (%s): %w", CerberusProjectsEnv, err))
		}
		n := 0
		for _, f := range files {
			raw, err := os.ReadFile(f) //nolint:gosec // the operator's own Cerberus project files
			if err != nil {
				errs = append(errs, fmt.Errorf("cerberus project %s: %w", filepath.Base(filepath.Dir(f)), err))
				continue
			}
			rs, err := ParseCerberusProject(raw)
			if err != nil {
				errs = append(errs, fmt.Errorf("cerberus project %s: %w", filepath.Base(filepath.Dir(f)), err))
				continue
			}
			n++
			for _, r := range rs {
				have := add(r)
				if have.Binary == "" {
					have.Binary = r.Binary
				}
				if have.URL == "" {
					have.URL = r.URL
				}
				if len(have.Tags) == 0 {
					have.Tags = r.Tags
				}
			}
		}
		from = append(from, fmt.Sprintf("%d project files from %s", n, CerberusProjectsEnv))
	}
	out := Cerberus{From: strings.Join(from, "; ")}
	for _, id := range order {
		out.Resources = append(out.Resources, *byID[id])
	}
	return out, errors.Join(errs...)
}

func runList(ctx context.Context, cmdline string) ([]byte, error) {
	args := strings.Fields(cmdline)
	ctx, cancel := context.WithTimeout(ctx, cerberusTimeout)
	defer cancel()
	c := exec.CommandContext(ctx, args[0], args[1:]...) //nolint:gosec // the operator's configured command
	var stderr bytes.Buffer
	c.Stderr = &stderr
	out, err := c.Output()
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if len(msg) > 300 {
			msg = msg[:300] + "…"
		}
		return nil, fmt.Errorf("%s: %w: %s", args[0], err, msg)
	}
	return out, nil
}

// globAll is every file the patterns match, sorted and once each.
func globAll(patterns string) ([]string, error) {
	home, _ := os.UserHomeDir()
	seen := map[string]bool{}
	var out []string
	var errs []error
	for _, p := range filepath.SplitList(patterns) {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if rest, ok := strings.CutPrefix(p, "~/"); ok && home != "" {
			p = filepath.Join(home, rest)
		}
		m, err := filepath.Glob(p)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		for _, f := range m {
			if !seen[f] {
				seen[f] = true
				out = append(out, f)
			}
		}
	}
	sort.Strings(out)
	return out, errors.Join(errs...)
}

// ParseCerberusList reads the list command's JSON: an array of resources (or {"resources": [...]}).
func ParseCerberusList(raw []byte) ([]Resource, error) {
	var list []Resource
	if err := json.Unmarshal(raw, &list); err != nil {
		var wrapped struct {
			Resources []Resource `json:"resources"`
		}
		if err2 := json.Unmarshal(raw, &wrapped); err2 != nil {
			return nil, fmt.Errorf("not a JSON list of resources: %w", err)
		}
		list = wrapped.Resources
	}
	out := list[:0]
	for _, r := range list {
		if r.ID != "" {
			out = append(out, r)
		}
	}
	return out, nil
}

// ParseCerberusProject reads a Cerberus project file (cerberus-project/v1): its resources,
// each with the base name of the command it runs.
func ParseCerberusProject(raw []byte) ([]Resource, error) {
	var f struct {
		Kind      string `yaml:"kind"`
		Resources []struct {
			ID      string   `yaml:"id"`
			Name    string   `yaml:"name"`
			Type    string   `yaml:"type"`
			Project string   `yaml:"project"`
			Tags    []string `yaml:"tags"`
			Config  struct {
				Command any    `yaml:"command"`
				URL     string `yaml:"url"`
			} `yaml:"config"`
		} `yaml:"resources"`
	}
	if err := yaml.Unmarshal(raw, &f); err != nil {
		return nil, err
	}
	if f.Kind != "" && !strings.HasPrefix(f.Kind, "cerberus-project/") {
		return nil, fmt.Errorf("kind %q is not a Cerberus project", f.Kind)
	}
	var out []Resource
	for _, r := range f.Resources {
		if r.ID == "" {
			continue
		}
		res := Resource{ID: r.ID, Name: r.Name, Type: r.Type, Project: r.Project, Tags: r.Tags, URL: r.Config.URL}
		switch c := r.Config.Command.(type) {
		case []any:
			if len(c) > 0 {
				if s, ok := c[0].(string); ok {
					res.Binary = path.Base(filepath.ToSlash(s))
				}
			}
		case string:
			if fs := strings.Fields(c); len(fs) > 0 {
				res.Binary = path.Base(filepath.ToSlash(fs[0]))
			}
		}
		out = append(out, res)
	}
	return out, nil
}

// matchResource is the app a resource runs, and how it was matched:
//
//  1. a target of the app's deploy.yaml restarts it through Cerberus (restart: {via: cerberus, resource: <id>});
//  2. the command it runs is a binary the app's deploy.yaml installs, or is named for the app;
//  3. its id is the app's deploy.yaml app name, or the app's id.
//
// An app is preferred over a framework example.
func matchResource(r Resource, apps []App) (int, string) {
	rules := []struct {
		why string
		ok  func(a App) bool
	}{
		{"deploy.yaml restarts resource " + r.ID, func(a App) bool { return a.Deploy != nil && contains(a.Deploy.Resources, r.ID) }},
		{"binary " + r.Binary, func(a App) bool {
			if r.Binary == "" {
				return false
			}
			if a.Deploy != nil && (contains(a.Deploy.Binaries, r.Binary) || a.Deploy.App == r.Binary) {
				return true
			}
			return a.ID == r.Binary
		}},
		{"resource id " + r.ID, func(a App) bool { return (a.Deploy != nil && a.Deploy.App == r.ID) || a.ID == r.ID }},
	}
	for _, rule := range rules {
		best := -1
		for i, a := range apps {
			if rule.ok(a) && (best < 0 || (apps[best].Kind != KindApp && a.Kind == KindApp)) {
				best = i
			}
		}
		if best >= 0 {
			return best, rule.why
		}
	}
	return -1, ""
}

// origin is a URL's scheme and host: where /api/version is asked.
func origin(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

// planned is an instance to probe, or one already known (a stopped resource).
type planned struct {
	cfg  InstanceConfig
	inst Instance
	// probe is false for an instance that is not asked (stopped, or no URL).
	probe bool
	// needSurface keeps the instance only when its /api/version shows a Surface app: a tagged
	// resource that matches neither an app nor an unmanaged repository.
	needSurface bool
}

// planInstances merges the Cerberus resources with the instances file: each resource that
// matches an app becomes its instance, unless an entry of the instances file has its name or
// URL, which wins; the file's other entries are added as they are. A running resource that
// matches no app is listed as "no manifest" only when it is known to run a Surface app: it runs
// an unmanaged repository (one with a Surface sign), or it carries the tag and its /api/version
// reports a Surface Go version. Plain services are left out.
func planInstances(res []Resource, file []InstanceConfig, apps []App, unmanaged []Unmanaged, tag string) []planned {
	var out []planned
	overridden := map[int]string{} // file entry -> resource id
	for _, r := range res {
		o := origin(r.URL)
		override := -1
		for i, in := range file {
			if in.Name == r.ID || (o != "" && origin(in.URL) == o) {
				override = i
				break
			}
		}
		if override >= 0 {
			overridden[override] = r.ID
			continue
		}
		ai, why := matchResource(r, apps)
		inst := Instance{Name: r.ID, URL: o, Source: SourceCerberus, Resource: r.ID, ResourceStatus: r.Status}
		needSurface := false
		if ai >= 0 {
			inst.App, inst.MatchedBy = apps[ai].Key, why
		} else {
			repo := unmanagedRepo(r, unmanaged)
			switch {
			case r.Status != "running":
				continue // only running resources without a manifest are listed
			case repo != "":
			case contains(r.Tags, tag) && o != "":
				needSurface = true
			default:
				continue // not known to be a Surface app
			}
			inst.App, inst.NoManifest, inst.UnmanagedRepo = r.ID, true, repo
		}
		p := planned{inst: inst, needSurface: needSurface}
		switch {
		case r.Status != "" && r.Status != "running":
			p.inst.Status = "stopped"
			p.inst.Error = "Cerberus says " + r.Status
		case o == "":
			p.inst.Status = "unreachable"
			p.inst.Error = "Cerberus gives no http(s) URL"
		default:
			p.probe = true
			p.cfg = InstanceConfig{App: inst.App, Name: inst.Name, URL: o}
		}
		out = append(out, p)
	}
	for i, in := range file {
		p := planned{probe: true, cfg: in, inst: Instance{Source: SourceInstancesFile, Resource: overridden[i]}}
		out = append(out, p)
	}
	return out
}

// unmanagedRepo is the unmanaged repository a resource runs, by its binary or id against the
// repository's name, or "".
func unmanagedRepo(r Resource, unmanaged []Unmanaged) string {
	for _, u := range unmanaged {
		name := path.Base(u.Repo)
		if strings.EqualFold(name, r.Binary) || strings.EqualFold(name, r.ID) {
			return u.Repo
		}
	}
	return ""
}

// cerberusTag is the tag that marks an app's resource.
func cerberusTag() string {
	if t := strings.TrimSpace(os.Getenv(CerberusTagEnv)); t != "" {
		return t
	}
	return DefaultCerberusTag
}

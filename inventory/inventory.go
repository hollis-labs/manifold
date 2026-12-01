// Package inventory finds every Manifold app (a repository with a surface.yaml) across a set of
// GitHub orgs and reports what each one pins against the current Surface line, with CI, open
// pull requests and what its running instances say about themselves.
//
// It only reads: every GitHub, Go proxy, npm and instance call is a GET.
package inventory

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path"
	"sort"
	"strings"
	"sync"
	"time"
)

// DefaultOrgs are the orgs Manifold apps live in.
var DefaultOrgs = []string{"hollis-labs", "hollis-skunkworks", "hollis-projects"}

// FrameworkRepo is Surface itself: its surface.yaml files are framework examples, not apps.
const FrameworkRepo = "hollis-labs/surface"

// Config says where to look and how.
type Config struct {
	Orgs []string
	// HTTP makes every call; tests give it a fake transport. Default: a client with a 30 s
	// timeout.
	HTTP *http.Client
	// TokenDir holds one GitHub token per org (the file named for the org). Default:
	// $MANIFOLD_GITHUB_TOKEN_DIR. When set, Token is never used: an org without a token file
	// fails closed. The files are read at the start of every build.
	TokenDir string
	// Token is the GitHub token for every org when there is no TokenDir, asked for once per
	// build. Default: GitHubToken (GITHUB_TOKEN, then `gh auth token`).
	Token func(context.Context) (string, error)
	// GitHubAPI, GoProxy and NPMRegistry are the base URLs (defaults above).
	GitHubAPI, GoProxy, NPMRegistry string
	// InstancesFile is the instances config (default DefaultInstancesFile()); "-" for none.
	InstancesFile string
	// InstanceTimeout bounds each /api/version call (default 5 s).
	InstanceTimeout time.Duration
	// Parallel bounds concurrent repository work (default 8).
	Parallel int
	Now      func() time.Time

	// Shape, when set, checks each app's conformance as the scan reads it (App.Shape). The
	// conformance package provides it; nil leaves App.Shape unset.
	Shape ShapeFunc
	// Cerberus reads the Cerberus resources the instances are derived from (default:
	// CerberusFromEnv, nil when it is not configured). NoCerberus reads none.
	Cerberus   CerberusFunc
	NoCerberus bool
	// CerberusTag marks a resource that runs a Manifold app (default $MANIFOLD_CERBERUS_TAG,
	// else "surface").
	CerberusTag string
	// Blobs keeps file contents between builds (nil = none). NewService makes one.
	Blobs *BlobCache
}

// ShapeFunc checks one app's conformance from its repository's files: Paths are every file of
// the repository at the app's head, and Read reads one (from the API, cached by the build).
type ShapeFunc func(ctx context.Context, in ShapeInput) *Shape

// ShapeInput is what a ShapeFunc reads.
type ShapeInput struct {
	App   App
	Paths []string
	Read  ReadFunc
}

func (c Config) withDefaults() Config {
	if len(c.Orgs) == 0 {
		c.Orgs = DefaultOrgs
	}
	if c.HTTP == nil {
		c.HTTP = &http.Client{Timeout: 30 * time.Second}
	}
	if c.TokenDir == "" {
		c.TokenDir = os.Getenv(TokenDirEnv)
	}
	if c.Token == nil {
		c.Token = GitHubToken
	}
	if c.GitHubAPI == "" {
		c.GitHubAPI = DefaultGitHubAPI
	}
	if c.GoProxy == "" {
		c.GoProxy = DefaultGoProxy
	}
	if c.NPMRegistry == "" {
		c.NPMRegistry = DefaultNPMRegistry
	}
	if c.InstancesFile == "" {
		c.InstancesFile = DefaultInstancesFile()
	}
	if c.InstanceTimeout <= 0 {
		c.InstanceTimeout = 5 * time.Second
	}
	if c.Parallel <= 0 {
		c.Parallel = 8
	}
	if c.Now == nil {
		c.Now = time.Now
	}
	if c.Cerberus == nil && !c.NoCerberus {
		c.Cerberus = CerberusFromEnv()
	}
	if c.CerberusTag == "" {
		c.CerberusTag = cerberusTag()
	}
	return c
}

// Build runs the whole inventory once.
func Build(ctx context.Context, cfg Config) (*Inventory, error) {
	cfg = cfg.withDefaults()
	start := cfg.Now()
	inv := &Inventory{GeneratedAt: start.UTC(), Orgs: cfg.Orgs, Repos: []RepoStatus{}, Apps: []App{}, Instances: []Instance{}, Unmanaged: []Unmanaged{}}
	auth, warnings := resolveAuth(ctx, cfg)
	inv.Errors = append(inv.Errors, warnings...)
	c := &client{http: cfg.HTTP, githubAPI: cfg.GitHubAPI, goProxy: cfg.GoProxy, npmRegistry: cfg.NPMRegistry, auth: auth, blobs: cfg.Blobs}
	// Nothing below may carry a token out in its text.
	defer inv.scrub(auth.secrets())

	var repos []ghRepo
	for _, org := range cfg.Orgs {
		if _, err := auth.token(org); err != nil {
			continue // fails closed; resolveAuth has already said why
		}
		list, err := c.listRepos(ctx, org)
		if err != nil {
			inv.Errors = append(inv.Errors, "list "+org+": "+err.Error())
			continue
		}
		repos = append(repos, list...)
	}
	if len(repos) == 0 && len(inv.Errors) > 0 {
		// Nothing could be listed: an inventory of errors is not one to keep.
		return nil, errors.New(scrub(strings.Join(inv.Errors, "; "), auth.secrets()))
	}
	sort.Slice(repos, func(i, j int) bool { return repos[i].FullName < repos[j].FullName })

	statuses := make([]RepoStatus, len(repos))
	apps := make([][]App, len(repos))
	unmanaged := make([]*Unmanaged, len(repos))
	sem := make(chan struct{}, cfg.Parallel)
	var wg sync.WaitGroup
	for i, r := range repos {
		wg.Add(1)
		go func(i int, r ghRepo) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			statuses[i], apps[i], unmanaged[i] = scanRepo(ctx, c, r, cfg.Shape)
		}(i, r)
	}

	// The line, the instances file and Cerberus do not depend on the repositories: read them
	// meanwhile. The instances are asked once the apps are known, to match resources to them.
	lineDone := make(chan Line, 1)
	go func() { lineDone <- c.fetchLine(ctx, SurfaceNPMPackages) }()
	var fileInstances []InstanceConfig
	var resources []Resource
	var instErrs []string
	instDone := make(chan struct{})
	go func() {
		defer close(instDone)
		if cfg.InstancesFile != "-" {
			list, found, err := LoadInstances(cfg.InstancesFile)
			if found {
				inv.InstancesConfig = cfg.InstancesFile
			}
			if err != nil {
				instErrs = append(instErrs, "instances: "+err.Error())
			} else {
				fileInstances = list
			}
		}
		if cfg.Cerberus != nil {
			cb, err := cfg.Cerberus(ctx)
			inv.Cerberus, resources = cb.From, cb.Resources
			if err != nil {
				instErrs = append(instErrs, err.Error())
			}
		}
	}()

	wg.Wait()
	line := <-lineDone
	<-instDone
	inv.Errors = append(inv.Errors, instErrs...)
	for _, u := range unmanaged {
		if u != nil {
			inv.Unmanaged = append(inv.Unmanaged, *u)
		}
	}

	// Packages an app depends on that the line does not cover yet.
	var extra []string
	for _, as := range apps {
		for _, a := range as {
			for _, p := range a.NPM {
				if _, ok := line.NPM[p.Package]; !ok && !contains(SurfaceNPMPackages, p.Package) && !contains(extra, p.Package) {
					extra = append(extra, p.Package)
				}
			}
		}
	}
	if len(extra) > 0 {
		more := c.fetchLine(ctx, extra)
		for k, v := range more.NPM {
			line.NPM[k] = v
		}
		for _, e := range more.Errors {
			if strings.HasPrefix(e, "npm ") {
				line.Errors = append(line.Errors, e)
			}
		}
	}
	inv.Line = line
	inv.Repos = statuses

	for _, as := range apps {
		for _, a := range as {
			if a.Kind == KindFrameworkExample {
				a.Drift = Drift{Status: DriftUnknown, Latest: line.Surface, Pins: []PinSource{},
					Notes: []string{"framework example: it builds against Surface's own source, not a release"}}
			} else {
				a.Drift = ComputeDrift(a.Go, a.NPM, a.Lock, line)
			}
			a.Substrate = ComputeSubstrate(a.Go, line)
			inv.Apps = append(inv.Apps, a)
		}
	}
	if err := ctx.Err(); err != nil {
		// Cut short: what was read is partial, and a Service must not cache it.
		return nil, fmt.Errorf("inventory: %w", err)
	}
	instances := runInstances(ctx, cfg, planInstances(resources, fileInstances, inv.Apps, inv.Unmanaged, cfg.CerberusTag))
	matchInstances(inv, instances)
	inv.Took = cfg.Now().Sub(start).Milliseconds()
	return inv, nil
}

// scrub takes every secret out of the inventory's text.
func (inv *Inventory) scrub(secrets []string) {
	if len(secrets) == 0 {
		return
	}
	for i := range inv.Errors {
		inv.Errors[i] = scrub(inv.Errors[i], secrets)
	}
	for i := range inv.Line.Errors {
		inv.Line.Errors[i] = scrub(inv.Line.Errors[i], secrets)
	}
	for i := range inv.Repos {
		inv.Repos[i].Error = scrub(inv.Repos[i].Error, secrets)
	}
	for i := range inv.Apps {
		for j := range inv.Apps[i].Errors {
			inv.Apps[i].Errors[j] = scrub(inv.Apps[i].Errors[j], secrets)
		}
	}
}

// matchInstances attaches each instance to its app (by app id, repository or key) and says
// whether it runs the repository's head.
func matchInstances(inv *Inventory, instances []Instance) {
	for _, in := range instances {
		for i := range inv.Apps {
			if in.NoManifest {
				break
			}
			a := &inv.Apps[i]
			if !a.matches(in.App) {
				continue
			}
			in.Matched = true
			if in.Version != nil && in.Version.AppRevision != "" && a.HeadSHA != "" {
				at := in.Version.AppRevision == a.HeadSHA
				in.AtHead = &at
			}
			a.Instances = append(a.Instances, in)
			break
		}
		inv.Instances = append(inv.Instances, in)
	}
}

// runInstances asks every planned instance for /api/version, each with its own timeout, and
// keeps what is already known of the others (a stopped resource). An instance that needs to
// show a Surface app and does not (no Surface version in its answer) is dropped.
func runInstances(ctx context.Context, cfg Config, plan []planned) []Instance {
	out := make([]Instance, len(plan))
	keep := make([]bool, len(plan))
	var wg sync.WaitGroup
	for i, p := range plan {
		if !p.probe {
			p.inst.CheckedAt = cfg.Now().UTC()
			out[i], keep[i] = p.inst, true
			continue
		}
		wg.Add(1)
		go func(i int, p planned) {
			defer wg.Done()
			got := probe(ctx, cfg.HTTP, p.cfg, cfg.InstanceTimeout, cfg.Now)
			got.Source, got.Resource, got.ResourceStatus = p.inst.Source, p.inst.Resource, p.inst.ResourceStatus
			got.MatchedBy, got.NoManifest, got.UnmanagedRepo = p.inst.MatchedBy, p.inst.NoManifest, p.inst.UnmanagedRepo
			out[i] = got
			// A Surface app shows its Surface Go version in /api/version or, with sign-in on,
			// its Surface web version in the public /surface-build.json.
			keep[i] = !p.needSurface || (got.Version != nil && (got.Version.SurfaceGoVersion != "" || got.Version.SurfaceWebVersion != ""))
		}(i, p)
	}
	wg.Wait()
	kept := out[:0]
	for i, in := range out {
		if keep[i] {
			kept = append(kept, in)
		}
	}
	return kept
}

// matches reports whether ref names this app: its id, its repository (owner/name or name)
// or its key.
func (a App) matches(ref string) bool {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return false
	}
	return ref == a.ID || ref == a.Key || strings.EqualFold(ref, a.Repo) || strings.EqualFold(ref, path.Base(a.Repo))
}

// Find returns the app ref names, preferring an app over a framework example.
func (inv *Inventory) Find(ref string) (App, bool) {
	var found *App
	for i := range inv.Apps {
		if inv.Apps[i].matches(ref) {
			if found == nil || (found.Kind != KindApp && inv.Apps[i].Kind == KindApp) {
				found = &inv.Apps[i]
			}
		}
	}
	if found == nil {
		return App{}, false
	}
	return *found, true
}

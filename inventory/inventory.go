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
	return c
}

// Build runs the whole inventory once.
func Build(ctx context.Context, cfg Config) (*Inventory, error) {
	cfg = cfg.withDefaults()
	start := cfg.Now()
	inv := &Inventory{GeneratedAt: start.UTC(), Orgs: cfg.Orgs, Repos: []RepoStatus{}, Apps: []App{}, Instances: []Instance{}}
	auth, warnings := resolveAuth(ctx, cfg)
	inv.Errors = append(inv.Errors, warnings...)
	c := &client{http: cfg.HTTP, githubAPI: cfg.GitHubAPI, goProxy: cfg.GoProxy, npmRegistry: cfg.NPMRegistry, auth: auth}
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
	sem := make(chan struct{}, cfg.Parallel)
	var wg sync.WaitGroup
	for i, r := range repos {
		wg.Add(1)
		go func(i int, r ghRepo) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			statuses[i], apps[i] = scanRepo(ctx, c, r)
		}(i, r)
	}

	// The line and the instances do not depend on the repositories: fetch them meanwhile.
	lineDone := make(chan Line, 1)
	go func() { lineDone <- c.fetchLine(ctx, SurfaceNPMPackages) }()
	var instances []Instance
	instDone := make(chan struct{})
	go func() {
		defer close(instDone)
		if cfg.InstancesFile == "-" {
			return
		}
		list, found, err := LoadInstances(cfg.InstancesFile)
		if found {
			inv.InstancesConfig = cfg.InstancesFile
		}
		if err != nil {
			inv.Errors = append(inv.Errors, "instances: "+err.Error())
			return
		}
		instances = probeInstances(ctx, cfg.HTTP, list, cfg.InstanceTimeout, cfg.Now)
	}()

	wg.Wait()
	line := <-lineDone
	<-instDone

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

package catalog

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/hollis-labs/manifold/inventory"
)

// Where the presets are.
const (
	SurfaceRepo      = "hollis-labs/surface"
	SurfacePresetDir = "scaffolding/presets"
	SubstrateRepo    = "hollis-labs/substrate"
	FolioPresetDir   = "folio/presets"
)

// Config says where to read and how.
type Config struct {
	// Line is the current version line. Required.
	Line func(context.Context) (inventory.Line, error)
	// HTTP makes every call; tests give it a fake transport. Default: a 30 s timeout.
	HTTP *http.Client
	// TokenDir holds one GitHub token per org. Default: $MANIFOLD_GITHUB_TOKEN_DIR. Without
	// one the calls are unauthenticated.
	TokenDir string
	// GitHubAPI is the API's base URL (default inventory.DefaultGitHubAPI).
	GitHubAPI string
	// Parallel bounds concurrent file reads (default 6).
	Parallel int
	Now      func() time.Time
}

func (c Config) withDefaults() Config {
	if c.HTTP == nil {
		c.HTTP = &http.Client{Timeout: 30 * time.Second}
	}
	if c.TokenDir == "" {
		c.TokenDir = os.Getenv(inventory.TokenDirEnv)
	}
	if c.GitHubAPI == "" {
		c.GitHubAPI = inventory.DefaultGitHubAPI
	}
	if c.Parallel <= 0 {
		c.Parallel = 6
	}
	if c.Now == nil {
		c.Now = time.Now
	}
	return c
}

// pseudoRe is a Go pseudo-version's tail: the commit time and the 12-character commit prefix.
var pseudoRe = regexp.MustCompile(`-(?:0\.)?\d{14}-([0-9a-f]{12})(?:\+incompatible)?$`)

// SubstrateRef is the Substrate ref a version names: the commit of a pseudo-version, else the
// version itself (a tag). "" is main.
func SubstrateRef(version string) string {
	if m := pseudoRe.FindStringSubmatch(version); m != nil {
		return m[1]
	}
	if version == "" {
		return "main"
	}
	return version
}

// Build reads the catalog once: the embedded collection snapshot, and the presets at the line's
// Surface tag and Substrate commit. A source that cannot be read is an error in the catalog;
// when no preset at all could be read, the build fails, so a cache keeps the last good one.
func Build(ctx context.Context, cfg Config) (*Catalog, error) {
	cfg = cfg.withDefaults()
	if cfg.Line == nil {
		return nil, errors.New("catalog: no version line source")
	}
	line, err := cfg.Line(ctx)
	if err != nil {
		return nil, fmt.Errorf("catalog: the version line: %w", err)
	}
	c := &Catalog{GeneratedAt: cfg.Now().UTC(), Line: line, Presets: []Preset{}}
	mods, _, err := SurfaceModules()
	if err != nil {
		c.Errors = append(c.Errors, err.Error())
	}
	c.SurfaceModules = append([]Module{}, mods...)

	auth := newTokens(cfg.TokenDir)
	g := &github{http: cfg.HTTP, api: strings.TrimSuffix(cfg.GitHubAPI, "/"), auth: auth}
	sem := make(chan struct{}, cfg.Parallel)

	var surface, folio []Preset
	var surfaceErrs, folioErrs []string
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		if line.Surface == "" {
			surfaceErrs = []string{"surface presets: the line names no Surface release"}
			return
		}
		surface, surfaceErrs = readPresets(ctx, g, sem, SourceSurface, SurfaceRepo, SurfacePresetDir, line.Surface)
	}()
	go func() {
		defer wg.Done()
		ref := SubstrateRef(line.Substrate)
		var pre []string
		if line.Substrate == "" {
			pre = append(pre, "folio presets: the line names no Substrate version, so they are read at substrate main")
		}
		sha, err := g.commit(ctx, SubstrateRepo, ref)
		if err != nil {
			folioErrs = append(pre, "folio presets: "+SubstrateRepo+"@"+ref+": "+err.Error())
			return
		}
		folio, folioErrs = readPresets(ctx, g, sem, SourceFolio, SubstrateRepo, FolioPresetDir, sha)
		folioErrs = append(pre, folioErrs...)
	}()
	wg.Wait()

	c.Presets = append(append(c.Presets, surface...), folio...)
	c.Errors = append(append(c.Errors, surfaceErrs...), folioErrs...)
	secrets := auth.secrets()
	for i := range c.Errors {
		c.Errors[i] = scrub(c.Errors[i], secrets)
	}
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("catalog: %w", err)
	}
	if len(c.Presets) == 0 && len(c.Errors) > 0 {
		return nil, errors.New(scrub("catalog: no preset could be read: "+strings.Join(c.Errors, "; "), secrets))
	}
	return c, nil
}

// readPresets reads every <dir>/<id>/preset.yaml in repo at ref, sorted by id.
func readPresets(ctx context.Context, g *github, sem chan struct{}, source, repo, dir, ref string) ([]Preset, []string) {
	names, err := g.dirs(ctx, repo, dir, ref)
	if err != nil {
		return nil, []string{source + " presets: " + repo + "/" + dir + "@" + ref + ": " + err.Error()}
	}
	sort.Strings(names)
	presets := make([]*Preset, len(names))
	errs := make([]string, len(names))
	var wg sync.WaitGroup
	for i, name := range names {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			p := path.Join(dir, name)
			raw, err := g.file(ctx, repo, p+"/preset.yaml", ref)
			if errors.Is(err, errNotFound) {
				return // a directory that is not a preset
			}
			if err != nil {
				errs[i] = source + " preset " + name + ": " + err.Error()
				return
			}
			pr, err := ParsePreset(raw, name)
			if err != nil {
				errs[i] = source + " preset " + repo + "/" + p + ": " + err.Error()
				return
			}
			pr.Source, pr.Repo, pr.Path, pr.Ref = source, repo, p, ref
			presets[i] = &pr
		}()
	}
	wg.Wait()
	var out []Preset
	var outErrs []string
	for i := range names {
		if presets[i] != nil {
			out = append(out, *presets[i])
		}
		if errs[i] != "" {
			outErrs = append(outErrs, errs[i])
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, outErrs
}

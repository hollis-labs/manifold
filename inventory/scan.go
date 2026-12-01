package inventory

import (
	"context"
	"errors"
	"path"
	"sort"
	"strings"
	"sync"

	"github.com/hollis-labs/manifold/manifest"
)

// skipDirs are path segments whose manifests and package.json files are not an app's.
var skipDirs = map[string]bool{"node_modules": true, "vendor": true, "testdata": true}

// skipped reports whether p lies under a directory the scan ignores.
func skipped(p string) bool {
	if strings.Contains("/"+p, "/scaffolding/presets/") {
		return true
	}
	for _, seg := range strings.Split(path.Dir(p), "/") {
		if skipDirs[seg] {
			return true
		}
	}
	return false
}

// FindManifests lists the app manifests in a tree, sorted: every manifold.yaml, and every
// surface.yaml that has no manifold.yaml beside it (during the move an app may keep both, and
// manifold.yaml is the one that describes it).
func FindManifests(paths []string) []string {
	manifold := map[string]bool{}
	for _, p := range paths {
		if path.Base(p) == manifest.FileName && !skipped(p) {
			manifold[path.Dir(p)] = true
		}
	}
	var out []string
	for _, p := range paths {
		if skipped(p) {
			continue
		}
		switch path.Base(p) {
		case manifest.FileName:
			out = append(out, p)
		case manifest.LegacyFileName:
			if !manifold[path.Dir(p)] {
				out = append(out, p)
			}
		}
	}
	sort.Strings(out)
	return out
}

// nearest is the file named name in dir or the closest directory above it, or "".
func nearest(files map[string]string, dir, name string) string {
	for {
		p := name
		if dir != "." && dir != "" {
			p = dir + "/" + name
		}
		if _, ok := files[p]; ok {
			return p
		}
		if dir == "." || dir == "" {
			return ""
		}
		dir = path.Dir(dir)
	}
}

// scanRepo reads one repository: its apps (one per manifest, each checked by shape when it is
// set), or, when it has none, whether it looks like an app all the same (unmanaged).
func scanRepo(ctx context.Context, c *client, r ghRepo, shape ShapeFunc) (RepoStatus, []App, *Unmanaged) {
	st := RepoStatus{Repo: r.FullName, Private: r.Private, Archived: r.Archived, DefaultBranch: r.DefaultBranch}
	if r.DefaultBranch == "" {
		st.Empty = true
		return st, nil, nil
	}
	sha, ok, err := c.headSHA(ctx, r.FullName, r.DefaultBranch)
	if err != nil {
		st.Error = err.Error()
		return st, nil, nil
	}
	if !ok {
		st.Empty = true
		return st, nil, nil
	}
	st.HeadSHA = sha
	tree, err := c.tree(ctx, r.FullName, sha)
	if err != nil {
		st.Error = err.Error()
		return st, nil, nil
	}
	blobs := map[string]string{} // path -> blob sha
	var paths []string
	for _, e := range tree.Tree {
		if e.Type == "blob" {
			blobs[e.Path] = e.SHA
			paths = append(paths, e.Path)
		}
	}
	manifests := FindManifests(paths)
	st.Manifests = len(manifests)
	if tree.Truncated {
		st.Error = "the git tree is truncated: some files were not seen"
	}
	f := &files{c: c, repo: r.FullName, blobs: blobs, cache: map[string]fileResult{}}
	sort.Strings(paths)
	if len(manifests) == 0 {
		return st, nil, detectRepo(ctx, f, r, sha, paths, &st)
	}

	// Every package.json outside the skipped directories: the repository's npm pins.
	var npm []NPMPin
	var npmErrs []string
	for _, p := range paths {
		if path.Base(p) != "package.json" || skipped(p) {
			continue
		}
		raw, err := f.read(ctx, p)
		if err != nil {
			npmErrs = append(npmErrs, err.Error())
			continue
		}
		pins, err := ParsePackageJSON(p, raw)
		if err != nil {
			npmErrs = append(npmErrs, err.Error())
			continue
		}
		npm = append(npm, pins...)
	}

	var apps []App
	for _, mp := range manifests {
		a, notApp := readApp(ctx, f, r, sha, mp)
		if notApp != "" {
			st.Ignored = append(st.Ignored, mp+": "+notApp)
			continue
		}
		a.NPM = npm
		a.Errors = append(a.Errors, npmErrs...)
		apps = append(apps, a)
	}
	st.Manifests = len(apps)
	if len(apps) == 0 {
		return st, nil, detectRepo(ctx, f, r, sha, paths, &st)
	}

	// CI and open pull requests are the repository's, shared by its apps.
	var ci *CIRun
	var prs *int
	var ciErr, prErr error
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); ci, ciErr = c.latestRun(ctx, r.FullName, r.DefaultBranch) }()
	go func() {
		defer wg.Done()
		n, err := c.openPRs(ctx, r.FullName)
		if err == nil {
			prs = &n
		}
		prErr = err
	}()
	wg.Wait()
	for i := range apps {
		apps[i].CI, apps[i].OpenPRs = ci, prs
		if ciErr != nil {
			apps[i].Errors = append(apps[i].Errors, "ci: "+ciErr.Error())
		}
		if prErr != nil {
			apps[i].Errors = append(apps[i].Errors, "open prs: "+prErr.Error())
		}
	}
	if shape != nil {
		for i := range apps {
			if apps[i].Kind != KindApp {
				continue // a framework example builds against Surface's own source
			}
			apps[i].Shape = shape(ctx, ShapeInput{App: apps[i], Paths: paths, Read: f.read})
		}
	}
	return st, apps, nil
}

// detectRepo is the repository as an unmanaged app when it looks like one, else nil.
func detectRepo(ctx context.Context, f *files, r ghRepo, sha string, paths []string, st *RepoStatus) *Unmanaged {
	reasons, errs := DetectUnmanaged(ctx, paths, f.read)
	if len(errs) > 0 && st.Error == "" {
		st.Error = "unmanaged detection: " + strings.Join(errs, "; ")
	}
	if len(reasons) == 0 {
		return nil
	}
	return &Unmanaged{
		Repo: r.FullName, RepoURL: r.HTMLURL, Private: r.Private, Archived: r.Archived,
		DefaultBranch: r.DefaultBranch, HeadSHA: sha, Reasons: reasons,
	}
}

// readApp reads one app manifest (manifold.yaml, or a surface.yaml) and the pins around it.
// notApp is why the file is not an app manifest (a file of another tool that happens to have
// the name).
func readApp(ctx context.Context, f *files, r ghRepo, sha, manifestPath string) (a App, notApp string) {
	dir := path.Dir(manifestPath)
	a = App{
		Key: r.FullName + ":" + manifestPath, Kind: KindApp, Repo: r.FullName, RepoURL: r.HTMLURL,
		Private: r.Private, Archived: r.Archived, DefaultBranch: r.DefaultBranch, HeadSHA: sha,
		Path: manifestPath, Manifest: path.Base(manifestPath), Modules: []Module{},
	}
	if a.Manifest == manifest.FileName {
		if _, ok := f.blobs[path.Join(dir, manifest.LegacyFileName)]; ok {
			a.SurfaceYAML = path.Join(dir, manifest.LegacyFileName)
		}
	}
	if r.FullName == FrameworkRepo {
		a.Kind = KindFrameworkExample
	}
	rootDir := "."
	if gm := nearest(f.blobs, dir, "go.mod"); gm != "" {
		rootDir = path.Dir(gm)
	}
	raw, err := f.read(ctx, manifestPath)
	if err != nil {
		a.Errors = append(a.Errors, err.Error())
	} else {
		parse, kind := ParseSurfaceYAML, "Surface"
		if a.Manifest == manifest.FileName {
			parse, kind = ParseManifoldYAML, "Manifold"
		}
		m, err := parse(raw)
		if errors.Is(err, ErrNotManifest) {
			return a, "no app: key, so not a " + kind + " app manifest"
		}
		if err != nil {
			a.Errors = append(a.Errors, manifestPath+": "+err.Error())
		}
		a.ID, a.Title, a.Addr, a.Auth = m.App, m.Title, m.Addr, m.Auth
		for _, ref := range m.Modules {
			a.Modules = append(a.Modules, resolveModule(f.blobs, rootDir, ref))
		}
	}
	if a.Title == "" {
		a.Title = a.ID
	}
	if a.ID == "" {
		a.ID = path.Base(r.FullName)
	}

	if gm := nearest(f.blobs, dir, "go.mod"); gm != "" {
		if raw, err := f.read(ctx, gm); err != nil {
			a.Errors = append(a.Errors, err.Error())
		} else if g, err := ParseGoMod(raw); err != nil {
			a.Errors = append(a.Errors, gm+": "+err.Error())
		} else {
			g.Path = gm
			a.Go = &g
		}
	}
	if lp := nearest(f.blobs, dir, "ui.lock.json"); lp != "" {
		if raw, err := f.read(ctx, lp); err != nil {
			a.Errors = append(a.Errors, err.Error())
		} else if l, err := ParseUILock(lp, raw); err != nil {
			a.Errors = append(a.Errors, err.Error())
		} else {
			a.Lock = &l
		}
	}
	if dp := nearest(f.blobs, dir, "deploy.yaml"); dp != "" {
		if raw, err := f.read(ctx, dp); err != nil {
			a.Errors = append(a.Errors, err.Error())
		} else if d, err := ParseDeployYAML(dp, raw); err != nil {
			a.Errors = append(a.Errors, err.Error())
		} else {
			a.Deploy = &d
		}
	}
	return a, ""
}

// resolveModule says where a module entry comes from, as `surface generate` would: a plain id
// is the repository's modules/<id> when that exists, else one of Surface's.
func resolveModule(blobs map[string]string, rootDir string, ref ModuleRef) Module {
	m := Module{ID: ref.ID, Import: ref.Import, Web: ref.Web}
	if ref.Import != "" {
		m.Source = "external"
		if strings.HasPrefix(ref.Import, surfaceGoModule+"/modules/") {
			m.Source = "surface"
		}
		return m
	}
	prefix := "modules/" + ref.ID + "/"
	if rootDir != "." {
		prefix = rootDir + "/" + prefix
	}
	for p := range blobs {
		if strings.HasPrefix(p, prefix) {
			m.Source = "local"
			if _, ok := blobs[prefix+"web/index.tsx"]; ok {
				m.Web = "modules/" + ref.ID + "/web/index.tsx"
			}
			return m
		}
	}
	m.Source = "surface"
	m.Import = surfaceGoModule + "/modules/" + ref.ID
	return m
}

// files reads blobs of one tree, once each.
type files struct {
	c     *client
	repo  string
	blobs map[string]string
	mu    sync.Mutex
	cache map[string]fileResult
}

type fileResult struct {
	raw []byte
	err error
}

func (f *files) read(ctx context.Context, p string) ([]byte, error) {
	f.mu.Lock()
	if r, ok := f.cache[p]; ok {
		f.mu.Unlock()
		return r.raw, r.err
	}
	f.mu.Unlock()
	raw, err := f.c.blob(ctx, f.repo, f.blobs[p])
	if err != nil {
		err = &fileError{path: p, err: err}
	}
	f.mu.Lock()
	f.cache[p] = fileResult{raw, err}
	f.mu.Unlock()
	return raw, err
}

type fileError struct {
	path string
	err  error
}

func (e *fileError) Error() string { return e.path + ": " + e.err.Error() }
func (e *fileError) Unwrap() error { return e.err }

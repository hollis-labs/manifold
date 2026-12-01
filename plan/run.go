package plan

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/hollis-labs/manifold/inventory"
)

// MaxDiff caps the diff kept in the record. The full diff is kept beside it for Apply.
const MaxDiff = 1 << 20

const (
	surfaceModule   = "github.com/hollis-labs/surface"
	substrateModule = "github.com/hollis-labs/substrate"
	surfaceTool     = "github.com/hollis-labs/surface/cmd/surface"
)

// Step names.
const (
	stepClone     = "clone"
	stepEdit      = "edit"
	stepGetSurf   = "go get surface"
	stepGetSubstr = "go get substrate"
	stepNPM       = "npm install"
	stepUISync    = "surface-ui sync"
	stepGenerate  = "surface generate"
	stepTidy      = "go mod tidy"
	stepGoGen     = "go generate"
)

// plannedSteps are the steps a plan will take, pending, so a view can show what is ahead.
func plannedSteps(app inventory.App, changes []Change) []Step {
	steps := []Step{
		{Name: stepClone, Cmd: "git fetch --depth 1 origin " + cloneRef(app), Status: StepPending},
		{Name: stepEdit, Cmd: "edit " + generateManifest(app), Status: StepPending},
	}
	if c, ok := lineChange(changes); ok {
		steps = append(steps, Step{Name: stepGetSurf, Cmd: "go get " + surfaceModule + "@" + c.Surface, Status: StepPending})
		if c.Substrate != "" {
			steps = append(steps, Step{Name: stepGetSubstr, Cmd: "go get " + substrateModule + "@" + c.Substrate, Status: StepPending})
		}
		steps = append(steps,
			Step{Name: stepNPM, Cmd: "npm install --ignore-scripts --no-audit --no-fund", Status: StepPending},
			Step{Name: stepUISync, Cmd: "npx --no-install surface-ui sync", Status: StepPending})
	}
	return append(steps,
		Step{Name: stepGenerate, Cmd: "go tool surface generate -f " + generateManifest(app), Status: StepPending},
		Step{Name: stepTidy, Cmd: "go mod tidy", Status: StepPending},
		Step{Name: stepGoGen, Cmd: "go generate ./...", Status: StepPending})
}

func lineChange(changes []Change) (Change, bool) {
	for _, c := range changes {
		if c.Kind == KindSetLine {
			return c, true
		}
	}
	return Change{}, false
}

// sandbox is one run's directories and environment.
type sandbox struct {
	r       *Run
	root    string // <Dir>/<id>
	src     string // the clone
	home    string // HOME: the git config with the tokens, removed after the checks
	goDir   string // the Go module's directory, relative to src
	env     []string
	timeout time.Duration
	// tokenErr is why there is no read token for the app's org, for a failed clone.
	tokenErr error
}

// runPipeline is the real run: clone, edit, the tools, the checks, the diff.
func runPipeline(ctx context.Context, r *Run) error {
	cfg := r.m.cfg
	app := r.App
	if app.Repo == "" {
		return errors.New("the plan's app is not known (the server restarted before it ran)")
	}
	s := &sandbox{r: r, root: filepath.Join(cfg.Dir, r.ID), timeout: cfg.StepTimeout}
	s.src = filepath.Join(s.root, "src")
	s.home = filepath.Join(s.root, "home")
	tmp := filepath.Join(s.root, "tmp")
	defer removeAll(s.root)
	for _, d := range []string{s.root, s.home, tmp} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return err
		}
	}
	cache := filepath.Join(cfg.Dir, ".cache")
	for _, d := range []string{"gopath", "gomod", "gobuild", "npm"} {
		if err := os.MkdirAll(filepath.Join(cache, d), 0o700); err != nil {
			return err
		}
	}

	// The read tokens: the app's org for the clone, every org for private Go modules. They
	// go in the sandbox's git config, never in a URL, an argument or the environment.
	orgs := append([]string{owner(app.Repo)}, cfg.Orgs...)
	tokens := readTokens(cfg.TokenDir, orgs)
	if _, ok := tokens[owner(app.Repo)]; !ok {
		if cfg.TokenDir == "" {
			s.tokenErr = fmt.Errorf("%s is not set: cloning without a token (public repositories only)", inventory.TokenDirEnv)
		} else {
			_, s.tokenErr = readToken(cfg.TokenDir, inventory.TokenDirEnv, owner(app.Repo))
		}
	}
	for _, t := range tokens {
		r.sec.add(t)
	}
	if err := writeGitConfig(s.home, tokens, ""); err != nil {
		return err
	}
	s.env = toolEnv(cfg, s.home, tmp, cache)

	if err := s.clone(ctx, app); err != nil {
		return err
	}
	s.goDir = "."
	if app.Go != nil && app.Go.Path != "" {
		s.goDir = path.Dir(app.Go.Path)
	}

	err := s.steps(ctx)
	if err == nil {
		s.checks(ctx)
	}
	// The tokens leave the sandbox before anything else is read from it.
	_ = os.Remove(filepath.Join(s.home, ".gitconfig"))
	if derr := s.diff(); derr != nil && err == nil {
		err = derr
	}
	return err
}

// toolEnv is the tools' whole environment: no token, no inherited variable but PATH.
func toolEnv(cfg Config, home, tmp, cache string) []string {
	// Our own orgs' modules are not checked against the public checksum database: new commits
	// of them are not in it yet, and go.sum records their hashes either way.
	var nosum []string
	for _, o := range cfg.Orgs {
		nosum = append(nosum, "github.com/"+o)
	}
	var private []string
	if cfg.PrivateRepos != nil {
		for _, r := range cfg.PrivateRepos() {
			private = append(private, "github.com/"+r)
		}
	} else {
		for _, o := range cfg.Orgs {
			private = append(private, "github.com/"+o)
		}
	}
	return []string{
		"PATH=" + cfg.PATH,
		"HOME=" + home,
		"TMPDIR=" + tmp,
		"LANG=C.UTF-8",
		"GOPATH=" + filepath.Join(cache, "gopath"),
		"GOMODCACHE=" + filepath.Join(cache, "gomod"),
		"GOCACHE=" + filepath.Join(cache, "gobuild"),
		"GOFLAGS=-mod=mod -modcacherw",
		"GOPRIVATE=" + strings.Join(private, ","),
		"GONOSUMDB=" + strings.Join(nosum, ","),
		"npm_config_cache=" + filepath.Join(cache, "npm"),
		"npm_config_update_notifier=false",
		"npm_config_fund=false",
		"npm_config_audit=false",
		"GIT_TERMINAL_PROMPT=0",
		"GIT_CONFIG_NOSYSTEM=1",
	}
}

// writeGitConfig writes home/.gitconfig (0600): no credential helper, and for each org with
// a token the Authorization header git sends to https://github.com/<org>/... only.
func writeGitConfig(home string, tokens map[string]string, author string) error {
	var b strings.Builder
	b.WriteString("[credential]\n\thelper =\n[advice]\n\tdetachedHead = false\n[init]\n\tdefaultBranch = main\n")
	if author != "" {
		name, email := splitAuthor(author)
		fmt.Fprintf(&b, "[user]\n\tname = %s\n\temail = %s\n", strconv.Quote(name), strconv.Quote(email))
	}
	orgs := make([]string, 0, len(tokens))
	for o := range tokens {
		orgs = append(orgs, o)
	}
	sort.Strings(orgs)
	for _, o := range orgs {
		fmt.Fprintf(&b, "[http \"https://github.com/%s\"]\n\textraHeader = Authorization: %s\n", o, basicAuth(tokens[o]))
	}
	p := filepath.Join(home, ".gitconfig")
	if err := os.WriteFile(p, []byte(b.String()), 0o600); err != nil {
		return err
	}
	return os.Chmod(p, 0o600)
}

// stepIndex is the index of the named step, or -1.
func (s *sandbox) stepIndex(name string) int {
	idx := -1
	s.r.m.mu.Lock()
	if p, ok := s.r.m.plans[s.r.ID]; ok {
		for i, st := range p.Steps {
			if st.Name == name {
				idx = i
			}
		}
	}
	s.r.m.mu.Unlock()
	return idx
}

// skip marks a step skipped with the reason.
func (s *sandbox) skip(name, why string) {
	s.r.SetStep(s.stepIndex(name), func(st *Step) { st.Status, st.OutputTail = StepSkipped, why })
}

// run runs commands in dir (relative to src) as one step, recording it. The step fails at
// the first command that does.
func (s *sandbox) run(ctx context.Context, name, dir string, cmds ...[]string) error {
	i := s.stepIndex(name)
	shown := make([]string, len(cmds))
	for j, c := range cmds {
		shown[j] = strings.Join(c, " ")
	}
	s.r.SetStep(i, func(st *Step) { st.Status, st.Cmd = StepRunning, strings.Join(shown, " && ") })
	var out strings.Builder
	var took time.Duration
	var err error
	for _, c := range cmds {
		res := runCmd(ctx, filepath.Join(s.src, dir), s.env, s.timeout, s.r.sec, c...)
		took += res.Took
		if len(cmds) > 1 {
			out.WriteString("$ " + strings.Join(c, " ") + "\n")
		}
		out.WriteString(res.Output)
		if res.Err != nil {
			err = fmt.Errorf("%s: %s: %w", name, strings.Join(c, " "), res.Err)
			break
		}
	}
	status := StepOK
	if err != nil {
		status = StepFailed
		if !strings.HasSuffix(out.String(), "\n") && out.Len() > 0 {
			out.WriteString("\n")
		}
		out.WriteString(err.Error())
	}
	text := tail(s.r.sec.scrub(out.String()), TailBytes, false)
	s.r.SetStep(i, func(st *Step) { st.Status, st.TookMS, st.OutputTail = status, took.Milliseconds(), text })
	return err
}

// clone fetches the one commit the plan is based on.
func (s *sandbox) clone(ctx context.Context, app inventory.App) error {
	url := s.r.m.cfg.GitURL(app.Repo)
	if err := os.MkdirAll(s.src, 0o700); err != nil {
		return err
	}
	// The plan starts from the default branch as it is now, not the commit the inventory
	// cached (it can be minutes old): the base is read back from the checkout below.
	ref := app.HeadSHA
	if app.DefaultBranch != "" {
		ref = "refs/heads/" + app.DefaultBranch
	}
	err := s.run(ctx, stepClone, ".",
		[]string{"git", "init", "-q"},
		[]string{"git", "remote", "add", "origin", url},
		[]string{"git", "fetch", "-q", "--depth", "1", "--no-tags", "origin", ref},
		[]string{"git", "checkout", "-q", "--detach", "FETCH_HEAD"},
	)
	if err != nil && app.DefaultBranch != "" {
		// A server that will not serve a commit by its id: the branch's recent history.
		err = s.run(ctx, stepClone, ".",
			[]string{"git", "fetch", "-q", "--depth", "50", "--no-tags", "origin", app.DefaultBranch},
			[]string{"git", "checkout", "-q", "--detach", app.HeadSHA},
		)
	}
	if err != nil {
		if s.tokenErr != nil {
			return fmt.Errorf("%w (%v)", err, s.tokenErr)
		}
		return err
	}
	if res := runCmd(ctx, s.src, s.env, s.timeout, s.r.sec, "git", "rev-parse", "HEAD"); res.Err == nil {
		if sha := strings.TrimSpace(res.Output); len(sha) == 40 {
			s.r.Update(func(p *Plan) { p.BaseSHA = sha })
		}
	}
	// node_modules never enters the diff, whatever the repository ignores.
	_ = os.WriteFile(filepath.Join(s.src, ".git", "info", "exclude"), []byte("node_modules/\n"), 0o600)
	return nil
}

// steps edits the files and runs the tools.
func (s *sandbox) steps(ctx context.Context) error {
	app := s.r.App
	line, hasLine := lineChange(s.r.Changes)
	ei := s.stepIndex(stepEdit)
	s.r.SetStep(ei, func(st *Step) { st.Status = StepRunning })
	start := time.Now()
	notes, npmDirs, lockPath, lockMoved, err := s.edit(line, hasLine)
	status := StepOK
	text := strings.Join(notes, "\n")
	if err != nil {
		status = StepFailed
		text = strings.TrimSpace(text + "\n" + err.Error())
	}
	text = s.r.sec.scrub(text)
	s.r.SetStep(ei, func(st *Step) {
		st.Status, st.TookMS, st.OutputTail = status, time.Since(start).Milliseconds(), text
	})
	if err != nil {
		return fmt.Errorf("edit: %w", err)
	}

	goMod, _ := os.ReadFile(filepath.Join(s.src, s.goDir, "go.mod"))
	if goMod == nil {
		return fmt.Errorf("no go.mod at %s", path.Join(s.goDir, "go.mod"))
	}
	if hasLine {
		if app.Go != nil && app.Go.Surface == line.Surface {
			s.skip(stepGetSurf, "go.mod already requires "+surfaceModule+" "+line.Surface)
		} else {
			cmds := [][]string{{"go", "get", surfaceModule + "@" + line.Surface}}
			// Surface's other modules (its preset pack, say) are untagged: they follow Surface to
			// the commit its release tag names.
			if subs := surfaceSubmodules(goMod); len(subs) > 0 {
				sha, err := s.tagCommit(ctx, line.Surface)
				if err != nil {
					s.r.SetStep(s.stepIndex(stepGetSurf), func(st *Step) { st.Status, st.OutputTail = StepFailed, err.Error() })
					return fmt.Errorf("%s: %w", stepGetSurf, err)
				}
				for _, sub := range subs {
					// go get with a bare commit resolves to the parent module, which does not
					// contain the nested one's packages: name the nested module's version.
					v, err := s.moduleVersion(ctx, sub, sha)
					if err != nil {
						s.r.SetStep(s.stepIndex(stepGetSurf), func(st *Step) { st.Status, st.OutputTail = StepFailed, err.Error() })
						return fmt.Errorf("%s: %w", stepGetSurf, err)
					}
					cmds = append(cmds, []string{"go", "get", sub + "@" + v})
				}
			}
			if err := s.run(ctx, stepGetSurf, s.goDir, cmds...); err != nil {
				return err
			}
		}
		if line.Substrate != "" {
			if app.Go != nil && app.Go.Substrate == line.Substrate {
				s.skip(stepGetSubstr, "go.mod already requires "+substrateModule+" "+line.Substrate)
			} else if err := s.run(ctx, stepGetSubstr, s.goDir, []string{"go", "get", substrateModule + "@" + line.Substrate}); err != nil {
				return err
			}
		}
		if len(npmDirs) == 0 {
			s.skip(stepNPM, "no package.json with @hollis-labs/surface-* packages")
		} else {
			cmds := make([][]string, 0, len(npmDirs))
			for _, d := range npmDirs {
				c := []string{"npm", "install", "--ignore-scripts", "--no-audit", "--no-fund"}
				if d != "." {
					c = append(c, "--prefix", d)
				}
				cmds = append(cmds, c)
			}
			if err := s.run(ctx, stepNPM, ".", cmds...); err != nil {
				return err
			}
		}
		if err := s.uiSync(ctx, lockPath, lockMoved, line.Surface); err != nil {
			return err
		}
	}

	manifest, err := filepath.Rel(filepath.FromSlash(s.goDir), filepath.FromSlash(generateManifest(app)))
	if err != nil {
		return err
	}
	gen := []string{"go", "tool", "surface", "generate", "-f", filepath.ToSlash(manifest)}
	if !bytes.Contains(goMod, []byte(surfaceTool)) {
		// No tool directive: run the command from the required module.
		gen = []string{"go", "run", surfaceTool, "generate", "-f", filepath.ToSlash(manifest)}
	}
	if err := s.run(ctx, stepGenerate, s.goDir, gen); err != nil {
		return err
	}
	if err := s.run(ctx, stepTidy, s.goDir, []string{"go", "mod", "tidy"}); err != nil {
		return err
	}
	// Files the repository generates from its dependencies (a catalog of the pinned Surface's
	// modules, say) must follow a version move, or the repository's own up-to-date check fails.
	if !hasGoGenerate(filepath.Join(s.src, s.goDir)) {
		s.skip(stepGoGen, "no //go:generate directives in the repository")
		return nil
	}
	return s.run(ctx, stepGoGen, s.goDir, []string{"go", "generate", "./..."})
}

// hasGoGenerate reports whether any Go file under dir (outside node_modules, vendor and
// dot-directories) has a //go:generate directive.
func hasGoGenerate(dir string) bool {
	found := false
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || found {
			return filepath.SkipDir
		}
		if d.IsDir() {
			if n := d.Name(); p != dir && (n == "node_modules" || n == "vendor" || strings.HasPrefix(n, ".")) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(p, ".go") {
			return nil
		}
		if b, err := os.ReadFile(p); err == nil && (bytes.HasPrefix(b, []byte("//go:generate ")) || bytes.Contains(b, []byte("\n//go:generate "))) {
			found = true
			return filepath.SkipAll
		}
		return nil
	})
	return found
}

// edit makes the file edits: surface.yaml, the package.json pins and the lock's ref. It
// returns what it did, the directories whose packages need installing and the lock.
func (s *sandbox) edit(line Change, hasLine bool) (notes, npmDirs []string, lockPath string, lockMoved bool, err error) {
	app := s.r.App
	var yamlChanges []Change
	for _, c := range s.r.Changes {
		if c.Kind != KindSetLine {
			yamlChanges = append(yamlChanges, c)
		}
	}
	if len(yamlChanges) > 0 {
		p := filepath.Join(s.src, filepath.FromSlash(app.Path))
		raw, err := os.ReadFile(p)
		if err != nil {
			return notes, nil, "", false, fmt.Errorf("%s: %w", app.Path, err)
		}
		out, did, err := editManifest(raw, yamlChanges)
		if err != nil {
			return notes, nil, "", false, fmt.Errorf("%s: %w", app.Path, err)
		}
		if err := os.WriteFile(p, out, 0o644); err != nil { //nolint:gosec // a source file in the sandbox
			return notes, nil, "", false, err
		}
		for _, d := range did {
			notes = append(notes, app.Path+": "+d)
		}
	}
	if !hasLine {
		return notes, nil, "", false, nil
	}

	version := npmVersion(line.Surface)
	files := map[string]bool{}
	for _, p := range app.NPM {
		files[p.File] = true
	}
	if _, err := os.Stat(filepath.Join(s.src, "package.json")); err == nil {
		files["package.json"] = true
	}
	names := make([]string, 0, len(files))
	for f := range files {
		names = append(names, f)
	}
	sort.Strings(names)
	dirs := map[string]bool{}
	for _, f := range names {
		p := filepath.Join(s.src, filepath.FromSlash(f))
		raw, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		out, moved, err := setNPMPins(raw, version)
		if err != nil {
			return notes, nil, "", false, fmt.Errorf("%s: %w", f, err)
		}
		has, _ := inventory.ParsePackageJSON(f, out)
		if len(has) > 0 {
			dirs[path.Dir(f)] = true
		}
		if len(moved) == 0 {
			continue
		}
		if err := os.WriteFile(p, out, 0o644); err != nil { //nolint:gosec // a source file in the sandbox
			return notes, nil, "", false, err
		}
		for _, mv := range moved {
			notes = append(notes, f+": "+mv)
		}
	}
	for d := range dirs {
		npmDirs = append(npmDirs, d)
	}
	sort.Strings(npmDirs)

	if app.Lock != nil && app.Lock.Path != "" {
		lockPath = app.Lock.Path
	} else if _, err := os.Stat(filepath.Join(s.src, "ui.lock.json")); err == nil {
		lockPath = "ui.lock.json"
	}
	if lockPath != "" {
		p := filepath.Join(s.src, filepath.FromSlash(lockPath))
		raw, err := os.ReadFile(p)
		if err != nil {
			return notes, npmDirs, "", false, fmt.Errorf("%s: %w", lockPath, err)
		}
		out, old, err := setLockRef(raw, line.Surface)
		if err != nil {
			return notes, npmDirs, "", false, fmt.Errorf("%s: %w", lockPath, err)
		}
		if old != line.Surface {
			if err := os.WriteFile(p, out, 0o644); err != nil { //nolint:gosec // a source file in the sandbox
				return notes, npmDirs, "", false, err
			}
			lockMoved = true
			notes = append(notes, fmt.Sprintf("%s: ref %s -> %s", lockPath, old, line.Surface))
		}
	}
	if len(notes) == 0 {
		notes = append(notes, "nothing to edit: every file already says what was asked")
	}
	return notes, npmDirs, lockPath, lockMoved, nil
}

// uiSync runs `surface-ui sync` where ui.lock.json is, when the installed surface-ui has it.
func (s *sandbox) uiSync(ctx context.Context, lockPath string, moved bool, ref string) error {
	switch {
	case lockPath == "":
		s.skip(stepUISync, "no ui.lock.json")
		return nil
	case !moved:
		s.skip(stepUISync, lockPath+" is already at "+ref)
		return nil
	}
	dir := path.Dir(lockPath)
	bin := filepath.Join(s.src, filepath.FromSlash(dir), "node_modules", ".bin", "surface-ui")
	if _, err := os.Stat(bin); err != nil {
		s.skip(stepUISync, "@hollis-labs/surface-ui is not installed in "+dir+"; "+lockPath+"'s ref was set to "+ref+" in place")
		return nil
	}
	help := runCmd(ctx, filepath.Join(s.src, dir), s.env, s.timeout, s.r.sec, "npx", "--no-install", "surface-ui", "--help")
	if !hasWord(help.Output, "sync") {
		s.skip(stepUISync, "the installed surface-ui has no sync command; "+lockPath+"'s ref was set to "+ref+" in place")
		return nil
	}
	cmds := [][]string{{"npx", "--no-install", "surface-ui", "sync"}}
	// sync only reinstalls locked items. The page package advertises the items its bundles
	// need (including the gallery); let surface-ui read that metadata and resolve dependencies.
	// Older packages without metadata retain their existing sync behavior.
	page := filepath.Join(s.src, filepath.FromSlash(dir), "node_modules", "@hollis-labs", "surface-page", "package.json")
	raw, err := os.ReadFile(page)
	if err == nil {
		var pkg struct {
			Surface struct {
				RegistryItems string `json:"registryItems"`
			} `json:"surface"`
		}
		err = json.Unmarshal(raw, &pkg)
		if err == nil && pkg.Surface.RegistryItems != "" {
			cmds = append(cmds, []string{"npx", "--no-install", "surface-ui", "add", "--for", "@hollis-labs/surface-page"})
		}
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		err = fmt.Errorf("read installed surface-page registry metadata: %w", err)
		s.r.SetStep(s.stepIndex(stepUISync), func(st *Step) { st.Status, st.OutputTail = StepFailed, s.r.sec.scrub(err.Error()) })
		return err
	}
	return s.run(ctx, stepUISync, dir, cmds...)
}

func hasWord(text, word string) bool {
	for _, f := range strings.FieldsFunc(text, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r == '-' || r == ':')
	}) {
		if f == word {
			return true
		}
	}
	return false
}

// check runs one check and records it.
func (s *sandbox) check(ctx context.Context, name, dir string, argv ...string) bool {
	res := runCmd(ctx, filepath.Join(s.src, dir), s.env, s.timeout, s.r.sec, argv...)
	c := Check{Name: name, Status: StepOK, Detail: strings.Join(argv, " ") + " (" + res.Took.Round(100*time.Millisecond).String() + ")"}
	if res.Err != nil {
		c.Status = StepFailed
		c.Detail = strings.Join(argv, " ") + ": " + res.Err.Error() + "\n" + tail(res.Output, 2<<10, false)
	}
	s.addCheck(c)
	return res.Err == nil
}

func (s *sandbox) addCheck(c Check) {
	c.Detail = s.r.sec.scrub(c.Detail)
	s.r.Update(func(p *Plan) { p.Checks = append(p.Checks, c) })
}

// checks builds, vets and runs the page's gates. Every check runs; none stops the plan.
func (s *sandbox) checks(ctx context.Context) {
	s.check(ctx, "go build", s.goDir, "go", "build", "./...")
	s.check(ctx, "go vet", s.goDir, "go", "vet", "./...")
	// The repository's own tests: what its CI runs first, so Apply does not open a PR that is
	// known to fail (generated files out of date, versions compiled in).
	s.check(ctx, "go test", s.goDir, "go", "test", "-count=1", "./...")

	raw, err := os.ReadFile(filepath.Join(s.src, "package.json"))
	if err != nil {
		s.addCheck(Check{Name: "ui:verify", Status: StepSkipped, Detail: "no package.json at the repository root"})
		s.addCheck(Check{Name: "typecheck", Status: StepSkipped, Detail: "no package.json at the repository root"})
		s.addCheck(Check{Name: "web build", Status: StepSkipped, Detail: "no package.json at the repository root"})
		return
	}
	sc := scripts(raw)
	ci := runCmd(ctx, s.src, s.env, s.timeout, s.r.sec, "npm", "ci", "--ignore-scripts", "--no-audit", "--no-fund")
	if ci.Err != nil {
		detail := "npm ci --ignore-scripts: " + ci.Err.Error() + "\n" + tail(ci.Output, 2<<10, false)
		s.addCheck(Check{Name: "ui:verify", Status: StepFailed, Detail: detail})
		s.addCheck(Check{Name: "typecheck", Status: StepSkipped, Detail: "npm ci failed"})
		s.addCheck(Check{Name: "web build", Status: StepSkipped, Detail: "npm ci failed"})
		return
	}
	if _, ok := sc["ui:verify"]; ok {
		s.check(ctx, "ui:verify", ".", "npm", "run", "ui:verify")
	} else {
		s.addCheck(Check{Name: "ui:verify", Status: StepSkipped, Detail: "package.json has no ui:verify script"})
	}
	if _, ok := sc["typecheck"]; ok {
		s.check(ctx, "typecheck", ".", "npx", "--no-install", "tsc", "--noEmit")
	} else {
		s.addCheck(Check{Name: "typecheck", Status: StepSkipped, Detail: "package.json has no typecheck script"})
	}
	// Typechecking does not bundle the page: run the app's production build, including its
	// prebuild/postbuild hooks, so missing imports and other bundler failures block Apply.
	if _, ok := sc["build"]; ok {
		s.check(ctx, "web build", ".", "npm", "run", "build")
	} else {
		s.addCheck(Check{Name: "web build", Status: StepSkipped, Detail: "package.json has no build script"})
	}
}

// git runs git in the clone and returns its stdout.
func (s *sandbox) git(args ...string) ([]byte, error) {
	bin, err := lookPath("git", s.env)
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(bin, args...) //nolint:gosec // fixed git commands in the sandbox
	cmd.Dir = s.src
	cmd.Env = s.env
	var errb bytes.Buffer
	cmd.Stderr = &errb
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git %s: %w: %s", args[0], err, s.r.sec.scrub(strings.TrimSpace(errb.String())))
	}
	return out, nil
}

// diff stages everything and records the per-file counts, the diff (capped) and the full
// diff for Apply. A diff that carries a token is refused.
func (s *sandbox) diff() error {
	if _, err := os.Stat(filepath.Join(s.src, ".git")); err != nil {
		return nil // never cloned
	}
	if _, err := s.git("add", "-A"); err != nil {
		return err
	}
	full, err := s.git("diff", "--cached", "--binary")
	if err != nil {
		return err
	}
	for _, t := range s.r.sec {
		if t != "" && bytes.Contains(full, []byte(t)) {
			return errors.New("the change would commit a token; it was not kept")
		}
	}
	text, err := s.git("diff", "--cached")
	if err != nil {
		return err
	}
	numstat, err := s.git("diff", "--cached", "--numstat")
	if err != nil {
		return err
	}
	files := parseNumstat(numstat)
	if err := os.WriteFile(s.r.DiffPath(), full, 0o600); err != nil {
		return err
	}
	d, cut := capDiff(text, MaxDiff)
	s.r.Update(func(p *Plan) { p.Files, p.Diff, p.DiffTruncated = files, d, cut })
	return nil
}

func parseNumstat(raw []byte) []FileStat {
	files := []FileStat{}
	sc := bufio.NewScanner(bytes.NewReader(raw))
	for sc.Scan() {
		f := strings.SplitN(sc.Text(), "\t", 3)
		if len(f) != 3 {
			continue
		}
		a, _ := strconv.Atoi(f[0]) // "-" for a binary file
		r, _ := strconv.Atoi(f[1])
		files = append(files, FileStat{Path: f[2], Added: a, Removed: r})
	}
	return files
}

// capDiff cuts d at max bytes, on a line, and says whether it did.
func capDiff(d []byte, max int) (string, bool) {
	if len(d) <= max {
		return string(d), false
	}
	cut := d[:max]
	if i := bytes.LastIndexByte(cut, '\n'); i > 0 {
		cut = cut[:i+1]
	}
	return string(cut), true
}

// cloneRef is what the clone fetches: the default branch's tip, or the cached head commit when
// the branch is not known.
func cloneRef(app inventory.App) string {
	if app.DefaultBranch != "" {
		return app.DefaultBranch
	}
	return app.HeadSHA
}

// surfaceSubmodules are the modules inside the Surface repository, other than Surface itself,
// that go.mod requires (github.com/hollis-labs/surface/scaffolding, say).
func surfaceSubmodules(goMod []byte) []string {
	var out []string
	seen := map[string]bool{}
	for _, line := range strings.Split(string(goMod), "\n") {
		f := strings.Fields(strings.TrimPrefix(strings.TrimSpace(line), "require "))
		if len(f) < 2 || !strings.HasPrefix(f[0], surfaceModule+"/") || seen[f[0]] {
			continue
		}
		seen[f[0]] = true
		out = append(out, f[0])
	}
	return out
}

// tagCommit is the commit Surface's release tag names.
func (s *sandbox) tagCommit(ctx context.Context, tag string) (string, error) {
	url := s.r.m.cfg.GitURL(strings.TrimPrefix(surfaceModule, "github.com/"))
	res := runCmd(ctx, s.src, s.env, s.timeout, s.r.sec, "git", "ls-remote", url, "refs/tags/"+tag, "refs/tags/"+tag+"^{}")
	if res.Err != nil {
		return "", fmt.Errorf("reading Surface's tag %s: %v: %s", tag, res.Err, strings.TrimSpace(res.Output))
	}
	sha := ""
	for _, l := range strings.Split(res.Output, "\n") {
		f := strings.Fields(l)
		if len(f) != 2 {
			continue
		}
		if strings.HasSuffix(f[1], "^{}") || sha == "" {
			sha = f[0] // the peeled commit of an annotated tag wins
		}
	}
	if len(sha) != 40 {
		return "", fmt.Errorf("Surface has no tag %s", tag)
	}
	return sha, nil
}

// moduleVersion is the version Go gives module at commit (a pseudo-version for an untagged one).
func (s *sandbox) moduleVersion(ctx context.Context, module, commit string) (string, error) {
	res := runCmd(ctx, filepath.Join(s.src, s.goDir), s.env, s.timeout, s.r.sec, "go", "list", "-m", "-f", "{{.Version}}", module+"@"+commit)
	v := strings.TrimSpace(res.Output)
	if res.Err != nil || !strings.HasPrefix(v, "v") || strings.ContainsAny(v, " \n") {
		return "", fmt.Errorf("resolving %s at %s: %v: %s", module, commit, res.Err, v)
	}
	return v, nil
}

// Package newapp previews what scaffolding a new Manifold app would produce: the files a
// preset renders (with their contents), what to look out for and the commands that would
// really create it.
//
// It is preview only. Folio renders the preset as a library, from presets compiled into this
// binary (Folio's own and Surface's pack, both at the versions go.mod pins), into a temporary
// directory that is removed before the answer returns. Nothing here creates a repository, a
// remote or anything on GitHub, runs a command, or reads a preset from the host.
package newapp

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"gopkg.in/yaml.v3"

	"github.com/hollis-labs/substrate/folio"
	"github.com/hollis-labs/substrate/folio/service"
)

// The versions this binary is built with, read from its build info at start, so a version move
// in go.mod needs no edit here. The values below are only what a binary without build info
// reports.
var (
	// SurfaceVersion is the Surface release this binary is built on (no leading v). Its preset
	// pack (github.com/hollis-labs/surface/scaffolding at the commit tagged with it) is the one
	// compiled in, so it is also the default surface_version of a new app.
	SurfaceVersion = "0.27.3"
	// SurfacePackVersion is the scaffolding module's version: the commit tagged v<SurfaceVersion>.
	SurfacePackVersion = "v0.0.0-20261130060444-53c45ae08051"
	// FolioVersion is the github.com/hollis-labs/substrate/folio module that renders.
	FolioVersion = "v0.0.0-20261129211305-786189ce2e4c"
	// SubstrateVersion is the Substrate this binary is built with (what Surface requires).
	SubstrateVersion = "v0.1.1-0.20261129211305-786189ce2e4c"
)

func init() {
	bi, ok := debug.ReadBuildInfo()
	if !ok {
		return
	}
	for _, d := range bi.Deps {
		v := d.Version
		if d.Replace != nil {
			v = d.Replace.Version
		}
		if v == "" || v == "(devel)" {
			continue
		}
		switch d.Path {
		case "github.com/hollis-labs/surface":
			SurfaceVersion = strings.TrimPrefix(v, "v")
		case "github.com/hollis-labs/surface/scaffolding":
			SurfacePackVersion = v
		case "github.com/hollis-labs/substrate/folio":
			FolioVersion = v
		case "github.com/hollis-labs/substrate":
			SubstrateVersion = v
		}
	}
}

// Limits.
const (
	// Timeout bounds one preview's render.
	Timeout = 60 * time.Second
	// ContentLimit is how much of a text file a preview carries.
	ContentLimit = 16 << 10
	// parallel is how many previews render at once.
	parallel = 2
)

// Sources of a preset.
const (
	SourceSurface = "surface" // Surface's preset pack
	SourceFolio   = "folio"   // Folio's bundled presets
)

// Layer is the File.Layer of the files Manifold adds to the preset's render.
const Layer = "manifold"

// Input is one input a preset declares.
type Input struct {
	Name        string   `json:"name"`
	Type        string   `json:"type"`
	Required    bool     `json:"required"`
	Default     any      `json:"default,omitempty"`
	Description string   `json:"description,omitempty"`
	Enum        []string `json:"enum,omitempty"`
	Pattern     string   `json:"pattern,omitempty"`
}

// Preset is a preset that can start a Manifold app.
type Preset struct {
	ID          string  `json:"id"`
	Source      string  `json:"source"`
	Version     string  `json:"version"`
	Description string  `json:"description"`
	Inputs      []Input `json:"inputs"`
	// Desk is true for a preset whose app has a Go server, so a surface.yaml: what Manifold
	// lists as an app. A plain web app (surface-app) has neither.
	Desk bool `json:"desk"`
}

// Request is one preview.
type Request struct {
	Preset string         `json:"preset"`
	Source string         `json:"source,omitempty"`
	Inputs map[string]any `json:"inputs,omitempty"`
}

// File is one file of a preview.
type File struct {
	Path string `json:"path"`
	Size int64  `json:"size"`
	Mode string `json:"mode,omitempty"`
	Text bool   `json:"text"`
	// Content is the first ContentLimit bytes of a text file; Truncated says there is more.
	Content   string `json:"content,omitempty"`
	Truncated bool   `json:"truncated,omitempty"`
	// Layer is the preset that wrote the file (surface-ui, agent-dir, surface-desk), "folio"
	// for Folio's .folio.yaml, or "manifold" for what Manifold adds.
	Layer string `json:"layer,omitempty"`
}

// TreeSummary counts a preview's files.
type TreeSummary struct {
	Files int   `json:"files"`
	Bytes int64 `json:"bytes"`
}

// Preview is what a preset would produce.
type Preview struct {
	Preset      string         `json:"preset"`
	Source      string         `json:"source"`
	Version     string         `json:"version"`
	Inputs      map[string]any `json:"inputs"`
	Files       []File         `json:"files"`
	TreeSummary TreeSummary    `json:"tree_summary"`
	Warnings    []string       `json:"warnings"`
	Errors      []string       `json:"errors"`
	NextSteps   []string       `json:"next_steps"`
}

// File returns the file at path.
func (p *Preview) File(path string) (File, bool) {
	for _, f := range p.Files {
		if f.Path == path {
			return f, true
		}
	}
	return File{}, false
}

// InputError is a request the preview cannot render: an unknown preset, a missing required
// input, a value of the wrong type or outside its enum or pattern. Field names it.
type InputError struct {
	Field   string `json:"field"`
	Message string `json:"error"`
}

func (e *InputError) Error() string { return e.Message }

// ErrTimeout is a render that took longer than Timeout.
var ErrTimeout = errors.New("the preview took longer than " + Timeout.String())

// Options configure an Engine.
type Options struct {
	// TempDir is where previews render, each in its own directory removed afterwards. Empty
	// is os.TempDir().
	TempDir string
	// Timeout bounds one render; zero is Timeout.
	Timeout time.Duration
}

// Engine renders previews.
type Engine struct {
	tempDir string
	timeout time.Duration
	catalog fs.FS
	presets []Preset
	sem     chan struct{}
	wg      sync.WaitGroup
}

// New builds an Engine over the compiled-in catalog.
func New(opts Options) (*Engine, error) {
	cat, err := catalog()
	if err != nil {
		return nil, err
	}
	presets, err := listPresets(cat)
	if err != nil {
		return nil, err
	}
	if opts.Timeout <= 0 {
		opts.Timeout = Timeout
	}
	return &Engine{tempDir: opts.TempDir, timeout: opts.Timeout, catalog: cat, presets: presets, sem: make(chan struct{}, parallel)}, nil
}

// Close waits for renders still running (one whose caller gave up) to finish and remove
// their directories.
func (e *Engine) Close() { e.wg.Wait() }

// Presets are the presets that can start a Manifold app.
func (e *Engine) Presets() []Preset {
	out := make([]Preset, len(e.presets))
	copy(out, e.presets)
	return out
}

func (e *Engine) preset(id string) (Preset, bool) {
	for _, p := range e.presets {
		if p.ID == id {
			return p, true
		}
	}
	return Preset{}, false
}

// Preview renders req's preset with its inputs in a temporary directory and returns the tree.
// An *InputError is a bad request; ErrTimeout a render that ran out of time. A render Folio
// refuses for another reason is a Preview with Errors and no files.
func (e *Engine) Preview(ctx context.Context, req Request) (*Preview, error) {
	req.Preset = strings.TrimSpace(req.Preset)
	if req.Preset == "" {
		return nil, &InputError{Field: "preset", Message: "preset is required (GET /newapp/presets lists them)"}
	}
	p, ok := e.preset(req.Preset)
	if !ok {
		return nil, &InputError{Field: "preset", Message: fmt.Sprintf("no preset %q that starts a Manifold app (GET /newapp/presets lists them)", req.Preset)}
	}
	if req.Source != "" && req.Source != p.Source {
		if req.Source != SourceSurface && req.Source != SourceFolio {
			return nil, &InputError{Field: "source", Message: fmt.Sprintf("source %q is not %q or %q", req.Source, SourceSurface, SourceFolio)}
		}
		return nil, &InputError{Field: "source", Message: fmt.Sprintf("preset %q comes from %q, not %q", p.ID, p.Source, req.Source)}
	}
	inputs, warnings, err := resolveInputs(p, req.Inputs)
	if err != nil {
		return nil, err
	}
	if warnings == nil {
		warnings = []string{}
	}

	ctx, cancel := context.WithTimeout(ctx, e.timeout)
	defer cancel()
	select {
	case e.sem <- struct{}{}:
	case <-ctx.Done():
		return nil, timeoutOr(ctx)
	}

	type result struct {
		files []File
		res   service.NewResult
		err   error
	}
	done := make(chan result, 1)
	e.wg.Add(1)
	go func() {
		defer e.wg.Done()
		defer func() { <-e.sem }()
		var r result
		r.files, r.res, r.err = e.render(p, inputs)
		done <- r
	}()
	var r result
	select {
	case r = <-done:
	case <-ctx.Done():
		// Folio's render does not take a context: it finishes on its own and removes its
		// directory then (Close waits for it).
		return nil, timeoutOr(ctx)
	}

	out := &Preview{
		Preset: p.ID, Source: p.Source, Version: p.Version, Inputs: inputs,
		Files: []File{}, Warnings: warnings, Errors: []string{},
	}
	if r.err != nil {
		var se *service.Error
		if !errors.As(r.err, &se) {
			return nil, r.err // the temporary directory, reading the tree: not the preset's
		}
		switch se.Code {
		case service.ErrInputMissing, service.ErrInputInvalid:
			return nil, &InputError{Field: inputField(se.Message), Message: se.Message}
		case service.ErrPresetNotFound, service.ErrPresetInvalid, service.ErrPresetRemoved, service.ErrComputeFailed, service.ErrRenderFailed:
			// What the preset and these inputs render to: the preview's answer.
			out.Errors = append(out.Errors, r.err.Error())
			out.NextSteps = []string{}
			return out, nil
		default:
			return nil, r.err
		}
	}
	out.Files = r.files
	out.Warnings = append(out.Warnings, r.res.Warnings...)
	shape(out, p)
	for _, f := range out.Files {
		out.TreeSummary.Files++
		out.TreeSummary.Bytes += f.Size
	}
	return out, nil
}

func timeoutOr(ctx context.Context) error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return ErrTimeout
	}
	return ctx.Err()
}

// render runs Folio in a new temporary directory, reads the tree and removes the directory.
func (e *Engine) render(p Preset, inputs map[string]any) (_ []File, _ service.NewResult, err error) {
	dir, err := os.MkdirTemp(e.tempDir, "manifold-newapp-")
	if err != nil {
		return nil, service.NewResult{}, err
	}
	defer func() {
		if rmErr := os.RemoveAll(dir); rmErr != nil && err == nil {
			err = rmErr
		}
	}()
	name, _ := inputs["repo_name"].(string)
	if name == "" {
		name = "app"
	}
	target := filepath.Join(dir, name)
	svc := service.New(service.Options{
		BundledFS:    e.catalog,
		FolioVersion: folio.Version,
		// Never the host's ~/.folio: a directory that does not exist, inside this one.
		UserDir: filepath.Join(dir, "no-user-presets"),
	})
	res, err := svc.New(service.NewOptions{PresetID: p.ID, TargetDir: target, Inputs: inputs})
	if err != nil {
		return nil, res, err
	}
	files, err := readTree(target)
	return files, res, err
}

// readTree lists every file under root, sorted by path, with the first ContentLimit bytes of
// each text file and the preset that wrote it (from .folio.yaml).
func readTree(root string) ([]File, error) {
	var files []File
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		f := File{Path: filepath.ToSlash(rel), Size: info.Size(), Mode: fmt.Sprintf("%04o", info.Mode().Perm())}
		if info.Mode().IsRegular() {
			b, err := os.ReadFile(path) //nolint:gosec // a file Folio just rendered into our own temporary directory
			if err != nil {
				return err
			}
			f.Text = isText(b)
			if f.Text {
				f.Content, f.Truncated = capText(b, ContentLimit)
			}
		}
		files = append(files, f)
		return nil
	})
	if err != nil {
		return nil, err
	}
	layers := fileLayers(files)
	for i := range files {
		files[i].Layer = layers[files[i].Path]
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	return files, nil
}

// fileLayers reads which preset wrote each file from the rendered .folio.yaml.
func fileLayers(files []File) map[string]string {
	out := map[string]string{".folio.yaml": "folio"}
	for _, f := range files {
		if f.Path != ".folio.yaml" {
			continue
		}
		var m struct {
			Files map[string]struct {
				Preset string `yaml:"preset"`
			} `yaml:"files"`
		}
		if f.Truncated || yaml.Unmarshal([]byte(f.Content), &m) != nil {
			return out
		}
		for path, r := range m.Files {
			out[path] = r.Preset
		}
	}
	return out
}

func isText(b []byte) bool {
	head := b
	if len(head) > ContentLimit {
		head = head[:ContentLimit]
	}
	if bytes.IndexByte(head, 0) >= 0 {
		return false
	}
	if utf8.Valid(head) {
		return true
	}
	if len(b) <= ContentLimit {
		return false
	}
	// The cut may split the last rune.
	for i := 1; i < utf8.UTFMax && i < len(head); i++ {
		if utf8.Valid(head[:len(head)-i]) {
			return true
		}
	}
	return false
}

// capText is the first limit bytes of b, cut on a rune boundary.
func capText(b []byte, limit int) (string, bool) {
	if len(b) <= limit {
		return string(b), false
	}
	cut := b[:limit]
	for len(cut) > 0 && !utf8.Valid(cut) {
		cut = cut[:len(cut)-1]
	}
	return string(cut), true
}

// resolveInputs checks the inputs against the preset's declarations and fills in defaults, so
// a bad request is a 400 naming its field before anything renders. Folio checks them again.
func resolveInputs(p Preset, given map[string]any) (map[string]any, []string, error) {
	out := map[string]any{}
	declared := map[string]bool{}
	for _, in := range p.Inputs {
		declared[in.Name] = true
		v, ok := given[in.Name]
		if !ok || v == nil {
			if in.Default != nil {
				out[in.Name] = in.Default
				continue
			}
			if in.Required {
				return nil, nil, &InputError{Field: in.Name, Message: fmt.Sprintf("input %q is required: %s", in.Name, in.Description)}
			}
			continue
		}
		cv, err := checkInput(in, v)
		if err != nil {
			return nil, nil, err
		}
		out[in.Name] = cv
	}
	var warnings []string
	var unknown []string
	for k := range given {
		if !declared[k] {
			unknown = append(unknown, k)
		}
	}
	sort.Strings(unknown)
	for _, k := range unknown {
		warnings = append(warnings, fmt.Sprintf("input %q is not declared by preset %q: ignored", k, p.ID))
	}
	return out, warnings, nil
}

func checkInput(in Input, v any) (any, error) {
	bad := func(format string, args ...any) error {
		return &InputError{Field: in.Name, Message: fmt.Sprintf("input %q ", in.Name) + fmt.Sprintf(format, args...)}
	}
	switch in.Type {
	case "string":
		s, ok := v.(string)
		if !ok {
			return nil, bad("must be a string, not %v", v)
		}
		if in.Pattern != "" {
			re, err := regexp.Compile(in.Pattern)
			if err == nil && !re.MatchString(s) {
				return nil, bad("value %q does not match %s", s, in.Pattern)
			}
		}
		return s, nil
	case "enum":
		s, ok := v.(string)
		if !ok {
			return nil, bad("must be one of %s, not %v", strings.Join(in.Enum, ", "), v)
		}
		for _, e := range in.Enum {
			if e == s {
				return s, nil
			}
		}
		return nil, bad("value %q is not one of %s", s, strings.Join(in.Enum, ", "))
	case "bool":
		switch b := v.(type) {
		case bool:
			return b, nil
		case string:
			if pb, err := strconv.ParseBool(b); err == nil {
				return pb, nil
			}
		}
		return nil, bad("must be true or false, not %v", v)
	case "number":
		switch n := v.(type) {
		case float64:
			return n, nil
		case string:
			if f, err := strconv.ParseFloat(n, 64); err == nil {
				return f, nil
			}
		}
		return nil, bad("must be a number, not %v", v)
	default:
		// list[string] and anything newer: Folio checks it.
		return v, nil
	}
}

var inputFieldRe = regexp.MustCompile(`input "([^"]+)"`)

// inputField is the input a Folio input error names.
func inputField(msg string) string {
	if m := inputFieldRe.FindStringSubmatch(msg); m != nil {
		return m[1]
	}
	return "inputs"
}

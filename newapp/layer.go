package newapp

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Maintained presets own manifold.yaml. Legacy desks may own surface.yaml;
// only desks with neither receive the legacy compatibility layer.

// appIDRe is what `surface generate` accepts as an app or module id.
var appIDRe = regexp.MustCompile(`^[a-z][a-z0-9-]{0,39}$`)

var shellSafeRe = regexp.MustCompile(`^[A-Za-z0-9_./=:@+-]+$`)

var substrateRequireRe = regexp.MustCompile(`(?m)^require github\.com/hollis-labs/substrate (\S+)`)

// shape adds Manifold's layer to a rendered preview, with its warnings, errors and next steps.
func shape(out *Preview, p Preset) {
	name, _ := out.Inputs["repo_name"].(string)
	version, _ := out.Inputs["surface_version"].(string)

	expected := SurfaceVersion
	for _, in := range p.Inputs {
		if in.Name == "surface_version" {
			if v, ok := in.Default.(string); ok {
				expected = v
			}
		}
	}
	if version != "" && version != expected {
		out.Warnings = append(out.Warnings, fmt.Sprintf(
			"surface_version %s differs from this preset's compatible default %s; verify the selected SDK supports this preset",
			version, expected))
	}
	if gomod, ok := out.File("go.mod"); ok {
		if m := substrateRequireRe.FindStringSubmatch(gomod.Content); m != nil && version == SurfaceVersion && m[1] != SubstrateVersion {
			out.Warnings = append(out.Warnings, fmt.Sprintf(
				"go.mod pins github.com/hollis-labs/substrate %s, but Surface v%s requires %s: `go mod tidy` (make setup) raises it; pin it exactly with `go get github.com/hollis-labs/substrate@%s`",
				m[1], SurfaceVersion, SubstrateVersion, SubstrateVersion))
		}
	}

	if !p.Desk {
		out.Warnings = append(out.Warnings, fmt.Sprintf(
			"%s is a web app with no Go server: it has no surface.yaml, so Manifold will not list it as an app; manifold-desk makes one that it does", p.ID))
		out.NextSteps = nextSteps(out, p, name, "", false)
		return
	}

	if !appIDRe.MatchString(name) {
		out.Errors = append(out.Errors, fmt.Sprintf(
			"repo_name %q is not an app id `surface generate` accepts (a lowercase letter, then up to 39 lowercase letters, digits or hyphens)", name))
	}
	manifest := "cmd/" + name + "/manifold.yaml"
	if _, ok := out.File(manifest); ok {
		out.NextSteps = nextSteps(out, p, name, manifest, false)
		return
	}
	manifest = "cmd/" + name + "/surface.yaml"
	if _, ok := out.File(manifest); ok {
		// The preset's own: a fresh render is already a Manifold app.
		out.NextSteps = nextSteps(out, p, name, manifest, false)
		return
	}
	title, _ := out.Inputs["title"].(string)
	if title == "" {
		title = defaultTitle(name)
	}
	port, _ := out.Inputs["port"].(string)
	body := fmt.Sprintf(`# %s: a Surface desk app. Everything else in cmd/%s is generated from this file:
#   go tool surface generate -f cmd/%s/surface.yaml
# modules are this repository's modules/<id> (or Surface's), in start order.
app: %s
title: %s
addr: 127.0.0.1:%s
modules:
  - start
`, title, name, name, name, yamlString(title), port)
	out.Files = append(out.Files, File{Path: manifest, Size: int64(len(body)), Mode: "0644", Text: true, Content: body, Layer: Layer})
	sort.Slice(out.Files, func(i, j int) bool { return out.Files[i].Path < out.Files[j].Path })
	out.Warnings = append(out.Warnings, fmt.Sprintf(
		"%s is Manifold's layer, not %s's: the preset renders no surface.yaml, so Manifold adds one for `go tool surface generate` to write the app's wiring from",
		manifest, p.ID))
	out.NextSteps = nextSteps(out, p, name, manifest, true)
}

// surfaceToolRe is go.mod's tool directive for Surface's generator.
var surfaceToolRe = regexp.MustCompile(`(?m)^\s*(tool\s+)?github\.com/hollis-labs/surface/cmd/surface\s*$`)

// nextSteps are the commands a person would run to create the app for real. They are text:
// nothing here runs them. manifest is the app's composition manifest ("" for an app without one);
// layered says it is Manifold's layer, so the person writes it and generates from it.
func nextSteps(out *Preview, p Preset, name, manifest string, layered bool) []string {
	if name == "" {
		name = "app"
	}
	sdk, _ := out.Inputs["surface_version"].(string)
	if sdk == "" {
		sdk = SurfaceVersion
	}
	pack := "manifold-scaffolding"
	keys := make([]string, 0, len(out.Inputs))
	for k := range out.Inputs {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var flags strings.Builder
	for _, k := range keys {
		fmt.Fprintf(&flags, " --input %s", shellQuote(fmt.Sprintf("%s=%v", k, out.Inputs[k])))
	}
	steps := []string{}
	if p.Source == SourceSurface {
		steps = append(steps,
			fmt.Sprintf("git clone --depth 1 --branch scaffolding/%s https://github.com/hollis-labs/manifold.git %s   # exact compiled preset pack", SurfacePackVersion, pack))
	}
	folioCmd := "GOWORK=off go run github.com/hollis-labs/manifold/folio/cmd/folio@" + FolioVersion
	if p.Source == SourceSurface {
		folioCmd += " --preset-pack " + pack + "/scaffolding"
	}
	steps = append(steps,
		fmt.Sprintf("%s new %s %s --non-interactive --yes%s", folioCmd, p.ID, shellQuote(name), flags.String()),
		"cd "+shellQuote(name)+" && git init",
	)
	commit := "git commit -m 'Scaffold with folio " + p.ID + "'"
	switch {
	case manifest == "":
		return append(steps,
			"make setup   # npm install, the registry components (surface-ui add)",
			"make check",
			"git add -A && "+commit,
		)
	case strings.HasSuffix(manifest, "/manifold.yaml"):
		steps = append(steps, "make setup   # isolated Manifold tool, runtime dependencies, selected registry and generation")
	case !layered:
		steps = append(steps,
			"make setup   # npm install, the registry components (surface-ui add), go mod tidy, go tool surface generate -f "+manifest)
	default:
		steps = append(steps,
			fmt.Sprintf("mkdir -p cmd/%s   # then write %s as previewed", name, manifest),
			"make setup   # npm install, the registry components (surface-ui add), go mod tidy",
		)
		if gomod, ok := out.File("go.mod"); ok && !surfaceToolRe.MatchString(gomod.Content) {
			steps = append(steps, fmt.Sprintf("go get -tool github.com/hollis-labs/surface/cmd/surface@v%s", sdk))
		}
		steps = append(steps, "go tool surface generate -f "+manifest)
	}
	return append(steps,
		"git add -A   # make check's generate-check fails on generated files git does not track",
		"make check",
		commit,
	)
}

// defaultTitle is the presets' app_title for an empty title: repo_name with hyphens as spaces,
// each word capitalised.
func defaultTitle(name string) string {
	words := strings.Fields(strings.ReplaceAll(name, "-", " "))
	for i, w := range words {
		words[i] = strings.ToUpper(w[:1]) + w[1:]
	}
	return strings.Join(words, " ")
}

// yamlString quotes s when YAML would read it as something other than that string.
func yamlString(s string) string {
	if s == "" || strings.ContainsAny(s, ":#'\"{}[],&*!|>%@`\\") || strings.TrimSpace(s) != s {
		return fmt.Sprintf("%q", s)
	}
	switch strings.ToLower(s) {
	case "true", "false", "yes", "no", "on", "off", "null", "~":
		return fmt.Sprintf("%q", s)
	}
	if _, err := strconv.ParseFloat(s, 64); err == nil {
		return fmt.Sprintf("%q", s)
	}
	return s
}

// shellQuote quotes s for a POSIX shell when it needs it.
func shellQuote(s string) string {
	if s != "" && shellSafeRe.MatchString(s) {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

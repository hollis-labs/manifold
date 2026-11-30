package newapp

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// What makes a repository a Manifold app is a surface.yaml with an app: key, which
// `go tool surface generate` turns into the app's main and wiring. Surface's surface-desk
// preset (at v0.27.3) renders a desk app with a hand-wired root main.go and no surface.yaml,
// so the preview adds cmd/<app>/surface.yaml as Manifold's own layer: the file this
// repository itself added after it was scaffolded from surface-desk.

// appIDRe is what `surface generate` accepts as an app or module id.
var appIDRe = regexp.MustCompile(`^[a-z][a-z0-9-]{0,39}$`)

var shellSafeRe = regexp.MustCompile(`^[A-Za-z0-9_./=:@+-]+$`)

var substrateRequireRe = regexp.MustCompile(`(?m)^require github\.com/hollis-labs/substrate (\S+)`)

// shape adds Manifold's layer to a rendered preview, with its warnings, errors and next steps.
func shape(out *Preview, p Preset) {
	name, _ := out.Inputs["repo_name"].(string)
	version, _ := out.Inputs["surface_version"].(string)

	if version != "" && version != SurfaceVersion {
		out.Warnings = append(out.Warnings, fmt.Sprintf(
			"surface_version %s is not v%s: this preview renders Surface's preset pack at v%s, and the pack at v%s may render differently",
			version, SurfaceVersion, SurfaceVersion, version))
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
			"%s is a web app with no Go server: it has no surface.yaml, so Manifold will not list it as an app; surface-desk makes one that it does", p.ID))
		out.NextSteps = nextSteps(out, p, name, "")
		return
	}

	if !appIDRe.MatchString(name) {
		out.Errors = append(out.Errors, fmt.Sprintf(
			"repo_name %q is not an app id `surface generate` accepts (a lowercase letter, then up to 39 lowercase letters, digits or hyphens)", name))
	}
	title, _ := out.Inputs["title"].(string)
	if title == "" {
		title = defaultTitle(name)
	}
	port, _ := out.Inputs["port"].(string)
	manifest := "cmd/" + name + "/surface.yaml"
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
		"%s is Manifold's layer, not %s's: once `go tool surface generate` writes cmd/%s (main.go, wiring, webui/), the preset's root main.go and webui/ are left over",
		manifest, p.ID, name))
	out.NextSteps = nextSteps(out, p, name, manifest)
}

// nextSteps are the commands a person would run to create the app for real. They are text:
// nothing here runs them.
func nextSteps(out *Preview, p Preset, name, manifest string) []string {
	if name == "" {
		name = "app"
	}
	pack := "surface-v" + SurfaceVersion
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
			fmt.Sprintf("git clone --depth 1 --branch v%s https://github.com/hollis-labs/surface.git %s   # Surface's preset pack, at the release this preview rendered", SurfaceVersion, pack))
	}
	folioCmd := "go run github.com/hollis-labs/substrate/folio/cmd/folio@" + FolioVersion
	if p.Source == SourceSurface {
		folioCmd += " --preset-pack " + pack + "/scaffolding"
	}
	steps = append(steps,
		fmt.Sprintf("%s new %s %s --non-interactive --yes%s", folioCmd, p.ID, shellQuote(name), flags.String()),
		"cd "+shellQuote(name)+" && git init",
		"make setup   # npm install, the registry components (surface-ui add), go mod tidy",
	)
	commit := "git add -A && git commit -m 'Scaffold with folio " + p.ID + " at Surface v" + SurfaceVersion + "'"
	if manifest == "" {
		return append(steps, "make check", commit)
	}
	steps = append(steps,
		fmt.Sprintf("go get github.com/hollis-labs/substrate@%s   # exactly what Surface v%s requires", SubstrateVersion, SurfaceVersion),
		fmt.Sprintf("go get -tool github.com/hollis-labs/surface/cmd/surface@v%s github.com/hollis-labs/substrate/cmd/substrate@%s", SurfaceVersion, SubstrateVersion),
		fmt.Sprintf("mkdir -p cmd/%s   # then write %s as previewed", name, manifest),
		"go tool surface generate -f "+manifest,
		fmt.Sprintf("rm -r main.go webui   # cmd/%s/main.go and cmd/%s/webui replace them; point src/main.tsx at web/src/generated/%s.ts", name, name, name),
		"make check",
		commit,
	)
	return steps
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

package newapp

import (
	"fmt"
	"sort"
	"strings"
)

// Step is one proposed action, never executed by Preview. Cwd is relative to the
// caller's creation workspace. Argv bypasses shell interpretation; Env contains
// only explicit overrides. Manual actions have no executable argv.
type Step struct {
	Argv          []string          `json:"argv"`
	Cwd           string            `json:"cwd"`
	Env           map[string]string `json:"env,omitempty"`
	Purpose       string            `json:"purpose"`
	Prerequisites []string          `json:"prerequisites"`
	Effects       StepEffects       `json:"effects"`
	Manual        bool              `json:"manual,omitempty"`
}

// StepEffects describe potential effects, including transitive make targets.
// Network may be needed for an uncached dependency even when normally cached.
type StepEffects struct {
	WritesWorkspaceFiles bool `json:"writes_workspace_files"`
	MayAccessNetwork     bool `json:"may_access_network"`
	StartsService        bool `json:"starts_service"`
	CreatesCommit        bool `json:"creates_commit"`
}

// nextSteps constructs legacy text and structured actions together. A legacy
// compound shell line can correspond to multiple actions with explicit cwd.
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
	for key := range out.Inputs {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	var flags strings.Builder
	inputs := []string{}
	for _, key := range keys {
		value := fmt.Sprintf("%s=%v", key, out.Inputs[key])
		fmt.Fprintf(&flags, " --input %s", shellQuote(value))
		inputs = append(inputs, "--input", value)
	}
	text := []string{}
	out.Steps = []Step{}
	add := func(legacy string, steps ...Step) {
		text = append(text, legacy)
		out.Steps = append(out.Steps, steps...)
	}
	command := func(cwd, purpose string, network bool, prerequisites []string, argv ...string) Step {
		return Step{Argv: argv, Cwd: cwd, Purpose: purpose, Prerequisites: prerequisites, Effects: StepEffects{WritesWorkspaceFiles: true, MayAccessNetwork: network}}
	}
	if p.Source == SourceSurface {
		add(fmt.Sprintf("git clone --depth 1 --branch scaffolding/%s https://github.com/hollis-labs/manifold.git %s   # exact compiled preset pack", SurfacePackVersion, pack),
			command(".", "Download the exact published preset pack", true, []string{"git", "Network access; destination " + pack + " must not exist"}, "git", "clone", "--depth", "1", "--branch", "scaffolding/"+SurfacePackVersion, "https://github.com/hollis-labs/manifold.git", pack))
	}
	folioCmd := "GOWORK=off go run github.com/hollis-labs/manifold/folio/cmd/folio@" + FolioVersion
	argv := []string{"go", "run", "github.com/hollis-labs/manifold/folio/cmd/folio@" + FolioVersion}
	prereq := []string{"Go toolchain", "Empty app destination; public module cache or network access"}
	if p.Source == SourceSurface {
		folioCmd += " --preset-pack " + pack + "/scaffolding"
		argv = append(argv, "--preset-pack", pack+"/scaffolding")
		prereq = append(prereq, "Published preset pack cloned to "+pack)
	}
	argv = append(argv, "new", p.ID, name, "--non-interactive", "--yes")
	argv = append(argv, inputs...)
	render := command(".", "Render the app from the selected published Folio and preset", true, prereq, argv...)
	render.Env = map[string]string{"GOWORK": "off"}
	add(fmt.Sprintf("%s new %s %s --non-interactive --yes%s", folioCmd, p.ID, shellQuote(name), flags.String()), render)
	add("cd "+shellQuote(name)+" && git init",
		command(name, "Initialize the app's own repository", false, []string{"git", "Rendered app directory"}, "git", "init"))
	commit := "git commit -m 'Scaffold with folio " + p.ID + "'"
	reviewedCommit := Step{Cwd: name, Manual: true, Purpose: "Commit the reviewed scaffold using the repository's commit policy", Prerequisites: []string{"Commit permitted by the current task and app policy", "Reviewed files and explicit pathspec; valid Git author identity and VCS context"}, Effects: StepEffects{WritesWorkspaceFiles: true, CreatesCommit: true}}
	setup := command(name, "Install dependencies and selected UI; prepare and generate the app", true, []string{"Rendered app", "Go, Node/npm and make", "Public dependency caches or network access; valid Git context"}, "make", "setup")
	check := command(name, "Generate/check, verify UI, typecheck, build and test the app", true, []string{"Completed setup and required tools", "Generated files tracked in the app repository; valid Git context"}, "make", "check")
	if manifest == "" {
		setup.Purpose = "Install the web app's dependencies and selected registry components"
		check.Purpose = "Verify, lint, typecheck and build the web app"
		add("make setup   # npm install, the registry components (surface-ui add)", setup)
		add("make check", check)
		add("git add -A && "+commit,
			command(name, "Stage reviewed scaffold files", false, []string{"Review all app files before staging"}, "git", "add", "-A"), reviewedCommit)
		return text
	}
	switch {
	case strings.HasSuffix(manifest, "/manifold.yaml"):
		add("make setup   # isolated Manifold tool, runtime dependencies, selected registry and generation", setup)
	case !layered:
		add("make setup   # npm install, the registry components (surface-ui add), go mod tidy, go tool surface generate -f "+manifest, setup)
	default:
		add(fmt.Sprintf("mkdir -p cmd/%s   # then write %s as previewed", name, manifest),
			command(name, "Create the app's manifest directory", false, []string{"Rendered app directory"}, "mkdir", "-p", "cmd/"+name),
			Step{Cwd: name, Manual: true, Purpose: "Write " + manifest + " exactly as previewed", Prerequisites: []string{"Review the previewed manifest"}, Effects: StepEffects{WritesWorkspaceFiles: true}})
		add("make setup   # npm install, the registry components (surface-ui add), go mod tidy", setup)
		if gomod, ok := out.File("go.mod"); ok && !surfaceToolRe.MatchString(gomod.Content) {
			add(fmt.Sprintf("go get -tool github.com/hollis-labs/surface/cmd/surface@v%s", sdk),
				command(name, "Add the selected legacy SDK generator tool", true, []string{"Go toolchain", "Review the app's selected SDK pin"}, "go", "get", "-tool", "github.com/hollis-labs/surface/cmd/surface@v"+sdk))
		}
		generate := command(name, "Generate legacy app wiring from its manifest", true, []string{"Selected Surface generator installed", "App dependencies available"}, "go", "tool", "surface", "generate", "-f", manifest)
		generate.Env = map[string]string{"GOWORK": "off"}
		add("go tool surface generate -f "+manifest, generate)
	}
	add("git add -A   # make check's generate-check fails on generated files git does not track",
		command(name, "Stage reviewed generated files", false, []string{"Review generated changes"}, "git", "add", "-A"))
	add("make check", check)
	add(commit, reviewedCommit)
	return text
}

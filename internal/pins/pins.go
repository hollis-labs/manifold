// Package pins mirrors the BOM from the repository's exact Substrate requirement.
// Substrate owns the BOM schema and rendering; Manifold only selects consumers.
package pins

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/hollis-labs/substrate/bom"
	"golang.org/x/mod/modfile"
	"golang.org/x/mod/module"
)

const substrateModule = "github.com/hollis-labs/substrate"

// Version reads the explicit requirement, without applying MVS or local replacements.
func Version(root string) (string, error) {
	path := filepath.Join(root, "go.mod")
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	f, err := modfile.Parse(path, data, nil)
	if err != nil {
		return "", err
	}
	for _, r := range f.Replace {
		if r.Old.Path == substrateModule {
			return "", fmt.Errorf("Substrate has a replace directive; pins require a published version")
		}
	}
	for _, r := range f.Require {
		if r.Mod.Path == substrateModule {
			if err := module.Check(r.Mod.Path, r.Mod.Version); err != nil {
				return "", err
			}
			return r.Mod.Version, nil
		}
	}
	return "", fmt.Errorf("%s has no Substrate requirement", path)
}

// Load downloads the selected module and delegates parsing and validation to bom.
func Load(ctx context.Context, root string) (*bom.BOM, string, error) {
	return load(ctx, root, download)
}

type downloadFunc func(context.Context, string, string) (string, error)

func load(ctx context.Context, root string, fetch downloadFunc) (*bom.BOM, string, error) {
	version, err := Version(root)
	if err != nil {
		return nil, "", err
	}
	dir, err := fetch(ctx, root, version)
	if err != nil {
		return nil, "", err
	}
	b, err := bom.Load(filepath.Join(dir, "bom", "bom.yaml"))
	return b, version, err
}

func download(ctx context.Context, root, version string) (string, error) {
	cmd := exec.CommandContext(ctx, "go", "mod", "download", "-json", substrateModule+"@"+version)
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "GOWORK=off")
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("download Substrate %s: %w", version, err)
	}
	var m struct{ Path, Version, Dir string }
	if err := json.Unmarshal(out, &m); err != nil {
		return "", err
	}
	if m.Path != substrateModule || m.Version != version || m.Dir == "" {
		return "", fmt.Errorf("download did not resolve Substrate %s", version)
	}
	return m.Dir, nil
}

// Targets covers the generated Folio mirror and the executable destination CI.
// Preset/template consumers of the mirror retain Folio's own drift check.
func Targets(root string) bom.Targets {
	return bom.Targets{
		Folio: bom.FolioFile(filepath.Join(root, "folio")),
		Workflows: []string{
			filepath.Join(root, ".github", "workflows", "folio-checks.yml"),
			filepath.Join(root, ".github", "workflows", "scaffolding-checks.yml"),
			filepath.Join(root, "scaffolding", "presets", "manifold-desk", "files", ".github", "workflows", "ci.yml.tmpl"),
		},
	}
}

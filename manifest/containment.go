package manifest

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// SourcePath resolves an existing path inside a selected source, including local replacements.
// A symlink for the source root is allowed; descendants must stay inside that real root.
func SourcePath(root, relative string) (string, error) {
	if !filepath.IsLocal(relative) {
		return "", fmt.Errorf("source path %q is not relative to its source", relative)
	}
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", err
	}
	realRoot, err = filepath.Abs(realRoot)
	if err != nil {
		return "", err
	}
	target, err := filepath.EvalSymlinks(filepath.Join(realRoot, relative))
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(realRoot, target)
	if err != nil || !filepath.IsLocal(rel) {
		return "", fmt.Errorf("source path %q escapes its selected source through a symlink", relative)
	}
	return target, nil
}

// CollectionModuleDir validates the selected package and its advertised web entry. Catalog
// entries not selected by the app need not exist in a partial source fixture.
func CollectionModuleDir(root, id, web string) (string, error) {
	dir, err := SourcePath(root, filepath.Join("modules", id))
	if err != nil {
		return "", err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", err
	}
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".go") {
			if _, err := SourcePath(root, filepath.Join("modules", id, e.Name())); err != nil {
				return "", err
			}
		}
	}
	if web != "" {
		if _, err := SourcePath(root, filepath.FromSlash(web)); err != nil {
			return "", err
		}
	}
	return dir, nil
}

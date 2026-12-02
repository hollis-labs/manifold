package manifest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCollectionContainment(t *testing.T) {
	for _, escape := range []string{"catalog", "module", "web", "go file"} {
		t.Run(escape, func(t *testing.T) {
			root, outside := t.TempDir(), t.TempDir()
			tree := SharedTree{Module: "example.com/collection", WebPrefix: "@collection/", Catalog: "collection.json"}
			catalog := `{"modules":[{"id":"notes","package":"example.com/collection/modules/notes","web":"modules/notes/web/index.tsx"}]}`
			putSourceFile(t, root, "collection.json", catalog)
			putSourceFile(t, root, "modules/notes/notes.go", "package notes\n")
			putSourceFile(t, root, "modules/notes/web/index.tsx", "export default {}\n")
			putSourceFile(t, outside, "collection.json", catalog)
			putSourceFile(t, outside, "notes.go", "package notes\n")
			putSourceFile(t, outside, "web/index.tsx", "export default {}\n")
			var link, target string
			switch escape {
			case "catalog":
				link, target = "collection.json", filepath.Join(outside, "collection.json")
			case "module":
				link, target = "modules/notes", outside
			case "web":
				link, target = "modules/notes/web", filepath.Join(outside, "web")
			case "go file":
				link, target = "modules/notes/notes.go", filepath.Join(outside, "notes.go")
			}
			p := filepath.Join(root, link)
			if err := os.RemoveAll(p); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(target, p); err != nil {
				t.Fatal(err)
			}
			source := &SharedSource{Tree: tree, Dir: func(string, string) (string, error) { return root, nil }}
			if _, _, err := source.Lookup("notes"); err == nil || !strings.Contains(err.Error(), "escapes") {
				t.Fatalf("escape accepted: %v", err)
			}
		})
	}
}

func TestSourceRootSymlinkAndInternalLinks(t *testing.T) {
	root := t.TempDir()
	putSourceFile(t, root, "real/entry.tsx", "export default {}\n")
	if err := os.Symlink("real", filepath.Join(root, "alias")); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "source")
	if err := os.Symlink(root, link); err != nil {
		t.Fatal(err)
	}
	path, err := SourcePath(link, "alias/entry.tsx")
	if err != nil || path != filepath.Join(root, "real/entry.tsx") {
		t.Fatalf("valid source link: %s %v", path, err)
	}
}

func TestPageRegistryMetadataContainment(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	dir := filepath.Join(root, "node_modules/@hollis-labs/surface-page")
	putSourceFile(t, dir, "package.json", `{"surface":{"registryItems":"items.json"}}`)
	putSourceFile(t, outside, "items.json", `["button"]`)
	if err := os.Symlink(filepath.Join(outside, "items.json"), filepath.Join(dir, "items.json")); err != nil {
		t.Fatal(err)
	}
	if _, err := (SourceDeclaration{}).RequiredRegistryItems(root); err == nil || !strings.Contains(err.Error(), "escapes") {
		t.Fatalf("metadata escape accepted: %v", err)
	}
}

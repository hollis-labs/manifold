package inventory

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeTokens writes one token file per org the way the minter does: a temporary file
// renamed into place.
func writeTokens(t *testing.T, dir string, tokens map[string]string) {
	t.Helper()
	for org, tok := range tokens {
		tmp := filepath.Join(dir, "."+org+".tmp")
		if err := os.WriteFile(tmp, []byte(tok+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(tmp, filepath.Join(dir, org)); err != nil {
			t.Fatal(err)
		}
	}
}

// fakeGH puts a `gh` on PATH that prints a sentinel token and leaves a marker when run, and
// sets GITHUB_TOKEN to another sentinel. It returns the marker's path.
func fakeGH(t *testing.T) string {
	t.Helper()
	bin := t.TempDir()
	marker := filepath.Join(t.TempDir(), "gh-was-run")
	script := "#!/bin/sh\n: > \"$MANIFOLD_TEST_GH_MARKER\"\necho sentinel-gh-token\n"
	if err := os.WriteFile(filepath.Join(bin, "gh"), []byte(script), 0o755); err != nil { //nolint:gosec // a test script
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	t.Setenv("MANIFOLD_TEST_GH_MARKER", marker)
	return marker
}

// authOf is the Authorization each request to a URL containing part carried.
func (f *fakeWeb) authOf(part string) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, a := range f.auths {
		if strings.Contains(a, part) {
			out = append(out, a)
		}
	}
	return out
}

func dirConfig(t *testing.T, f *fakeWeb, dir string) Config {
	cfg := testConfig(t, f)
	cfg.TokenDir = dir
	cfg.Token = nil // the default (GITHUB_TOKEN, then gh) would be used if anything fell back
	return cfg
}

func TestTokenDirPerOrg(t *testing.T) {
	f := newFakeWeb(t)
	dir := t.TempDir()
	writeTokens(t, dir, map[string]string{"acme": "tok-acme-1", "hollis-labs": "tok-hl-1"})
	inv, err := Build(context.Background(), dirConfig(t, f, dir))
	if err != nil {
		t.Fatal(err)
	}
	if len(inv.Apps) != 2 || len(inv.Errors) != 0 {
		t.Fatalf("apps %d errors %v", len(inv.Apps), inv.Errors)
	}
	for _, c := range []struct{ part, want string }{
		{"/orgs/acme/", "Bearer tok-acme-1"},
		{"/repos/acme/", "Bearer tok-acme-1"},
		{"/orgs/hollis-labs/", "Bearer tok-hl-1"},
		{"/repos/hollis-labs/", "Bearer tok-hl-1"},
	} {
		got := f.authOf(c.part)
		if len(got) == 0 {
			t.Errorf("no request to %s", c.part)
		}
		for _, a := range got {
			if !strings.HasSuffix(a, " "+c.want) {
				t.Errorf("%s: %q, want %q", c.part, a, c.want)
			}
		}
	}
	// The second page of acme's list (a Link URL) still carries acme's token.
	if got := f.authOf("/orgs/acme/repos?type=all&per_page=100&page=2"); len(got) != 1 || !strings.HasSuffix(got[0], "tok-acme-1") {
		t.Errorf("page 2: %v", got)
	}
	// Nothing but GitHub gets a token.
	for _, part := range []string{proxy, npmReg, "127.0.0.1"} {
		for _, a := range f.authOf(part) {
			if strings.Contains(a, "Bearer") {
				t.Errorf("a token went to %s", a)
			}
		}
	}
}

func TestTokenDirReadAgainOnRefresh(t *testing.T) {
	f := newFakeWeb(t)
	dir := t.TempDir()
	writeTokens(t, dir, map[string]string{"acme": "tok-acme-1", "hollis-labs": "tok-hl-1"})
	s := NewService(dirConfig(t, f, dir))
	if _, err := s.Get(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	// The minter replaces the files.
	writeTokens(t, dir, map[string]string{"acme": "tok-acme-2", "hollis-labs": "tok-hl-2"})
	f.mu.Lock()
	f.auths = nil
	f.mu.Unlock()
	if _, err := s.Get(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	if n := len(f.authOf("/orgs/")); n != 0 {
		t.Fatalf("a cached inventory made %d calls", n)
	}
	if _, err := s.Get(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	for _, a := range append(f.authOf("/acme/"), f.authOf("/hollis-labs/")...) {
		if strings.HasSuffix(a, "tok-acme-1") || strings.HasSuffix(a, "tok-hl-1") {
			t.Errorf("an old token was used after the file changed: %s", a)
		}
	}
	if got := f.authOf("/orgs/acme/repos?type=all&per_page=100 "); len(got) != 1 || !strings.HasSuffix(got[0], "Bearer tok-acme-2") {
		t.Errorf("refresh: %v", got)
	}
}

func TestTokenDirNoFallback(t *testing.T) {
	marker := fakeGH(t)
	t.Setenv("GITHUB_TOKEN", "sentinel-env-token")
	f := newFakeWeb(t)
	dir := t.TempDir()
	writeTokens(t, dir, map[string]string{"acme": "tok-acme-1"}) // no file for hollis-labs
	inv, err := Build(context.Background(), dirConfig(t, f, dir))
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range f.authOf("") {
		if strings.Contains(a, "sentinel") {
			t.Errorf("a fallback token was sent: %s", a)
		}
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("gh was run although the token directory is set")
	}
	if got := append(f.authOf(gh+"/orgs/hollis-labs"), f.authOf(gh+"/repos/hollis-labs")...); len(got) != 0 {
		t.Errorf("hollis-labs has no token file but was called: %v", got)
	}
	if len(inv.Errors) != 1 || !strings.Contains(inv.Errors[0], "github token for hollis-labs") ||
		!strings.Contains(inv.Errors[0], "does not exist") || !strings.Contains(inv.Errors[0], "no fallback") {
		t.Errorf("errors: %v", inv.Errors)
	}
	if _, ok := inv.Find("desk"); !ok {
		t.Error("acme's app is missing: one org's failure must not stop the others")
	}
	if _, ok := inv.Find("hollis-labs/surface"); ok {
		t.Error("hollis-labs was read without a token")
	}

	// An empty or unreadable file fails closed too; with no org left the build is an error.
	writeTokens(t, dir, map[string]string{"acme": "   "})
	if err := os.Mkdir(filepath.Join(dir, "hollis-labs"), 0o700); err != nil { // a directory, not a file
		t.Fatal(err)
	}
	f2 := newFakeWeb(t)
	f2.lenient = true
	_, err = Build(context.Background(), dirConfig(t, f2, dir))
	if err == nil || !strings.Contains(err.Error(), "acme") || !strings.Contains(err.Error(), "is empty") ||
		!strings.Contains(err.Error(), "hollis-labs") {
		t.Errorf("no usable token: %v", err)
	}
	if got := f2.authOf("api.github.test"); len(got) != 0 {
		t.Errorf("GitHub was called with no token at all: %v", got)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("gh was run")
	}
}

// Without the directory, GITHUB_TOKEN and then gh are used: this also shows the fakes above
// would have been noticed if they had been used.
func TestDevelopmentTokenFallback(t *testing.T) {
	marker := fakeGH(t)
	t.Setenv("GITHUB_TOKEN", "sentinel-env-token")
	f := newFakeWeb(t)
	cfg := dirConfig(t, f, "")
	if _, err := Build(context.Background(), cfg); err != nil {
		t.Fatal(err)
	}
	if got := f.authOf("/orgs/acme/"); len(got) == 0 || !strings.HasSuffix(got[0], "Bearer sentinel-env-token") {
		t.Errorf("GITHUB_TOKEN was not used: %v", got)
	}
	t.Setenv("GITHUB_TOKEN", "")
	f2 := newFakeWeb(t)
	if _, err := Build(context.Background(), dirConfig(t, f2, "")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Error("gh was not run without GITHUB_TOKEN")
	}
	if got := f2.authOf("/orgs/acme/"); len(got) == 0 || !strings.HasSuffix(got[0], "Bearer sentinel-gh-token") {
		t.Errorf("gh's token was not used: %v", got)
	}
}

func TestDefaultTokenDirFromEnv(t *testing.T) {
	t.Setenv(TokenDirEnv, "/run/example-tokens")
	if got := (Config{}).withDefaults().TokenDir; got != "/run/example-tokens" {
		t.Errorf("TokenDir %q", got)
	}
}

func TestNoTokenInErrors(t *testing.T) {
	f := newFakeWeb(t)
	dir := t.TempDir()
	writeTokens(t, dir, map[string]string{"acme": "tok-acme-secret", "hollis-labs": "first-half second-half"})
	// GitHub (or anything in between) echoes the credential back.
	f.add(gh+"/repos/acme/desk/git/trees/"+deskSHA+"?recursive=1", fakeResp{status: 401, body: `{"message":"Bad credentials: tok-acme-secret"}`})
	f.lenient = true
	inv, err := Build(context.Background(), dirConfig(t, f, dir))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(inv)
	for _, secret := range []string{"tok-acme-secret", "first-half", "second-half"} {
		if strings.Contains(string(b), secret) {
			t.Errorf("%q is in the inventory", secret)
		}
	}
	var sawRedacted, sawMalformed bool
	for _, r := range inv.Repos {
		sawRedacted = sawRedacted || strings.Contains(r.Error, "[redacted]")
	}
	for _, e := range inv.Errors {
		sawMalformed = sawMalformed || strings.Contains(e, "content not shown")
	}
	if !sawRedacted || !sawMalformed {
		t.Errorf("redacted %v, malformed %v: repos %+v errors %v", sawRedacted, sawMalformed, inv.Repos, inv.Errors)
	}

	// A build that fails outright says why without the token either.
	f2 := &fakeWeb{t: t, routes: map[string]fakeResp{
		gh + "/orgs/acme/repos?type=all&per_page=100": {status: 401, body: `{"message":"Bad credentials: tok-acme-secret"}`},
	}, lenient: true}
	cfg := dirConfig(t, f2, dir)
	cfg.Orgs = []string{"acme"}
	cfg.InstancesFile = "-"
	_, err = Build(context.Background(), cfg)
	if err == nil || strings.Contains(err.Error(), "tok-acme-secret") || !strings.Contains(err.Error(), "[redacted]") {
		t.Errorf("build error: %v", err)
	}
}

func TestReadOrgTokenRejectsPaths(t *testing.T) {
	dir := t.TempDir()
	for _, org := range []string{"../etc", "a/b", "", ".hidden"} {
		if _, err := readOrgToken(dir, org); err == nil {
			t.Errorf("%q was read", org)
		}
	}
}

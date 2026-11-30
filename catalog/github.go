package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"github.com/hollis-labs/manifold/inventory"
)

// maxBody bounds what is read from any one response.
const maxBody = 8 << 20

var (
	orgNameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,38}$`)
	tokenRe   = regexp.MustCompile(`^[\x21-\x7e]+$`)
)

// tokens are one build's GitHub tokens, one per org, read from the token directory the
// inventory uses ($MANIFOLD_GITHUB_TOKEN_DIR/<org>) when that is set: an org without a
// usable file fails closed and its calls are not made. With no directory the calls go
// unauthenticated (the preset repositories are public). No other credential is used. A
// token is read once per build and dropped with it.
type tokens struct {
	dir  string
	mu   sync.Mutex
	got  map[string]string
	errs map[string]error
}

func newTokens(dir string) *tokens {
	return &tokens{dir: dir, got: map[string]string{}, errs: map[string]error{}}
}

func (t *tokens) token(org string) (string, error) {
	if t.dir == "" {
		return "", nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if v, ok := t.got[org]; ok {
		return v, nil
	}
	if err, ok := t.errs[org]; ok {
		return "", err
	}
	v, err := readOrgToken(t.dir, org)
	if err != nil {
		t.errs[org] = err
		return "", err
	}
	t.got[org] = v
	return v, nil
}

// secrets are the tokens in use, to scrub from error text.
func (t *tokens) secrets() []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make([]string, 0, len(t.got))
	for _, v := range t.got {
		out = append(out, v)
	}
	return out
}

func readOrgToken(dir, org string) (string, error) {
	fail := func(why string) error {
		return fmt.Errorf("github token for %s: %s (%s is set, so there is no fallback)", org, why, inventory.TokenDirEnv)
	}
	if !orgNameRe.MatchString(org) {
		return "", fail("not an org name")
	}
	p := filepath.Join(dir, org)
	raw, err := os.ReadFile(p) //nolint:gosec // the operator's token directory; org is checked above
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "", fail(p + " does not exist")
	case errors.Is(err, fs.ErrPermission):
		return "", fail(p + " is not readable")
	case err != nil:
		return "", fail(p + " could not be read")
	}
	v := strings.TrimSpace(string(raw))
	if v == "" {
		return "", fail(p + " is empty")
	}
	if !tokenRe.MatchString(v) {
		return "", fail(p + " does not hold a single token (content not shown)")
	}
	return v, nil
}

func scrub(s string, secrets []string) string {
	for _, v := range secrets {
		if v != "" {
			s = strings.ReplaceAll(s, v, "[redacted]")
		}
	}
	return s
}

// github makes the catalog's read-only GitHub calls. Every request is a GET.
type github struct {
	http *http.Client
	api  string
	auth *tokens
}

// errNotFound is a 404.
var errNotFound = errors.New("not found")

func (g *github) get(ctx context.Context, repo, path, accept string) ([]byte, error) {
	org, _, _ := strings.Cut(repo, "/")
	token, err := g.auth.token(org)
	if err != nil {
		return nil, err
	}
	u := g.api + "/repos/" + repo + path
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "manifold-catalog")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("Accept", accept)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := g.http.Do(req)
	if err != nil {
		return nil, errors.New(scrub(err.Error(), g.auth.secrets()))
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusNotFound {
		return nil, fmt.Errorf("GET %s: %w", u, errNotFound)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		msg := strings.TrimSpace(string(body))
		var m struct {
			Message string `json:"message"`
		}
		if json.Unmarshal(body, &m) == nil && m.Message != "" {
			msg = m.Message
		}
		if len(msg) > 200 {
			msg = msg[:200]
		}
		return nil, fmt.Errorf("GET %s: %d %s", u, resp.StatusCode, scrub(msg, g.auth.secrets()))
	}
	return body, nil
}

// commit is the full SHA of ref (a branch, a tag or a short SHA).
func (g *github) commit(ctx context.Context, repo, ref string) (string, error) {
	body, err := g.get(ctx, repo, "/commits/"+url.PathEscape(ref), "application/vnd.github.sha")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(body)), nil
}

// dirs are the names of the directories in dir at ref.
func (g *github) dirs(ctx context.Context, repo, dir, ref string) ([]string, error) {
	body, err := g.get(ctx, repo, "/contents/"+escapePath(dir)+"?ref="+url.QueryEscape(ref), "application/vnd.github+json")
	if err != nil {
		return nil, err
	}
	var entries []struct {
		Name string `json:"name"`
		Type string `json:"type"`
	}
	if err := json.Unmarshal(body, &entries); err != nil {
		return nil, fmt.Errorf("%s/%s at %s: %w", repo, dir, ref, err)
	}
	var out []string
	for _, e := range entries {
		if e.Type == "dir" {
			out = append(out, e.Name)
		}
	}
	return out, nil
}

// file is a file's bytes at ref.
func (g *github) file(ctx context.Context, repo, path, ref string) ([]byte, error) {
	return g.get(ctx, repo, "/contents/"+escapePath(path)+"?ref="+url.QueryEscape(ref), "application/vnd.github.raw+json")
}

func escapePath(p string) string {
	parts := strings.Split(p, "/")
	for i, s := range parts {
		parts[i] = url.PathEscape(s)
	}
	return strings.Join(parts, "/")
}

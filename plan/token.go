package plan

import (
	"encoding/base64"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/hollis-labs/manifold/inventory"
)

// WriteTokenDirEnv names the directory of per-org tokens that may push and open pull
// requests: the token for org X is the trimmed content of $MANIFOLD_GITHUB_WRITE_TOKEN_DIR/X.
const WriteTokenDirEnv = "MANIFOLD_GITHUB_WRITE_TOKEN_DIR"

// ApplyReposEnv is the comma-separated list of repositories (owner/name) Apply may open a
// pull request on. Default: DefaultApplyRepos.
const ApplyReposEnv = "MANIFOLD_APPLY_REPOS"

// AuthorEnv is the author of Apply's commits, as "Name <email>". Default: DefaultAuthor.
const AuthorEnv = "MANIFOLD_GIT_AUTHOR"

// DefaultApplyRepos is the allowlist when ApplyReposEnv is unset: until Manifold itself is
// fully working, no other app is changed.
var DefaultApplyRepos = []string{"hollis-labs/manifold"}

// DefaultAuthor is Apply's commit author when AuthorEnv is unset.
const DefaultAuthor = "Manifold <manifold@users.noreply.github.com>"

var (
	orgNameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,38}$`)
	tokenRe   = regexp.MustCompile(`^[\x21-\x7e]+$`)
)

var errNoToken = errors.New("no GitHub token")

// readToken reads the token for org from dir, as inventory reads its token directory: the
// trimmed file content, failing closed. The error names the file and the reason, never the
// content. (inventory's reader is not exported; this is the same rule.)
func readToken(dir, env, org string) (string, error) {
	fail := func(why string) error {
		return fmt.Errorf("github token for %s: %w: %s", org, errNoToken, why)
	}
	if dir == "" {
		return "", fail(env + " is not set")
	}
	if !orgNameRe.MatchString(org) {
		return "", fail("not an org name")
	}
	p := filepath.Join(dir, org)
	raw, err := os.ReadFile(p) //nolint:gosec // the operator's token directory; org is checked above
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "", fail(env + "/" + org + " does not exist")
	case errors.Is(err, fs.ErrPermission):
		return "", fail(env + "/" + org + " is not readable")
	case err != nil:
		return "", fail(env + "/" + org + " could not be read")
	}
	t := strings.TrimSpace(string(raw))
	if t == "" {
		return "", fail(env + "/" + org + " is empty")
	}
	if !tokenRe.MatchString(t) {
		return "", fail(env + "/" + org + " does not hold a single token (content not shown)")
	}
	return t, nil
}

// readTokens reads the read token of every org that has one in dir.
func readTokens(dir string, orgs []string) map[string]string {
	out := map[string]string{}
	if dir == "" {
		return out
	}
	for _, org := range orgs {
		if t, err := readToken(dir, inventory.TokenDirEnv, org); err == nil {
			out[org] = t
		}
	}
	return out
}

// basicAuth is the Authorization header value git sends for a GitHub token.
func basicAuth(token string) string {
	return "Basic " + base64.StdEncoding.EncodeToString([]byte("x-access-token:"+token))
}

// secrets are the strings no output may carry: each token and the header made of it.
type secrets []string

func (s *secrets) add(token string) {
	if token == "" {
		return
	}
	*s = append(*s, token, strings.TrimPrefix(basicAuth(token), "Basic "))
}

// scrub replaces every secret in text.
func (s secrets) scrub(text string) string {
	for _, t := range s {
		if t != "" {
			text = strings.ReplaceAll(text, t, "[redacted]")
		}
	}
	return text
}

// owner is the org of owner/name.
func owner(repo string) string {
	o, _, _ := strings.Cut(repo, "/")
	return o
}

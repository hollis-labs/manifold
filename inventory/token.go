package inventory

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// TokenDirEnv names a directory holding one GitHub token per org: the token for org X is the
// trimmed content of $MANIFOLD_GITHUB_TOKEN_DIR/X. It is how the service runs: the files are
// short-lived, read-only installation tokens replaced (renamed into place) by a minter.
//
// When it is set, nothing else is used: no GITHUB_TOKEN, no `gh auth token`. An org whose
// file is missing, unreadable or empty fails closed: its calls are not made, and the
// inventory says why. Without it, GITHUB_TOKEN, then `gh auth token`, is used for every org
// (local development).
const TokenDirEnv = "MANIFOLD_GITHUB_TOKEN_DIR"

var (
	orgNameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,38}$`)
	// A token is one header value: printable ASCII, no spaces.
	tokenRe = regexp.MustCompile(`^[\x21-\x7e]+$`)
)

// orgAuth is the GitHub token for each org for one build. Tokens are read when a build
// starts and dropped when it ends, so a token is never kept past one build (well inside the
// files' 30-minute rotation and the 5-minute limit).
type orgAuth struct {
	// dirMode is true when the tokens come from a token directory: an org without a token
	// fails closed rather than calling GitHub unauthenticated.
	dirMode bool
	tokens  map[string]string
	errs    map[string]error
	// shared is the one token of development mode, for every org ("" is unauthenticated).
	shared string
}

// errNoToken is an org with no usable token in directory mode.
var errNoToken = errors.New("no GitHub token")

// token is the Authorization token for org, or an error that stops the call.
func (a *orgAuth) token(org string) (string, error) {
	if a == nil {
		return "", nil
	}
	if !a.dirMode {
		return a.shared, nil
	}
	if t, ok := a.tokens[org]; ok {
		return t, nil
	}
	if err, ok := a.errs[org]; ok {
		return "", err
	}
	return "", fmt.Errorf("github token for %s: %w: not one of the orgs read from %s", org, errNoToken, TokenDirEnv)
}

// secrets are every token in use, to scrub from error text.
func (a *orgAuth) secrets() []string {
	if a == nil {
		return nil
	}
	var out []string
	if a.shared != "" {
		out = append(out, a.shared)
	}
	for _, t := range a.tokens {
		out = append(out, t)
	}
	return out
}

// readTokenDir reads one token per org from dir. Each org's failure is its own; the error
// text names the file and the reason, never its content.
func readTokenDir(dir string, orgs []string) *orgAuth {
	a := &orgAuth{dirMode: true, tokens: map[string]string{}, errs: map[string]error{}}
	for _, org := range orgs {
		if t, err := readOrgToken(dir, org); err != nil {
			a.errs[org] = err
		} else {
			a.tokens[org] = t
		}
	}
	return a
}

func readOrgToken(dir, org string) (string, error) {
	fail := func(why string) error {
		return fmt.Errorf("github token for %s: %w: %s (%s is set, so there is no fallback)", org, errNoToken, why, TokenDirEnv)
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
		var pe *fs.PathError
		if errors.As(err, &pe) {
			return "", fail(p + ": " + pe.Err.Error())
		}
		return "", fail(p + " could not be read")
	}
	t := strings.TrimSpace(string(raw))
	if t == "" {
		return "", fail(p + " is empty")
	}
	if !tokenRe.MatchString(t) {
		return "", fail(p + " does not hold a single token (content not shown)")
	}
	return t, nil
}

// resolveAuth gives a build its tokens: from the token directory when one is configured,
// else the one development token for every org.
func resolveAuth(ctx context.Context, cfg Config) (*orgAuth, []string) {
	if cfg.TokenDir != "" {
		a := readTokenDir(cfg.TokenDir, cfg.Orgs)
		var warn []string
		for _, org := range cfg.Orgs {
			if err := a.errs[org]; err != nil {
				warn = append(warn, err.Error())
			}
		}
		return a, warn
	}
	t, err := cfg.Token(ctx)
	if err != nil {
		return &orgAuth{}, []string{"github auth: " + err.Error() + " (continuing unauthenticated: public repositories only)"}
	}
	return &orgAuth{shared: t}, nil
}

// scrub replaces every secret in s.
func scrub(s string, secrets []string) string {
	for _, t := range secrets {
		if t != "" {
			s = strings.ReplaceAll(s, t, "[redacted]")
		}
	}
	return s
}

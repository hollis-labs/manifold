package inventory

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

// Default endpoints.
const (
	DefaultGitHubAPI   = "https://api.github.com"
	DefaultGoProxy     = "https://proxy.golang.org"
	DefaultNPMRegistry = "https://registry.npmjs.org"
)

// maxBody bounds what is read from any one response.
const maxBody = 32 << 20

// HTTPError is a response that was not 2xx.
type HTTPError struct {
	URL    string
	Status int
	Body   string
}

func (e *HTTPError) Error() string {
	return fmt.Sprintf("GET %s: %d %s", e.URL, e.Status, e.Body)
}

// scrubbed is an error whose text has had every token taken out.
type scrubbed struct {
	msg string
	err error
}

func (e *scrubbed) Error() string { return e.msg }
func (e *scrubbed) Unwrap() error { return e.err }

// statusOf is the HTTP status of err, or 0.
func statusOf(err error) int {
	var he *HTTPError
	if errors.As(err, &he) {
		return he.Status
	}
	return 0
}

// client makes the read-only calls. Every request is a GET.
type client struct {
	http        *http.Client
	githubAPI   string
	goProxy     string
	npmRegistry string
	auth        *orgAuth
	blobs       *BlobCache
}

func (c *client) get(ctx context.Context, rawURL string, header map[string]string) ([]byte, http.Header, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set("User-Agent", "manifold-inventory")
	for k, v := range header {
		req.Header.Set(k, v)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, nil, &scrubbed{msg: scrub(err.Error(), c.auth.secrets()), err: err}
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return nil, nil, err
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
		return nil, resp.Header, &HTTPError{URL: redactURL(rawURL), Status: resp.StatusCode, Body: scrub(msg, c.auth.secrets())}
	}
	return body, resp.Header, nil
}

// gh is a GitHub REST call on behalf of org (the org listed, or the repository's owner): it
// carries that org's token. Without one in token-directory mode the call is not made.
func (c *client) gh(ctx context.Context, org, path string, accept string) ([]byte, http.Header, error) {
	token, err := c.auth.token(org)
	if err != nil {
		return nil, nil, err
	}
	h := map[string]string{"X-GitHub-Api-Version": "2022-11-28", "Accept": "application/vnd.github+json"}
	if accept != "" {
		h["Accept"] = accept
	}
	if token != "" {
		h["Authorization"] = "Bearer " + token
	}
	u := path
	if !strings.HasPrefix(path, "http://") && !strings.HasPrefix(path, "https://") {
		u = c.githubAPI + path
	}
	return c.get(ctx, u, h)
}

func (c *client) ghJSON(ctx context.Context, org, path string, v any) (http.Header, error) {
	body, hdr, err := c.gh(ctx, org, path, "")
	if err != nil {
		return hdr, err
	}
	if err := json.Unmarshal(body, v); err != nil {
		return hdr, fmt.Errorf("GET %s: %w", path, err)
	}
	return hdr, nil
}

var nextLink = regexp.MustCompile(`<([^>]+)>;\s*rel="next"`)

// ghPages follows Link: rel="next" from path, calling each with every page's body.
func (c *client) ghPages(ctx context.Context, org, path string, each func([]byte) error) error {
	next := path
	for page := 0; next != "" && page < 50; page++ {
		body, hdr, err := c.gh(ctx, org, next, "")
		if err != nil {
			return err
		}
		if err := each(body); err != nil {
			return err
		}
		next = ""
		if m := nextLink.FindStringSubmatch(hdr.Get("Link")); m != nil {
			next = m[1]
		}
	}
	return nil
}

// redactURL drops any query value that could carry a credential.
func redactURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	u.User = nil
	q := u.Query()
	for k := range q {
		if strings.Contains(strings.ToLower(k), "token") || strings.Contains(strings.ToLower(k), "key") {
			q.Set(k, "REDACTED")
		}
	}
	u.RawQuery = q.Encode()
	return u.String()
}

// GitHubToken is GITHUB_TOKEN, else what `gh auth token` prints, else "" (unauthenticated:
// public repositories only, at a low rate limit).
func GitHubToken(ctx context.Context) (string, error) {
	if t := strings.TrimSpace(os.Getenv("GITHUB_TOKEN")); t != "" {
		return t, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "gh", "auth", "token").Output()
	if err != nil {
		return "", fmt.Errorf("no GITHUB_TOKEN and `gh auth token` failed: %w", err)
	}
	return strings.TrimSpace(string(out)), nil
}

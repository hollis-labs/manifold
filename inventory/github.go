package inventory

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"time"
)

type ghRepo struct {
	Name          string `json:"name"`
	FullName      string `json:"full_name"`
	Private       bool   `json:"private"`
	Archived      bool   `json:"archived"`
	DefaultBranch string `json:"default_branch"`
	HTMLURL       string `json:"html_url"`
	Size          int    `json:"size"`
	Owner         struct {
		Login string `json:"login"`
	} `json:"owner"`
}

type ghTreeEntry struct {
	Path string `json:"path"`
	Type string `json:"type"`
	SHA  string `json:"sha"`
}

type ghTree struct {
	SHA       string        `json:"sha"`
	Tree      []ghTreeEntry `json:"tree"`
	Truncated bool          `json:"truncated"`
}

// listRepos lists an org's repositories, private ones included when the token can see them.
func (c *client) listRepos(ctx context.Context, org string) ([]ghRepo, error) {
	var all []ghRepo
	err := c.ghPages(ctx, org, "/orgs/"+url.PathEscape(org)+"/repos?type=all&per_page=100", func(b []byte) error {
		var page []ghRepo
		if err := json.Unmarshal(b, &page); err != nil {
			return fmt.Errorf("%s repos: %w", org, err)
		}
		all = append(all, page...)
		return nil
	})
	return all, err
}

// headSHA is the commit at the tip of branch. ok is false for an empty repository.
func (c *client) headSHA(ctx context.Context, repo, branch string) (string, bool, error) {
	body, _, err := c.gh(ctx, owner(repo), "/repos/"+repo+"/commits/"+url.PathEscape(branch), "application/vnd.github.sha")
	if err != nil {
		if s := statusOf(err); s == 409 || s == 404 {
			return "", false, nil // "Git Repository is empty." or no such branch yet
		}
		return "", false, err
	}
	return strings.TrimSpace(string(body)), true, nil
}

func (c *client) tree(ctx context.Context, repo, sha string) (ghTree, error) {
	var t ghTree
	_, err := c.ghJSON(ctx, owner(repo), "/repos/"+repo+"/git/trees/"+url.PathEscape(sha)+"?recursive=1", &t)
	return t, err
}

// blob is a file's bytes by its blob sha (so it is the file at the commit the tree came from).
func (c *client) blob(ctx context.Context, repo, sha string) ([]byte, error) {
	if raw, ok := c.blobs.get(repo, sha); ok {
		return raw, nil
	}
	body, _, err := c.gh(ctx, owner(repo), "/repos/"+repo+"/git/blobs/"+url.PathEscape(sha), "application/vnd.github.raw+json")
	if err == nil {
		c.blobs.put(repo, sha, body)
	}
	return body, err
}

// latestRun is the newest workflow run on branch, or a CIRun with None set.
func (c *client) latestRun(ctx context.Context, repo, branch string) (*CIRun, error) {
	var r struct {
		WorkflowRuns []struct {
			Name       string    `json:"name"`
			Status     string    `json:"status"`
			Conclusion string    `json:"conclusion"`
			HeadSHA    string    `json:"head_sha"`
			HTMLURL    string    `json:"html_url"`
			CreatedAt  time.Time `json:"created_at"`
		} `json:"workflow_runs"`
	}
	if _, err := c.ghJSON(ctx, owner(repo), "/repos/"+repo+"/actions/runs?branch="+url.QueryEscape(branch)+"&per_page=1", &r); err != nil {
		return nil, err
	}
	if len(r.WorkflowRuns) == 0 {
		return &CIRun{None: true}, nil
	}
	w := r.WorkflowRuns[0]
	return &CIRun{Workflow: w.Name, Status: w.Status, Conclusion: w.Conclusion, HeadSHA: w.HeadSHA, URL: w.HTMLURL, CreatedAt: w.CreatedAt}, nil
}

// openPRs counts the open pull requests.
func (c *client) openPRs(ctx context.Context, repo string) (int, error) {
	n := 0
	err := c.ghPages(ctx, owner(repo), "/repos/"+repo+"/pulls?state=open&per_page=100", func(b []byte) error {
		var page []json.RawMessage
		if err := json.Unmarshal(b, &page); err != nil {
			return err
		}
		n += len(page)
		return nil
	})
	return n, err
}

// owner is the org of "owner/name".
func owner(repo string) string {
	o, _, _ := strings.Cut(repo, "/")
	return o
}

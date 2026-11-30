package inventory

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"
)

// SurfaceNPMPackages are the packages a Surface release publishes. The line reports the
// npm "latest" of each, and of any other @hollis-labs/surface-* an app depends on.
var SurfaceNPMPackages = []string{
	"@hollis-labs/surface-page",
	"@hollis-labs/surface-ui",
	"@hollis-labs/surface-chat",
	"@hollis-labs/surface-cards",
	"@hollis-labs/surface-genui",
	"@hollis-labs/surface-theme",
}

// fetchLine reads the current line: the newest Surface release (the Go proxy's @latest, or
// the newest tag in its @v/list when @latest lags), the Substrate that release's go.mod
// requires, and the npm latest of each package.
func (c *client) fetchLine(ctx context.Context, packages []string) Line {
	l := Line{NPM: map[string]string{}}
	var latest struct {
		Version string    `json:"Version"`
		Time    time.Time `json:"Time"`
	}
	body, _, err := c.get(ctx, c.goProxy+"/"+surfaceGoModule+"/@latest", nil)
	if err == nil {
		err = json.Unmarshal(body, &latest)
	}
	if err != nil {
		l.Errors = append(l.Errors, "go proxy @latest: "+err.Error())
	}
	l.ProxyLatest = canonical(latest.Version)

	var listed []string
	if body, _, err := c.get(ctx, c.goProxy+"/"+surfaceGoModule+"/@v/list", nil); err != nil {
		l.Errors = append(l.Errors, "go proxy @v/list: "+err.Error())
	} else {
		listed = strings.Fields(string(body))
	}
	l.Releases = sortedReleases(append(listed, l.ProxyLatest))
	l.Surface = newestRelease(l.Releases)
	if l.Surface != "" {
		if l.Surface == l.ProxyLatest && !latest.Time.IsZero() {
			t := latest.Time
			l.SurfaceTime = &t
		} else if t, ok := c.versionTime(ctx, l.Surface); ok {
			l.SurfaceTime = &t
		}
		if mod, _, err := c.get(ctx, c.goProxy+"/"+surfaceGoModule+"/@v/"+l.Surface+".mod", nil); err != nil {
			l.Errors = append(l.Errors, "go proxy "+l.Surface+".mod: "+err.Error())
		} else if g, err := ParseGoMod(mod); err != nil {
			l.Errors = append(l.Errors, l.Surface+".mod: "+err.Error())
		} else {
			l.Substrate = g.Substrate
		}
	}

	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, p := range packages {
		wg.Add(1)
		go func(p string) {
			defer wg.Done()
			v, err := c.npmLatest(ctx, p)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				l.Errors = append(l.Errors, "npm "+p+": "+err.Error())
				return
			}
			l.NPM[p] = v
		}(p)
	}
	wg.Wait()
	sort.Strings(l.Errors)
	return l
}

func (c *client) versionTime(ctx context.Context, v string) (time.Time, bool) {
	body, _, err := c.get(ctx, c.goProxy+"/"+surfaceGoModule+"/@v/"+v+".info", nil)
	if err != nil {
		return time.Time{}, false
	}
	var info struct {
		Time time.Time `json:"Time"`
	}
	if json.Unmarshal(body, &info) != nil || info.Time.IsZero() {
		return time.Time{}, false
	}
	return info.Time, true
}

// npmLatest is a package's "latest" dist-tag, from the abbreviated registry document.
func (c *client) npmLatest(ctx context.Context, pkg string) (string, error) {
	// "@hollis-labs/surface-page" is fetched as "@hollis-labs%2Fsurface-page".
	body, _, err := c.get(ctx, c.npmRegistry+"/"+url.PathEscape(pkg), map[string]string{"Accept": "application/vnd.npm.install-v1+json"})
	if err != nil {
		return "", err
	}
	var doc struct {
		DistTags map[string]string `json:"dist-tags"`
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		return "", err
	}
	v := doc.DistTags["latest"]
	if v == "" {
		return "", fmt.Errorf("no latest dist-tag")
	}
	return v, nil
}

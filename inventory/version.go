package inventory

import (
	"sort"
	"strconv"
	"strings"
)

// version is a parsed semantic version: v1.2.3, 1.2.3, v1.2.3-rc.1, and Go pseudo-versions
// (v0.1.1-0.20261129211305-786189ce2e4c, whose prerelease is the pseudo part).
type version struct {
	Major, Minor, Patch int
	Pre                 string
}

func parseVersion(s string) (version, bool) {
	s = strings.TrimPrefix(strings.TrimSpace(s), "v")
	if i := strings.IndexByte(s, '+'); i >= 0 {
		s = s[:i]
	}
	var v version
	if i := strings.IndexByte(s, '-'); i >= 0 {
		v.Pre, s = s[i+1:], s[:i]
		if v.Pre == "" {
			return version{}, false
		}
	}
	parts := strings.Split(s, ".")
	if len(parts) != 3 {
		return version{}, false
	}
	nums := [3]int{}
	for i, p := range parts {
		if p == "" || (len(p) > 1 && p[0] == '0') {
			return version{}, false
		}
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return version{}, false
		}
		nums[i] = n
	}
	v.Major, v.Minor, v.Patch = nums[0], nums[1], nums[2]
	return v, true
}

// release reports whether v is a release (no prerelease or pseudo part).
func (v version) release() bool { return v.Pre == "" }

// cmp orders versions by semver precedence; prereleases compare as plain strings, which is
// enough for ordering a release against them.
func (v version) cmp(o version) int {
	for _, d := range [3]int{v.Major - o.Major, v.Minor - o.Minor, v.Patch - o.Patch} {
		if d != 0 {
			if d < 0 {
				return -1
			}
			return 1
		}
	}
	switch {
	case v.Pre == o.Pre:
		return 0
	case v.Pre == "":
		return 1
	case o.Pre == "":
		return -1
	case v.Pre < o.Pre:
		return -1
	default:
		return 1
	}
}

func (v version) String() string {
	s := "v" + strconv.Itoa(v.Major) + "." + strconv.Itoa(v.Minor) + "." + strconv.Itoa(v.Patch)
	if v.Pre != "" {
		s += "-" + v.Pre
	}
	return s
}

// canonical is s as "vX.Y.Z[-pre]", or "" when s is not a version.
func canonical(s string) string {
	v, ok := parseVersion(s)
	if !ok {
		return ""
	}
	return v.String()
}

// newestRelease is the highest release among vs, or "".
func newestRelease(vs []string) string {
	var best version
	found := false
	for _, s := range vs {
		v, ok := parseVersion(s)
		if !ok || !v.release() {
			continue
		}
		if !found || v.cmp(best) > 0 {
			best, found = v, true
		}
	}
	if !found {
		return ""
	}
	return best.String()
}

// sortedReleases returns the releases among vs, oldest first, canonical.
func sortedReleases(vs []string) []string {
	var out []version
	seen := map[string]bool{}
	for _, s := range vs {
		v, ok := parseVersion(s)
		if !ok || !v.release() || seen[v.String()] {
			continue
		}
		seen[v.String()] = true
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].cmp(out[j]) < 0 })
	s := make([]string, len(out))
	for i, v := range out {
		s[i] = v.String()
	}
	return s
}

package manifold

import (
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/hollis-labs/manifold/inventory"
)

// AppDetail is one app with the line it is measured against.
type AppDetail struct {
	App         inventory.App  `json:"app"`
	Line        inventory.Line `json:"line"`
	GeneratedAt time.Time      `json:"generated_at"`
	// State is the cache's state, on the HTTP route.
	State *inventory.State `json:"state,omitempty"`
}

// Summary is the inventory, short enough to hand a model.
type Summary struct {
	GeneratedAt time.Time        `json:"generated_at"`
	Line        LineSummary      `json:"line"`
	Counts      map[string]int   `json:"drift_counts"`
	Apps        []AppSummary     `json:"apps"`
	Unmatched   []InstanceStatus `json:"unmatched_instances,omitempty"`
	// Unmanaged are repositories that look like Manifold apps and have no manifest.
	Unmanaged []UnmanagedSummary `json:"unmanaged"`
	// ShapeCounts counts the apps by shape (ok, warn, incomplete, error).
	ShapeCounts map[string]int `json:"shape_counts,omitempty"`
	Ignored     []string       `json:"ignored_manifests,omitempty"`
	Errors      []string       `json:"errors,omitempty"`
	Repos       int            `json:"repos_scanned"`
}

// LineSummary is the current line in brief.
type LineSummary struct {
	Surface     string            `json:"surface"`
	ProxyLatest string            `json:"proxy_latest,omitempty"`
	Substrate   string            `json:"substrate"`
	NPM         map[string]string `json:"npm"`
}

// AppSummary is one app's row.
type AppSummary struct {
	ID        string           `json:"id"`
	Key       string           `json:"key"`
	Kind      string           `json:"kind"`
	Repo      string           `json:"repo"`
	Archived  bool             `json:"archived,omitempty"`
	Modules   int              `json:"modules"`
	Go        string           `json:"surface_go,omitempty"`
	NPM       string           `json:"surface_npm,omitempty"`
	Lock      string           `json:"surface_lock,omitempty"`
	Substrate string           `json:"substrate"`
	Drift     string           `json:"drift"`
	Behind    string           `json:"behind,omitempty"`
	CI        string           `json:"ci"`
	OpenPRs   *int             `json:"open_prs,omitempty"`
	Deploy    []string         `json:"deploy_targets,omitempty"`
	Instances []InstanceStatus `json:"instances,omitempty"`
	// Shape is ok, warn, incomplete or error ("" when it was not checked); ShapeFindings are the ids of the
	// checks that found something, with their severity ("error pins.exact").
	Shape         string   `json:"shape,omitempty"`
	ShapeFindings []string `json:"shape_findings,omitempty"`
}

// UnmanagedSummary is an unmanaged repository and why it looks like an app.
type UnmanagedSummary struct {
	Repo     string   `json:"repo"`
	Archived bool     `json:"archived,omitempty"`
	Reasons  []string `json:"reasons"`
}

// InstanceStatus is one instance in brief.
type InstanceStatus struct {
	App     string `json:"app,omitempty"`
	Name    string `json:"name"`
	Status  string `json:"status"`
	Surface string `json:"surface,omitempty"`
	AtHead  *bool  `json:"at_head,omitempty"`
	// Source is cerberus or instances.yaml.
	Source string `json:"source,omitempty"`
	// NoManifest marks a running Cerberus app with no manifest.
	NoManifest    bool   `json:"no_manifest,omitempty"`
	UnmanagedRepo string `json:"unmanaged_repo,omitempty"`
}

// Summarize shortens an inventory for a tool's answer.
func Summarize(inv *inventory.Inventory) Summary {
	s := Summary{
		GeneratedAt: inv.GeneratedAt, Counts: map[string]int{}, Apps: []AppSummary{}, Errors: inv.Errors, Repos: len(inv.Repos),
		Unmanaged: []UnmanagedSummary{}, ShapeCounts: map[string]int{},
		Line: LineSummary{Surface: inv.Line.Surface, ProxyLatest: inv.Line.ProxyLatest, Substrate: inv.Line.Substrate, NPM: inv.Line.NPM},
	}
	if s.Line.ProxyLatest == s.Line.Surface {
		s.Line.ProxyLatest = ""
	}
	s.Errors = append(s.Errors, inv.Line.Errors...)
	for _, r := range inv.Repos {
		for _, ig := range r.Ignored {
			s.Ignored = append(s.Ignored, r.Repo+":"+ig)
		}
		if r.Error != "" {
			s.Errors = append(s.Errors, r.Repo+": "+r.Error)
		}
	}
	for _, a := range inv.Apps {
		row := AppSummary{
			ID: a.ID, Key: a.Key, Kind: a.Kind, Repo: a.Repo, Archived: a.Archived, Modules: len(a.Modules),
			Lock: lockRef(a), Substrate: a.Substrate.Status, Drift: a.Drift.Status, Behind: Behind(a.Drift),
			CI: CIText(a.CI), OpenPRs: a.OpenPRs, NPM: NPMText(a.NPM),
		}
		if a.Go != nil {
			row.Go = a.Go.Surface
		}
		if a.Deploy != nil {
			row.Deploy = a.Deploy.Targets
		}
		for _, in := range a.Instances {
			row.Instances = append(row.Instances, instanceStatus(in))
		}
		if a.Shape != nil {
			row.Shape = a.Shape.Status
			s.ShapeCounts[a.Shape.Status]++
			for _, f := range a.Shape.Findings {
				if x := f.Severity + " " + f.ID; !contains(row.ShapeFindings, x) {
					row.ShapeFindings = append(row.ShapeFindings, x)
				}
			}
		}
		if a.Kind == inventory.KindApp {
			s.Counts[a.Drift.Status]++
		}
		s.Apps = append(s.Apps, row)
	}
	for _, in := range inv.Instances {
		if !in.Matched {
			st := instanceStatus(in)
			st.App = in.App
			s.Unmatched = append(s.Unmatched, st)
		}
	}
	for _, u := range inv.Unmanaged {
		s.Unmanaged = append(s.Unmanaged, UnmanagedSummary{Repo: u.Repo, Archived: u.Archived, Reasons: u.Reasons})
	}
	if len(s.ShapeCounts) == 0 {
		s.ShapeCounts = nil
	}
	return s
}

func contains(ss []string, s string) bool {
	for _, x := range ss {
		if x == s {
			return true
		}
	}
	return false
}

func instanceStatus(in inventory.Instance) InstanceStatus {
	st := InstanceStatus{Name: in.Name, Status: in.Status, AtHead: in.AtHead, Source: in.Source, NoManifest: in.NoManifest, UnmanagedRepo: in.UnmanagedRepo}
	if in.Version != nil {
		st.Surface = in.Version.SurfaceGoVersion
	}
	return st
}

func lockRef(a inventory.App) string {
	if a.Lock == nil {
		return ""
	}
	return a.Lock.Ref
}

// NPMText is the npm pins in brief: "0.27.3", or "0.27.2, 0.27.3" when they differ, with a
// "~" where a pin is a range.
func NPMText(pins []inventory.NPMPin) string {
	seen := map[string]bool{}
	var vs []string
	for _, p := range pins {
		v := p.Version
		if v == "" {
			v = p.Spec
		} else if !p.Exact {
			v = "~" + v
		}
		if !seen[v] {
			seen[v] = true
			vs = append(vs, v)
		}
	}
	sort.Strings(vs)
	return strings.Join(vs, ", ")
}

// Behind is a behind drift in words: "2 patches (2 releases)".
func Behind(d inventory.Drift) string {
	if d.Status != inventory.DriftBehind {
		return ""
	}
	var parts []string
	if d.MinorsBehind > 0 {
		parts = append(parts, plural(d.MinorsBehind, "minor"))
	}
	if d.PatchesBehind > 0 {
		parts = append(parts, plural(d.PatchesBehind, "patch"))
	}
	out := strings.Join(parts, ", ")
	if d.ReleasesBehind > 0 {
		if out != "" {
			out += " "
		}
		out += "(" + plural(d.ReleasesBehind, "release") + ")"
	}
	return out
}

// CIText is the CI run in brief: "success", "in_progress", "none".
func CIText(ci *inventory.CIRun) string {
	switch {
	case ci == nil:
		return "unknown"
	case ci.None:
		return "none"
	case ci.Conclusion != "":
		return ci.Conclusion
	default:
		return ci.Status
	}
}

func plural(n int, word string) string {
	s := word
	if n != 1 {
		if strings.HasSuffix(word, "ch") {
			s += "es"
		} else {
			s += "s"
		}
	}
	return strconv.Itoa(n) + " " + s
}

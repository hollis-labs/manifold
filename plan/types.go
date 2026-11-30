// Package plan runs a requested change to one Manifold app on a sandbox copy of its
// repository with the real tools (go get, npm, surface generate, go mod tidy), checks the
// result (go build, go vet, the copy gate, the typecheck) and keeps the unified diff. Apply
// opens a pull request with that diff, for the repositories on an allowlist only; a plan
// against any other repository is a read-only preview.
package plan

import (
	"encoding/json"
	"time"
)

// Plan statuses.
const (
	StatusQueued  = "queued"
	StatusRunning = "running"
	StatusReady   = "ready"
	StatusFailed  = "failed"
	StatusApplied = "applied"
)

// Step statuses. A check is ok, failed or skipped.
const (
	StepPending = "pending"
	StepRunning = "running"
	StepOK      = "ok"
	StepFailed  = "failed"
	StepSkipped = "skipped"
)

// Change kinds.
const (
	KindSetLine      = "set_line"
	KindAddModule    = "add_module"
	KindRemoveModule = "remove_module"
	KindSetField     = "set_field"
)

// Topic is the event published on every status and step change: {id, status} and, for a
// step change, the step's name and status.
const Topic = "manifold.plan"

// Change is one requested edit to an app.
type Change struct {
	Kind string `json:"kind"`
	// set_line: the Surface release and the Substrate version to move to. Empty means the
	// current line's.
	Surface   string `json:"surface,omitempty"`
	Substrate string `json:"substrate,omitempty"`
	// add_module, remove_module.
	Module string `json:"module,omitempty"`
	// set_field: "title" or "addr", and its new value.
	Field string `json:"field,omitempty"`
	Value string `json:"value,omitempty"`
}

// Step is one tool run on the sandbox.
type Step struct {
	Name   string `json:"name"`
	Cmd    string `json:"cmd"`
	Status string `json:"status"`
	TookMS int64  `json:"took_ms,omitempty"`
	// OutputTail is the last ~4 KB of the step's output, with every token scrubbed.
	OutputTail string `json:"output_tail,omitempty"`
}

// Check is one verification of the changed sandbox.
type Check struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Detail string `json:"detail,omitempty"`
}

// FileStat is one changed file and its added and removed line counts (0 and 0 for a binary
// file).
type FileStat struct {
	Path    string `json:"path"`
	Added   int    `json:"added"`
	Removed int    `json:"removed"`
}

// ApplyState says whether the plan can be applied and why not, and the pull request once it
// was.
type ApplyState struct {
	Allowed bool   `json:"allowed"`
	Reason  string `json:"reason,omitempty"`
	PRURL   string `json:"pr_url,omitempty"`
	Branch  string `json:"branch,omitempty"`
}

// Plan is one requested change to one app and what running it produced.
type Plan struct {
	ID      string     `json:"id"`
	AppKey  string     `json:"app_key"`
	AppID   string     `json:"app_id"`
	Repo    string     `json:"repo"`
	Path    string     `json:"path"`
	BaseSHA string     `json:"base_sha"`
	Changes []Change   `json:"changes"`
	Status  string     `json:"status"`
	Steps   []Step     `json:"steps"`
	Checks  []Check    `json:"checks"`
	Files   []FileStat `json:"files"`
	// Diff is the unified diff of the change, cut at MaxDiff bytes (DiffTruncated says so).
	Diff          string `json:"diff"`
	DiffTruncated bool   `json:"diff_truncated,omitempty"`

	CreatedAt  time.Time  `json:"created_at"`
	StartedAt  *time.Time `json:"started_at,omitempty"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
	Error      string     `json:"error,omitempty"`

	Apply ApplyState `json:"apply"`

	// DefaultBranch is the branch a pull request targets. Not part of the contract.
	DefaultBranch string `json:"default_branch,omitempty"`
}

// Summary is a Plan without its diff and its steps' output: the list's row.
type Summary struct{ Plan Plan }

// MarshalJSON writes the plan without diff and without each step's output_tail.
func (s Summary) MarshalJSON() ([]byte, error) {
	p := s.Plan
	p.Steps = append([]Step(nil), p.Steps...)
	for i := range p.Steps {
		p.Steps[i].OutputTail = ""
	}
	type raw Plan
	b, err := json.Marshal(raw(p))
	if err != nil {
		return nil, err
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, err
	}
	delete(m, "diff")
	return json.Marshal(m)
}

// clone is a deep copy, safe to hand out while the run goes on.
func (p *Plan) clone() Plan {
	c := *p
	// Never null in JSON: the lists are always arrays.
	c.Changes = append([]Change{}, p.Changes...)
	c.Steps = append([]Step{}, p.Steps...)
	c.Checks = append([]Check{}, p.Checks...)
	c.Files = append([]FileStat{}, p.Files...)
	if p.StartedAt != nil {
		t := *p.StartedAt
		c.StartedAt = &t
	}
	if p.FinishedAt != nil {
		t := *p.FinishedAt
		c.FinishedAt = &t
	}
	return c
}

func (p *Plan) terminal() bool {
	return p.Status == StatusReady || p.Status == StatusFailed || p.Status == StatusApplied
}

// Event is what Topic carries.
type Event struct {
	ID         string `json:"id"`
	Status     string `json:"status"`
	Step       string `json:"step,omitempty"`
	StepStatus string `json:"step_status,omitempty"`
}

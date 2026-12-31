package inventory

import "time"

// Kinds of an app manifest found in a repository.
const (
	// KindApp is a Manifold app: a repository's manifold.yaml or surface.yaml.
	KindApp = "app"
	// KindFrameworkExample is a surface.yaml inside the framework itself (hollis-labs/surface's
	// examples/demo): a preset for CI and development, not an app anyone runs.
	KindFrameworkExample = "framework-example"
)

// Drift statuses.
const (
	DriftCurrent    = "current"    // every Surface pin is the current release
	DriftBehind     = "behind"     // every pin agrees, on an older release
	DriftIncoherent = "incoherent" // the Go module, the npm packages and the lock disagree
	DriftUnknown    = "unknown"    // no pin could be read, or the current line is not known
)

// Inventory is one look across the orgs: every app found, the current line and what the
// running instances report.
type Inventory struct {
	GeneratedAt time.Time `json:"generated_at"`
	// Took is how long building it took, in milliseconds.
	Took      int64        `json:"took_ms"`
	Orgs      []string     `json:"orgs"`
	Line      Line         `json:"line"`
	Repos     []RepoStatus `json:"repos"`
	Apps      []App        `json:"apps"`
	Instances []Instance   `json:"instances"`
	// InstancesConfig is the instances file that was read, or "" when there was none.
	InstancesConfig string `json:"instances_config,omitempty"`
	// Cerberus says where the Cerberus resources came from ("" when it is not configured).
	Cerberus string `json:"cerberus,omitempty"`
	// Unmanaged are repositories that look like Manifold apps but have no manifest.
	Unmanaged []Unmanaged `json:"unmanaged"`
	Errors    []string    `json:"errors,omitempty"`
}

// Unmanaged is a repository that looks like a Manifold app and has no manifest
// (manifold.yaml, or surface.yaml): it is not inventoried, so it gets no drift, no shape and
// no plans until a manifest is added.
type Unmanaged struct {
	Repo          string `json:"repo"`
	RepoURL       string `json:"repo_url"`
	Private       bool   `json:"private"`
	Archived      bool   `json:"archived"`
	DefaultBranch string `json:"default_branch"`
	HeadSHA       string `json:"head_sha"`
	// Reasons say why it looks like an app: each is one of the signs DetectUnmanaged reads.
	Reasons []string `json:"reasons"`
}

// Shape statuses.
const (
	ShapeOK         = "ok"
	ShapeWarn       = "warn"
	ShapeIncomplete = "incomplete"
	ShapeError      = "error"
)

// Shape is an app's conformance (`manifold check`) as the inventory ran it.
type Shape struct {
	// Status is ok, warn, incomplete (catalog unavailable), or error. Errors take precedence.
	Status string `json:"status"`
	// Findings are the checks that warn or fail.
	Findings []Finding `json:"findings"`
	// Passed are the ids of the checks that passed.
	Passed []string `json:"passed"`
	// NotRun are the checks the inventory does not run, each with why.
	NotRun []NotRun `json:"not_run,omitempty"`
}

// Finding is one problem a check found.
type Finding struct {
	// ID is the check's id ("views.exist").
	ID       string `json:"id"`
	Severity string `json:"severity"` // "error" or "warn"
	Message  string `json:"message"`
}

// NotRun is a check that was not run, and why.
type NotRun struct {
	ID  string `json:"id"`
	Why string `json:"why"`
}

// Line is the current Surface release line.
type Line struct {
	// Surface is the newest Surface release ("v0.27.3").
	Surface string `json:"surface"`
	// SurfaceTime is when it was tagged, as the Go proxy reports.
	SurfaceTime *time.Time `json:"surface_time,omitempty"`
	// ProxyLatest is what the Go proxy's @latest said. It can lag the tag list for a while
	// after a release; Surface is the newer of the two.
	ProxyLatest string `json:"proxy_latest,omitempty"`
	// Releases are every Surface release, oldest first.
	Releases []string `json:"releases,omitempty"`
	// Substrate is the Substrate version the newest Surface's go.mod requires.
	Substrate string `json:"substrate"`
	// NPM is the npm "latest" dist-tag of each @hollis-labs/surface-* package.
	NPM    map[string]string `json:"npm"`
	Errors []string          `json:"errors,omitempty"`
}

// RepoStatus is one repository that was looked at.
type RepoStatus struct {
	Repo          string `json:"repo"` // owner/name
	Private       bool   `json:"private"`
	Archived      bool   `json:"archived"`
	Empty         bool   `json:"empty,omitempty"`
	DefaultBranch string `json:"default_branch,omitempty"`
	HeadSHA       string `json:"head_sha,omitempty"`
	// Manifests is how many Surface app manifests were found.
	Manifests int `json:"manifests"`
	// Ignored are surface.yaml files that are not app manifests, with the reason.
	Ignored []string `json:"ignored,omitempty"`
	Error   string   `json:"error,omitempty"`
}

// App is one app manifest (manifold.yaml, or surface.yaml) and what its repository pins.
type App struct {
	// ID is the app's name from its manifest ("basalisk").
	ID string `json:"id"`
	// Key is unique across the inventory: "<owner>/<repo>:<path of the manifest>".
	Key           string `json:"key"`
	Kind          string `json:"kind"`
	Repo          string `json:"repo"`
	RepoURL       string `json:"repo_url"`
	Private       bool   `json:"private"`
	Archived      bool   `json:"archived"`
	DefaultBranch string `json:"default_branch"`
	HeadSHA       string `json:"head_sha"`
	Path          string `json:"path"`
	// Manifest is the file that describes the app: "manifold.yaml", or "surface.yaml" for an
	// app that has not moved to manifold.yaml yet.
	Manifest string `json:"manifest"`
	// SurfaceYAML is the surface.yaml kept beside a manifold.yaml during the move (its path),
	// which tools that have not moved yet still read; "" when there is none.
	SurfaceYAML string `json:"surface_yaml,omitempty"`

	Title   string   `json:"title,omitempty"`
	Addr    string   `json:"addr,omitempty"`
	Auth    string   `json:"auth,omitempty"`
	Modules []Module `json:"modules"`

	Go     *GoPins     `json:"go,omitempty"`
	NPM    []NPMPin    `json:"npm,omitempty"`
	Lock   *LockPin    `json:"lock,omitempty"`
	Deploy *DeployInfo `json:"deploy,omitempty"`

	Drift     Drift        `json:"drift"`
	Substrate SubstrateFit `json:"substrate"`

	CI        *CIRun     `json:"ci,omitempty"`
	OpenPRs   *int       `json:"open_prs,omitempty"`
	Instances []Instance `json:"instances,omitempty"`
	// Shape is the app's conformance, when the inventory has a shape check (Config.Shape).
	Shape  *Shape   `json:"shape,omitempty"`
	Errors []string `json:"errors,omitempty"`
}

// Module is one module of the app: an entry under surface.yaml's modules:, or one of a
// manifold.yaml's expanded module set.
type Module struct {
	ID     string `json:"id"`
	Import string `json:"import,omitempty"`
	Web    string `json:"web,omitempty"`
	// Source is "local" (modules/<id> in the app's repository), "surface" (one of Surface's
	// own) or "external" (a mapping that names its import).
	Source string `json:"source"`
}

// GoPins are the versions the app's go.mod requires.
type GoPins struct {
	Path      string `json:"path"`
	Module    string `json:"module,omitempty"`
	Surface   string `json:"surface,omitempty"`
	Substrate string `json:"substrate,omitempty"`
	// Replaced lists the hollis-labs modules a replace directive points elsewhere.
	Replaced []string `json:"replaced,omitempty"`
}

// NPMPin is one @hollis-labs/surface-* dependency in a package.json.
type NPMPin struct {
	File    string `json:"file"`
	Package string `json:"package"`
	Spec    string `json:"spec"`
	// Version is the version the spec names ("0.27.2" for "^0.27.2"), or "" when it names none
	// ("workspace:*", "file:..").
	Version string `json:"version,omitempty"`
	Exact   bool   `json:"exact"`
	Dev     bool   `json:"dev,omitempty"`
}

// LockPin is the app's ui.lock.json.
type LockPin struct {
	Path     string `json:"path"`
	Ref      string `json:"ref"`
	Registry string `json:"registry,omitempty"`
	Items    int    `json:"items"`
}

// DeployInfo is the app's deploy.yaml, when it has one.
type DeployInfo struct {
	Path    string   `json:"path"`
	Schema  string   `json:"schema,omitempty"`
	App     string   `json:"app,omitempty"`
	Targets []string `json:"targets"`
	// Binaries are the targets' binary names.
	Binaries []string `json:"binaries,omitempty"`
	// Resources are the Cerberus resources the targets restart (restart: {via: cerberus}).
	Resources []string `json:"resources,omitempty"`
}

// Drift is how far the app's Surface pins are from the current line.
type Drift struct {
	Status string `json:"status"`
	// Version is the release every pin agrees on, when they agree.
	Version string `json:"version,omitempty"`
	Latest  string `json:"latest,omitempty"`
	// MinorsBehind and PatchesBehind are set when Status is behind: 0.26.1 against 0.27.3 is
	// one minor and three patches (the patches of the current minor).
	MinorsBehind  int `json:"minors_behind,omitempty"`
	PatchesBehind int `json:"patches_behind,omitempty"`
	// ReleasesBehind counts the Surface releases after Version, up to Latest.
	ReleasesBehind int         `json:"releases_behind,omitempty"`
	Pins           []PinSource `json:"pins"`
	Notes          []string    `json:"notes,omitempty"`
}

// PinSource is one place a Surface version is pinned.
type PinSource struct {
	// Where is "go", "lock" or "npm <package> (<file>)".
	Where   string `json:"where"`
	Version string `json:"version"`
	Exact   bool   `json:"exact"`
}

// SubstrateFit compares the app's Substrate requirement with the current line's.
type SubstrateFit struct {
	// Status is "matches", "differs", "absent" or "unknown".
	Status string `json:"status"`
	App    string `json:"app,omitempty"`
	Line   string `json:"line,omitempty"`
}

// CIRun is the newest workflow run on the default branch.
type CIRun struct {
	Workflow   string    `json:"workflow,omitempty"`
	Status     string    `json:"status"`
	Conclusion string    `json:"conclusion,omitempty"`
	HeadSHA    string    `json:"head_sha,omitempty"`
	URL        string    `json:"url,omitempty"`
	CreatedAt  time.Time `json:"created_at"`
	// None is true when the repository has no runs on that branch.
	None bool `json:"none,omitempty"`
}

// Instance sources.
const (
	SourceInstancesFile = "instances.yaml"
	SourceCerberus      = "cerberus"
)

// Instance is one running copy of an app and what its /api/version says.
type Instance struct {
	App  string `json:"app"`
	Name string `json:"name"`
	URL  string `json:"url"`
	// Source is where the instance was found: "cerberus" (a Cerberus resource) or
	// "instances.yaml" (the instances file, which overrides a resource of the same name or URL).
	Source string `json:"source,omitempty"`
	// Resource is the Cerberus resource it is (or overrides), and ResourceStatus what Cerberus
	// says of it ("running", "stopped").
	Resource       string `json:"resource,omitempty"`
	ResourceStatus string `json:"resource_status,omitempty"`
	// MatchedBy says how a Cerberus resource was matched to its app.
	MatchedBy string `json:"matched_by,omitempty"`
	// NoManifest is set for a running Cerberus resource that looks like a Manifold app and
	// matches no app with a manifest; UnmanagedRepo names the unmanaged repository it matches,
	// when one does.
	NoManifest    bool   `json:"no_manifest,omitempty"`
	UnmanagedRepo string `json:"unmanaged_repo,omitempty"`
	// Status is "ok", "unauthorized" (it answers, but wants a sign-in), "error" (it answered
	// with something else), "unreachable", "stopped" (Cerberus says it is not running, so it
	// was not asked), or "signed-in" (sign-in is on and only the public build file answered).
	Status     string         `json:"status"`
	HTTPStatus int            `json:"http_status,omitempty"`
	Error      string         `json:"error,omitempty"`
	Version    *VersionReport `json:"version,omitempty"`
	// AtHead says whether the instance runs its repository's default-branch head, when both
	// are known.
	AtHead    *bool     `json:"at_head,omitempty"`
	CheckedAt time.Time `json:"checked_at"`
	// Matched is false for an instance whose app is not in the inventory.
	Matched bool `json:"matched"`
}

// VersionReport is Surface's /api/version (core/internal/api/version.go).
type VersionReport struct {
	AppVersion        string `json:"app_version"`
	AppRevision       string `json:"app_revision"`
	AppModified       *bool  `json:"app_modified"`
	SurfaceGoVersion  string `json:"surface_go_version"`
	SurfaceWebVersion string `json:"surface_web_version"`
	ThemeSHA256       string `json:"theme_sha256"`
	AssetsStatus      string `json:"assets_status"`
}

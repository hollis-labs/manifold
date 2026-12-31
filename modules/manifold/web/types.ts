/** The inventory as the module's routes send it (Go: github.com/hollis-labs/manifold/inventory). */

export type DriftStatus = "current" | "behind" | "incoherent" | "unknown"

export interface Line {
  surface: string
  surface_time?: string
  proxy_latest?: string
  releases?: string[]
  substrate: string
  npm: Record<string, string>
  errors?: string[]
}

export interface RepoStatus {
  repo: string
  private: boolean
  archived: boolean
  empty?: boolean
  default_branch?: string
  head_sha?: string
  manifests: number
  ignored?: string[]
  error?: string
}

export interface Module {
  id: string
  import?: string
  web?: string
  source: "local" | "surface" | "external"
}

export interface PinSource {
  where: string
  version: string
  exact: boolean
}

export interface Drift {
  status: DriftStatus
  version?: string
  latest?: string
  minors_behind?: number
  patches_behind?: number
  releases_behind?: number
  pins: PinSource[]
  notes?: string[]
}

export interface CIRun {
  workflow?: string
  status: string
  conclusion?: string
  head_sha?: string
  url?: string
  created_at: string
  none?: boolean
}

export interface VersionReport {
  app_version: string
  app_revision: string
  app_modified: boolean | null
  surface_go_version: string
  surface_web_version: string
  theme_sha256: string
  assets_status: string
}

export interface Instance {
  app: string
  name: string
  url: string
  /** Where it was found: a Cerberus resource, or the instances file (which overrides a resource). */
  source?: "cerberus" | "instances.yaml"
  resource?: string
  resource_status?: string
  matched_by?: string
  /** A running Cerberus resource that looks like a Manifold app and matches no manifest. */
  no_manifest?: boolean
  unmanaged_repo?: string
  status: "ok" | "signed-in" | "unauthorized" | "error" | "unreachable" | "stopped"
  http_status?: number
  error?: string
  version?: VersionReport
  at_head?: boolean
  checked_at: string
  matched: boolean
}

export type ShapeStatus = "ok" | "warn" | "incomplete" | "error"

/** One problem `manifold check` found (Go: inventory.Finding). */
export interface Finding {
  id: string
  severity: "warn" | "error"
  message: string
}

/** An app's conformance as the inventory ran it (Go: inventory.Shape). */
export interface Shape {
  status: ShapeStatus
  findings: Finding[]
  passed: string[]
  not_run?: { id: string; why: string }[]
}

/** A repository that looks like a Manifold app and has no manifest (Go: inventory.Unmanaged). */
export interface Unmanaged {
  repo: string
  repo_url: string
  private: boolean
  archived: boolean
  default_branch: string
  head_sha: string
  reasons: string[]
}

export interface App {
  id: string
  key: string
  kind: "app" | "framework-example"
  repo: string
  repo_url: string
  private: boolean
  archived: boolean
  default_branch: string
  head_sha: string
  path: string
  title?: string
  addr?: string
  auth?: string
  modules: Module[]
  go?: { path: string; module?: string; surface?: string; substrate?: string; replaced?: string[] }
  npm?: { file: string; package: string; spec: string; version?: string; exact: boolean; dev?: boolean }[]
  lock?: { path: string; ref: string; registry?: string; items: number }
  deploy?: {
    path: string
    schema?: string
    app?: string
    targets: string[]
    binaries?: string[]
    resources?: string[]
  }
  drift: Drift
  substrate: { status: "matches" | "differs" | "absent" | "unknown"; app?: string; line?: string }
  ci?: CIRun
  open_prs?: number
  instances?: Instance[]
  shape?: Shape
  errors?: string[]
}

export interface Inventory {
  generated_at: string
  took_ms: number
  orgs: string[]
  line: Line
  repos: RepoStatus[]
  apps: App[]
  instances: Instance[]
  instances_config?: string
  /** Where the Cerberus resources came from ("" when it is not configured). */
  cerberus?: string
  /** Absent from an inventory kept from before the shape column. */
  unmanaged?: Unmanaged[]
  errors?: string[]
}

export interface AppDetail {
  app: App
  line: Line
  generated_at: string
}

/** The server's cache (Go: inventory.State). */
export interface CacheState {
  built_at?: string
  stale: boolean
  refreshing: boolean
  error?: string
}

/** GET /apps: the cached inventory (null before the first build) and the cache's state. */
export interface Snapshot {
  inventory: Inventory | null
  state: CacheState
}

/** What can go into an app: the version line, Surface's modules and the presets (Go: catalog). */
export interface CatalogView {
  id: string
  title: string
  menu?: boolean
  multi?: boolean
}

export type ToolLevel = "read" | "act" | "write" | (string & {})

export interface CatalogModule {
  id: string
  title: string
  about?: string
  package: string
  views: CatalogView[]
  commands: { id: string; title: string }[]
  tools: { name: string; level: ToolLevel; description: string }[]
  settings: { key: string; title?: string }[]
  store?: boolean
  kinds?: string[]
}

export interface PresetInput {
  name: string
  type: string
  required: boolean
  default?: unknown
  description?: string
  enum?: string[]
}

export interface Preset {
  id: string
  version: string
  description: string
  source: "surface" | "folio"
  repo: string
  path: string
  ref: string
  layer_only: boolean
  composes: string[]
  inputs: PresetInput[]
}

export interface Catalog {
  generated_at: string
  line: Line
  surface_modules: CatalogModule[]
  presets: Preset[]
  errors?: string[]
}

/** GET /catalog: the cached catalog (null before the first build) and the cache's state. */
export interface CatalogSnapshot {
  catalog: Catalog | null
  state: CacheState
}

/** One change a plan makes to an app. */
export type Change =
  | { kind: "set_line"; surface?: string; substrate?: string }
  | { kind: "add_module"; module: string }
  | { kind: "remove_module"; module: string }
  | { kind: "set_field"; field: "title" | "addr"; value: string }

export type PlanStatus = "queued" | "running" | "ready" | "failed" | "applied"
export type StepStatus = "pending" | "running" | "ok" | "failed" | "skipped"
export type CheckStatus = "ok" | "failed" | "skipped"

export interface PlanStep {
  name: string
  cmd: string
  status: StepStatus
  took_ms?: number
  output_tail?: string
}

export interface PlanCheck {
  name: string
  status: CheckStatus
  detail?: string
}

export interface PlanFile {
  path: string
  added: number
  removed: number
}

/** A change to an app, run on a sandbox copy: its steps, checks and diff, and whether it may be applied. */
export interface Plan {
  id: string
  app_key: string
  app_id: string
  repo: string
  path: string
  base_sha: string
  changes: Change[]
  status: PlanStatus
  steps: PlanStep[]
  checks: PlanCheck[]
  files: PlanFile[]
  /** Empty in GET /plans. */
  diff: string
  diff_truncated?: boolean
  created_at: string
  started_at?: string
  finished_at?: string
  error?: string
  apply: { allowed: boolean; reason?: string; pr_url?: string; branch?: string }
}

/** The "manifold.plan" event's data. */
export interface PlanEvent {
  id: string
  status: PlanStatus
}

/** One input of a preset that can start a new app (Go: newapp.Input). */
export interface NewAppInput extends PresetInput {
  /** A regular expression (Go syntax) a string value must match. */
  pattern?: string
}

/** GET /newapp/presets: a preset that can start a Manifold app (Go: newapp.Preset). */
export interface NewAppPreset {
  id: string
  source: "surface" | "folio" | (string & {})
  version: string
  description: string
  inputs: NewAppInput[]
  /** The app has a Go server and a surface.yaml (surface-desk); false for a plain web app. */
  desk: boolean
}

/** POST /newapp/preview's body. */
export interface NewAppRequest {
  preset: string
  source?: string
  inputs: Record<string, unknown>
}

/** One file a preview would write (Go: newapp.File). */
export interface NewAppFile {
  path: string
  size: number
  mode?: string
  /** The file is text, so content holds (the start of) it. */
  text: boolean
  content?: string
  truncated?: boolean
  /** The preset that wrote it (surface-ui, agent-dir, surface-desk), "folio" or "manifold". */
  layer?: string
}

/** What a preset would produce, rendered in a temporary directory removed afterwards (Go: newapp.Preview). */
export interface NewAppPreview {
  preset: string
  source: string
  version: string
  inputs: Record<string, unknown>
  files: NewAppFile[]
  tree_summary: { files: number; bytes: number }
  warnings: string[]
  errors: string[]
  next_steps: string[]
}

/** A 400 from POST /newapp/preview: the input (or "preset", "source", "body") at fault. */
export interface NewAppInputError {
  field: string
  error: string
}

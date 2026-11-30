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
  status: "ok" | "unauthorized" | "error" | "unreachable"
  http_status?: number
  error?: string
  version?: VersionReport
  at_head?: boolean
  checked_at: string
  matched: boolean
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
  deploy?: { path: string; schema?: string; app?: string; targets: string[] }
  drift: Drift
  substrate: { status: "matches" | "differs" | "absent" | "unknown"; app?: string; line?: string }
  ci?: CIRun
  open_prs?: number
  instances?: Instance[]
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

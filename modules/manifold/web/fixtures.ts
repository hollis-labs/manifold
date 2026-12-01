/**
 * Fixtures for working on the views without the server's routes: set
 * localStorage["manifold.fixtures"] = "1" and the store answers the inventory, catalog and plan
 * calls (and the New app window its presets and preview) from here instead of the API.
 * Development only; harmless when the switch is off.
 */
import { ApiError } from "@hollis-labs/surface-page/sdk"
import type {
  App,
  Catalog,
  CatalogSnapshot,
  Change,
  Inventory,
  Line,
  NewAppFile,
  NewAppInput,
  NewAppPreset,
  NewAppPreview,
  NewAppRequest,
  Plan,
  Snapshot,
} from "./types"

export function fixturesOn(): boolean {
  try {
    return globalThis.localStorage?.getItem("manifold.fixtures") === "1"
  } catch {
    return false
  }
}

const minutesAgo = (m: number) => new Date(Date.now() - m * 60_000).toISOString()

const SUBSTRATE = "v0.0.0-20261124153012-4be1c09a77d2"

function line(): Line {
  return {
    surface: "v0.27.3",
    releases: ["v0.27.3", "v0.27.2", "v0.27.1", "v0.26.0"],
    substrate: SUBSTRATE,
    npm: { "@hollis-labs/surface-page": "0.27.3", "@hollis-labs/surface-ui": "0.27.3" },
  }
}

function app(over: Partial<App> & Pick<App, "id" | "key" | "repo" | "path">): App {
  return {
    kind: "app",
    repo_url: `https://github.com/${over.repo}`,
    private: false,
    archived: false,
    default_branch: "main",
    head_sha: "63e1f438044ab3d4118293dac02281b8fb42f6f4",
    modules: [],
    drift: { status: "current", version: "v0.27.3", latest: "v0.27.3", pins: [] },
    substrate: { status: "absent" },
    ...over,
  }
}

export function fixtureSnapshot(): Snapshot {
  const apps: App[] = [
    app({
      id: "manifold",
      key: "hollis-labs/manifold:cmd/manifold/surface.yaml",
      repo: "hollis-labs/manifold",
      path: "cmd/manifold/surface.yaml",
      title: "Manifold",
      addr: "127.0.0.1:8196",
      modules: [{ id: "manifold", source: "local", web: "modules/manifold/web" }],
      go: { path: "go.mod", surface: "v0.27.3", substrate: SUBSTRATE },
      npm: [
        { file: "package.json", package: "@hollis-labs/surface-page", spec: "0.27.3", version: "0.27.3", exact: true },
      ],
      lock: { path: "ui.lock.json", ref: "v0.27.3", items: 64 },
      drift: {
        status: "current",
        version: "v0.27.3",
        latest: "v0.27.3",
        pins: [
          { where: "go.mod", version: "v0.27.3", exact: true },
          { where: "npm @hollis-labs/surface-page (package.json)", version: "0.27.3", exact: true },
          { where: "ui.lock.json", version: "v0.27.3", exact: true },
        ],
      },
      substrate: { status: "matches", app: SUBSTRATE, line: SUBSTRATE },
      ci: { workflow: "check", status: "completed", conclusion: "success", created_at: minutesAgo(90) },
      open_prs: 1,
      shape: {
        status: "warn",
        findings: [
          {
            id: "manifest.file",
            severity: "warn",
            message: "described by surface.yaml only: move to manifold.yaml beside it (surface.yaml is deprecated)",
          },
        ],
        passed: ["manifest.present", "manifest.valid", "views.exist", "pins.exact", "deploy.stores"],
        not_run: [{ id: "generated.current", why: "not run in the inventory: it needs a clone and the Go toolchain" }],
      },
    }),
    app({
      id: "notes-desk",
      key: "example-org/notes-desk:cmd/notes/surface.yaml",
      repo: "example-org/notes-desk",
      path: "cmd/notes/surface.yaml",
      title: "Notes desk",
      modules: [
        { id: "notes", source: "surface" },
        { id: "files", source: "surface" },
        { id: "journal", source: "local", web: "modules/journal/web" },
      ],
      go: { path: "go.mod", surface: "v0.26.0" },
      npm: [
        { file: "package.json", package: "@hollis-labs/surface-page", spec: "0.26.0", version: "0.26.0", exact: true },
      ],
      lock: { path: "ui.lock.json", ref: "v0.26.0", items: 58 },
      drift: {
        status: "behind",
        version: "v0.26.0",
        latest: "v0.27.3",
        minors_behind: 1,
        releases_behind: 3,
        pins: [
          { where: "go.mod", version: "v0.26.0", exact: true },
          { where: "npm @hollis-labs/surface-page (package.json)", version: "0.26.0", exact: true },
          { where: "ui.lock.json", version: "v0.26.0", exact: true },
        ],
      },
      ci: { workflow: "ci", status: "completed", conclusion: "success", created_at: minutesAgo(2 * 1440) },
      open_prs: 0,
      shape: {
        status: "error",
        findings: [
          {
            id: "web.entry",
            severity: "error",
            message: "module journal has views (journal) but no modules/journal/web/index.tsx",
          },
        ],
        passed: ["manifest.present", "manifest.valid", "pins.exact"],
      },
    }),
  ]
  const inventory: Inventory = {
    generated_at: minutesAgo(4),
    took_ms: 2140,
    orgs: ["hollis-labs", "example-org"],
    line: line(),
    repos: [
      { repo: "hollis-labs/manifold", private: false, archived: false, manifests: 1 },
      { repo: "example-org/notes-desk", private: false, archived: false, manifests: 1 },
    ],
    apps,
    instances: [
      {
        app: "scratchpad",
        name: "scratchpad",
        url: "http://127.0.0.1:8290",
        source: "cerberus",
        resource: "scratchpad",
        resource_status: "running",
        no_manifest: true,
        unmanaged_repo: "example-org/scratchpad",
        status: "ok",
        checked_at: minutesAgo(4),
        matched: false,
      },
    ],
    unmanaged: [
      {
        repo: "example-org/scratchpad",
        repo_url: "https://github.com/example-org/scratchpad",
        private: true,
        archived: false,
        default_branch: "main",
        head_sha: "0000000000000000000000000000000000000000",
        reasons: [
          "go.mod requires github.com/hollis-labs/surface v0.27.1, and cmd/scratchpad/main.go (package main) imports github.com/hollis-labs/surface/app",
        ],
      },
    ],
  }
  return { inventory, state: { built_at: inventory.generated_at, stale: false, refreshing: false } }
}

export function fixtureCatalog(): CatalogSnapshot {
  const catalog: Catalog = {
    generated_at: minutesAgo(12),
    line: line(),
    surface_modules: [
      {
        id: "notes",
        title: "Notes",
        about: "Markdown notes in a folder, with links, search and marks.",
        package: "github.com/hollis-labs/surface/modules/notes",
        views: [
          { id: "notes", title: "Notes", menu: true },
          { id: "notes.note", title: "Note", multi: true },
        ],
        commands: [
          { id: "notes.new", title: "Notes: new note" },
          { id: "notes.search", title: "Notes: search" },
        ],
        tools: [
          { name: "notes_list", level: "read", description: "List notes, newest first." },
          { name: "notes_read", level: "read", description: "Read one note by path." },
          { name: "notes_write", level: "write", description: "Create or replace a note." },
        ],
        settings: [{ key: "notes.dir", title: "Folder" }, { key: "notes.wrap" }],
      },
      {
        id: "files",
        title: "Files",
        about: "Browse and open the files under the app's root.",
        package: "github.com/hollis-labs/surface/modules/files",
        views: [{ id: "files", title: "Files", menu: true }],
        commands: [{ id: "files.open", title: "Files: open" }],
        tools: [
          { name: "files_list", level: "read", description: "List a folder." },
          { name: "files_read", level: "read", description: "Read a text file." },
        ],
        settings: [{ key: "files.show_hidden", title: "Show hidden files" }],
      },
      {
        id: "terminal",
        title: "Terminal",
        about: "A shell in a window.",
        package: "github.com/hollis-labs/surface/modules/terminal",
        views: [{ id: "terminal", title: "Terminal", menu: true, multi: true }],
        commands: [{ id: "terminal.new", title: "Terminal: new" }],
        tools: [{ name: "terminal_run", level: "act", description: "Run a command in a new terminal." }],
        settings: [{ key: "terminal.shell", title: "Shell" }],
      },
      {
        id: "scratch",
        title: "Scratch",
        about: "A pad that keeps what you type.",
        package: "github.com/hollis-labs/surface/modules/scratch",
        views: [{ id: "scratch", title: "Scratch", menu: true }],
        commands: [],
        tools: [
          { name: "scratch_read", level: "read", description: "Read the pad." },
          { name: "scratch_append", level: "write", description: "Add a line to the pad." },
        ],
        settings: [{ key: "scratch.show_done" }],
      },
      {
        id: "browser",
        title: "Browser",
        package: "github.com/hollis-labs/surface/modules/browser",
        views: [{ id: "browser", title: "Browser", multi: true }],
        commands: [{ id: "browser.open", title: "Browser: open address" }],
        tools: [{ name: "browser_snapshot", level: "observe", description: "The page's text and links." }],
        settings: [],
      },
    ],
    presets: [
      {
        id: "desk-app",
        version: "1.2.0",
        description: "A Surface desk app with one module of its own, CI and a deploy file.",
        source: "surface",
        repo: "hollis-labs/surface",
        path: "packs/desk-app",
        ref: "v0.27.3",
        layer_only: false,
        composes: ["ci-go", "deploy"],
        inputs: [
          { name: "app", type: "string", required: true, description: "The app's id." },
          { name: "title", type: "string", required: true },
          { name: "addr", type: "string", required: false, default: "127.0.0.1:8100" },
          { name: "auth", type: "string", required: false, default: "off", enum: ["off", "token"] },
        ],
      },
      {
        id: "ci-go",
        version: "0.4.0",
        description: "A check workflow: generate, lint, typecheck, build and test.",
        source: "surface",
        repo: "hollis-labs/surface",
        path: "packs/ci-go",
        ref: "v0.27.3",
        layer_only: true,
        composes: [],
        inputs: [{ name: "go_version", type: "string", required: false, default: "1.26" }],
      },
      {
        id: "folio-site",
        version: "0.9.1",
        description: "A static site from Markdown, with a desk to edit it.",
        source: "folio",
        repo: "hollis-labs/folio",
        path: "presets/site",
        ref: "v0.9.1",
        layer_only: false,
        composes: ["desk-app"],
        inputs: [
          { name: "site", type: "string", required: true },
          { name: "theme", type: "string", required: false, default: "plain", enum: ["plain", "journal"] },
          { name: "drafts", type: "bool", required: false, default: false },
        ],
      },
    ],
    errors: ["hollis-labs/folio presets/legacy: no preset.yaml"],
  }
  return { catalog, state: { built_at: catalog.generated_at, stale: false, refreshing: false } }
}

const DIFF = `diff --git a/go.mod b/go.mod
index 3c1e2d4..9a7b0f1 100644
--- a/go.mod
+++ b/go.mod
@@ -3,7 +3,7 @@ module example-org/notes-desk
 go 1.26

 require (
-\tgithub.com/hollis-labs/surface v0.26.0
+\tgithub.com/hollis-labs/surface v0.27.3
 \tgopkg.in/yaml.v3 v3.0.1
 )
diff --git a/package.json b/package.json
index 51d0a2e..e04c7b9 100644
--- a/package.json
+++ b/package.json
@@ -12,9 +12,9 @@
   "dependencies": {
-    "@hollis-labs/surface-page": "0.26.0",
+    "@hollis-labs/surface-page": "0.27.3",
     "react": "19.3.0",
     "react-dom": "19.3.0"
   },
   "devDependencies": {
-    "@hollis-labs/surface-ui": "0.26.0",
+    "@hollis-labs/surface-ui": "0.27.3",
     "typescript": "5.9.3"
   }
diff --git a/cmd/notes/surface.yaml b/cmd/notes/surface.yaml
index 7d2f6aa..b1e93c0 100644
--- a/cmd/notes/surface.yaml
+++ b/cmd/notes/surface.yaml
@@ -4,4 +4,5 @@ addr: 127.0.0.1:8140
 modules:
   - notes
   - files
   - journal
+  - terminal
diff --git a/ui.lock.json b/ui.lock.json
index 0b6c2f1..f3d81a9 100644
--- a/ui.lock.json
+++ b/ui.lock.json
@@ -1,5 +1,5 @@
 {
-  "ref": "v0.26.0",
+  "ref": "v0.27.3",
   "registry": "github.com/hollis-labs/surface/registry",
   "items": 58
 }
`

function readyPlan(): Plan {
  return {
    id: "pl-7f3a2c",
    app_key: "example-org/notes-desk:cmd/notes/surface.yaml",
    app_id: "notes-desk",
    repo: "example-org/notes-desk",
    path: "cmd/notes/surface.yaml",
    base_sha: "a41c9e07d3b25f6e8810c4d2e9f0b7a6c5d4e3f2",
    changes: [
      { kind: "set_line", surface: "v0.27.3" },
      { kind: "add_module", module: "terminal" },
    ],
    status: "ready",
    steps: [
      { name: "clone", cmd: "git clone --depth 1 example-org/notes-desk", status: "ok", took_ms: 1830 },
      {
        name: "move to the line",
        cmd: "go get github.com/hollis-labs/surface@v0.27.3 && npm install",
        status: "ok",
        took_ms: 14210,
        output_tail:
          "go: upgraded github.com/hollis-labs/surface v0.26.0 => v0.27.3\n\nadded 2 packages, changed 3 packages in 9s\nfound 0 vulnerabilities",
      },
      { name: "add module terminal", cmd: "edit cmd/notes/surface.yaml", status: "ok", took_ms: 4 },
      {
        name: "generate",
        cmd: "go tool surface generate -f cmd/notes/surface.yaml",
        status: "ok",
        took_ms: 2310,
        output_tail: "wrote cmd/notes/surface_wiring.go\nwrote web/src/generated/notes.ts",
      },
      { name: "sync components", cmd: "npx surface-ui sync", status: "ok", took_ms: 3120 },
    ],
    checks: [
      { name: "go build ./...", status: "ok" },
      { name: "go test ./...", status: "ok", detail: "12 packages" },
      { name: "npx tsc --noEmit", status: "ok" },
      { name: "npm run build", status: "ok" },
      { name: "surface-ui verify", status: "skipped", detail: "no ui.lock.json change to verify" },
    ],
    files: [
      { path: "go.mod", added: 1, removed: 1 },
      { path: "package.json", added: 2, removed: 2 },
      { path: "cmd/notes/surface.yaml", added: 1, removed: 0 },
      { path: "ui.lock.json", added: 1, removed: 1 },
    ],
    diff: DIFF,
    created_at: minutesAgo(6),
    started_at: minutesAgo(6),
    finished_at: minutesAgo(5),
    apply: { allowed: false, reason: "Only hollis-labs/manifold can be applied for now: this plan is a preview." },
  }
}

function runningPlan(): Plan {
  return {
    id: "pl-91be04",
    app_key: "hollis-labs/manifold:cmd/manifold/surface.yaml",
    app_id: "manifold",
    repo: "hollis-labs/manifold",
    path: "cmd/manifold/surface.yaml",
    base_sha: "63e1f438044ab3d4118293dac02281b8fb42f6f4",
    changes: [
      { kind: "add_module", module: "notes" },
      { kind: "set_field", field: "title", value: "Manifold, the App Manager" },
    ],
    status: "running",
    steps: [
      { name: "clone", cmd: "git clone --depth 1 hollis-labs/manifold", status: "ok", took_ms: 1210 },
      { name: "add module notes", cmd: "edit cmd/manifold/surface.yaml", status: "ok", took_ms: 3 },
      { name: "set title", cmd: "edit cmd/manifold/surface.yaml", status: "ok", took_ms: 2 },
      {
        name: "generate",
        cmd: "go tool surface generate -f cmd/manifold/surface.yaml",
        status: "running",
        output_tail: "go: downloading github.com/hollis-labs/surface v0.27.3",
      },
      { name: "build", cmd: "go build ./... && npm run build", status: "pending" },
    ],
    checks: [],
    files: [],
    diff: "",
    created_at: minutesAgo(1),
    started_at: minutesAgo(1),
    apply: { allowed: false, reason: "The plan is still running." },
  }
}

function appliedPlan(): Plan {
  return {
    id: "pl-2d5e88",
    app_key: "hollis-labs/manifold:cmd/manifold/surface.yaml",
    app_id: "manifold",
    repo: "hollis-labs/manifold",
    path: "cmd/manifold/surface.yaml",
    base_sha: "10d3e87b5a2f4c19e6d0b7a8c3f2e1d0a9b8c7d6",
    changes: [{ kind: "set_field", field: "addr", value: "127.0.0.1:8196" }],
    status: "applied",
    steps: [{ name: "set addr", cmd: "edit cmd/manifold/surface.yaml", status: "ok", took_ms: 2 }],
    checks: [{ name: "go build ./...", status: "ok" }],
    files: [{ path: "cmd/manifold/surface.yaml", added: 1, removed: 1 }],
    diff: "",
    created_at: minutesAgo(3 * 1440),
    started_at: minutesAgo(3 * 1440),
    finished_at: minutesAgo(3 * 1440 - 1),
    apply: {
      allowed: false,
      reason: "Already applied.",
      branch: "manifold/pl-2d5e88",
      pr_url: "https://github.com/hollis-labs/manifold/pulls",
    },
  }
}

const plans = new Map<string, Plan>()
function seed() {
  if (plans.size) return
  for (const p of [runningPlan(), readyPlan(), appliedPlan()]) plans.set(p.id, p)
}

export function fixturePlans(): { plans: Plan[] } {
  seed()
  return { plans: [...plans.values()].map((p) => ({ ...p, diff: "" })) }
}

export function fixturePlan(id: string): Plan {
  seed()
  const p = plans.get(id)
  if (!p) throw new Error(`no plan ${id}`)
  return p
}

/** A new plan, as POST /plans answers: queued, with nothing run yet. */
export function fixtureCreatePlan(body: { app: string; changes: Change[] }): Plan {
  seed()
  const a = fixtureSnapshot().inventory?.apps.find((x) => x.key === body.app)
  const id = `pl-${Math.random().toString(16).slice(2, 8)}`
  const plan: Plan = {
    id,
    app_key: body.app,
    app_id: a?.id ?? body.app,
    repo: a?.repo ?? "",
    path: a?.path ?? "",
    base_sha: a?.head_sha ?? "",
    changes: body.changes,
    status: "queued",
    steps: [],
    checks: [],
    files: [],
    diff: "",
    created_at: new Date().toISOString(),
    apply: { allowed: false, reason: "The plan has not run yet." },
  }
  plans.set(id, plan)
  return plan
}

export function fixtureApply(id: string): Plan {
  const p = fixturePlan(id)
  if (!p.apply.allowed) throw new Error(p.apply.reason || "not allowed")
  return p
}

const NAME_PATTERN = "^[a-z][a-z0-9-]*$"
/** surface-desk's repo_name is an app id `surface generate` accepts: at most 40 characters. */
const APP_ID_PATTERN = "^[a-z][a-z0-9-]{0,39}$"
const TITLE_PATTERN = "^[^\\x00-\\x1f\\x7f]*$"
const VERSION_PATTERN = "^[0-9]+\\.[0-9]+\\.[0-9]+(-[0-9A-Za-z]+([.-][0-9A-Za-z]+)*)?$"

function commonInputs(kind: string, what: string, namePattern = NAME_PATTERN): NewAppInput[] {
  return [
    { name: "kind", type: "enum", required: false, default: kind, enum: [kind] },
    {
      name: "repo_name",
      type: "string",
      required: true,
      description: `${what} (lowercase, hyphens allowed)`,
      pattern: namePattern,
    },
    {
      name: "title",
      type: "string",
      required: false,
      default: "",
      description: "How a person reads the app's name (default from repo_name)",
      pattern: TITLE_PATTERN,
    },
    {
      name: "surface_version",
      type: "string",
      required: false,
      default: "0.27.6",
      description: "The Surface release. The registry is read at the tag v<this>",
      pattern: VERSION_PATTERN,
    },
  ]
}

/** GET /newapp/presets: Surface's two presets that start an app. */
export function fixtureNewAppPresets(): { presets: NewAppPreset[] } {
  return {
    presets: [
      {
        id: "surface-desk",
        source: "surface",
        version: "0.2.0",
        description:
          "A Surface desk app: a Go server on github.com/hollis-labs/surface and its page on @hollis-labs/surface-page (windows, the agent panel, cards), with a starter module",
        desk: true,
        inputs: [
          ...commonInputs("desk", "Repository, binary and app name", APP_ID_PATTERN),
          {
            name: "github_owner",
            type: "string",
            required: false,
            default: "example-org",
            description: "GitHub owner, for the Go module path github.com/<owner>/<repo_name>",
            pattern: "^[A-Za-z0-9][A-Za-z0-9-]*$",
          },
          {
            name: "port",
            type: "string",
            required: false,
            default: "8300",
            description: "The server's loopback port",
            pattern: "^[0-9]{4,5}$",
          },
        ],
      },
      {
        id: "surface-app",
        source: "surface",
        version: "0.1.0",
        description:
          "A web app on Surface's interface: the @surface registry at a pinned tag, the theme, the frame and a starter view, lint and ui verify",
        desk: false,
        inputs: commonInputs("plain", "Repository and package name"),
      },
    ],
  }
}

/** The tree surface-desk renders, by path ("<name>" is repo_name), size and the preset that wrote it. */
const DESK_TREE: [string, number, string][] = [
  [".folio.yaml", 4134, "folio"],
  [".github/workflows/ci.yml", 1101, "surface-ui"],
  [".gitignore", 319, "surface-ui"],
  ["AGENTS.md", 4389, "surface-ui"],
  ["Makefile", 2578, "surface-ui"],
  ["README.md", 1426, "surface-ui"],
  ["biome.json", 1671, "surface-ui"],
  ["cmd/<name>/main.go", 515, "surface-desk"],
  ["cmd/<name>/substrate.yaml", 508, "surface-desk"],
  ["cmd/<name>/substrate_wiring.go", 762, "surface-desk"],
  ["cmd/<name>/surface.yaml", 637, "surface-desk"],
  ["cmd/<name>/surface_wiring.go", 288, "surface-desk"],
  ["cmd/<name>/webui/dist/.gitkeep", 0, "surface-desk"],
  ["cmd/<name>/webui/embed.go", 559, "surface-desk"],
  ["go.mod", 406, "surface-desk"],
  ["index.html", 291, "surface-ui"],
  ["modules/start/start.go", 1627, "surface-desk"],
  ["modules/start/start_test.go", 422, "surface-desk"],
  ["modules/start/web/index.tsx", 1263, "surface-desk"],
  ["package.json", 1308, "surface-ui"],
  ["src/index.css", 1018, "surface-ui"],
  ["src/main.tsx", 522, "surface-desk"],
  ["tsconfig.json", 510, "surface-ui"],
  ["ui.lock.json", 170, "surface-ui"],
  ["vite.config.ts", 1856, "surface-ui"],
  ["web/src/generated/<name>.ts", 296, "surface-desk"],
]

function deskContent(path: string, v: Record<string, unknown>): string | undefined {
  const name = String(v.repo_name)
  const title = String(v.title || name.charAt(0).toUpperCase() + name.slice(1))
  switch (path) {
    case `cmd/${name}/surface.yaml`:
      return [
        `# ${title}: a Surface desk app. This file is the app: its name, where it listens and`,
        "# the modules it is made of, in start order.",
        "#",
        `# Everything else in cmd/${name}, and the page's module list`,
        `# (web/src/generated/${name}.ts), is generated from it. After editing it:`,
        `#   go tool surface generate -f cmd/${name}/surface.yaml   (make generate)`,
        `app: ${name}`,
        `title: ${JSON.stringify(title)}`,
        `addr: 127.0.0.1:${v.port}`,
        "modules:",
        "  - start",
        "",
      ].join("\n")
    case "go.mod":
      return `module github.com/${v.github_owner}/${name}\n\ngo 1.26\n\nrequire github.com/hollis-labs/surface v${v.surface_version}\n`
    case `cmd/${name}/webui/dist/.gitkeep`:
      return ""
    default:
      return path.endsWith(".md") ? `# ${title}\n\n(The fixture keeps only a few files' contents.)\n` : undefined
  }
}

function inputError(field: string, error: string): ApiError {
  return new ApiError(error, 400, { field, error })
}

/** POST /newapp/preview: surface-desk's tree for the inputs, or a 400 naming the input at fault. */
export function fixtureNewAppPreview(req: NewAppRequest): NewAppPreview {
  const preset = fixtureNewAppPresets().presets.find((p) => p.id === req.preset)
  if (!preset) throw inputError("preset", `no preset "${req.preset}" that starts a Manifold app`)
  const v: Record<string, unknown> = {}
  for (const i of preset.inputs) {
    const given = req.inputs[i.name]
    if (given === undefined || given === null) {
      if (i.default !== undefined) v[i.name] = i.default
      else if (i.required) throw inputError(i.name, `input "${i.name}" is required: ${i.description ?? ""}`)
      continue
    }
    if (i.pattern && typeof given === "string" && !new RegExp(i.pattern).test(given))
      throw inputError(i.name, `input "${i.name}" value "${given}" does not match ${i.pattern}`)
    v[i.name] = given
  }
  const name = String(v.repo_name)
  const files: NewAppFile[] = DESK_TREE.map(([p, size, layer]) => {
    const path = p.replace("<name>", name)
    const content = deskContent(path, v)
    return { path, size, mode: "0644", text: true, layer, content: content ?? `(fixture: ${path} is not kept)\n` }
  })
  return {
    preset: preset.id,
    source: preset.source,
    version: preset.version,
    inputs: v,
    files,
    tree_summary: { files: files.length, bytes: files.reduce((n, f) => n + f.size, 0) },
    warnings: [],
    errors: [],
    next_steps: [
      `folio new ${preset.id} ${name} --non-interactive --yes --input repo_name=${name}`,
      `cd ${name} && git init`,
      `make setup   # npm install, the registry components, go mod tidy, go tool surface generate -f cmd/${name}/surface.yaml`,
      "git add -A   # make check's generate-check fails on generated files git does not track",
      "make check",
      `git commit -m 'Scaffold with folio ${preset.id}'`,
    ],
  }
}

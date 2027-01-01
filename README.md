# Manifold

Manifold supplies the framework CLI, generation, discovery, inventory and preview
libraries. Apps and authoring hosts use these directly. No separate service
or second control plane is required; the Fleet view in Manifold Studio reads the same inventory. Use `appreview.PreviewTools` to expose
the same read-only preview to an embedded agent without registering another desk.

The compatibility desk finds apps by `manifold.yaml` (preferred) or
legacy `surface.yaml`, and shows their modules, pins and drift from the current Surface
release, with CI, open pull requests and what its running instances report.

The Apps and drift inventory is read-only.

A Surface desk app on Surface v0.42.0: a Go server (`github.com/hollis-labs/surface`) and its page
(`@hollis-labs/surface-page`), with one module of its own, `manifold`. It was scaffolded with Folio's
`surface-desk` preset (`.folio.yaml`) and is wired from `cmd/manifold/manifold.yaml`.

## Start here: local app work

For an app checkout, read its authored AGENTS/README, manifest and runtime/tool pins first.
App-owned modules and composition stay in the app; the selected SDK and independent Manifold
tool need no coordinated upgrade for a feature within their contracts.

A CLI version advertising these commands provides local discovery and factory preview:

```sh
manifold inspect -f cmd/myapp/manifold.yaml --json
manifold preview --list --json
manifold preview --preset manifold-desk --input repo_name=my-app --input shared_modules=notes --json
```

In an external app, invoke the selected isolated tool from the app root with
`GOWORK=off go tool -modfile=tools/go.mod manifold` followed by those arguments.
Inspect is offline/read-only; preview renders removed temporary scratch and returns creation
steps rather than executing them. Tool compilation/download is a separate preparation step.
A partial report is not a passed check. Use `manifold help`/`--help` for preboot and forwarded
commands, and [local discovery](discovery/README.md) for report fields, selected-release docs,
unknowns, bootstrap and distinct fleet/live-app modes. Older tool pins require capability
checks and fallback to the app's authored inputs, not an assumed upgrade.

Follow reviewed preview steps through the real Folio CLI/preset pack, then the app's normal
setup/generate/UI/check workflow. The maintained desk, plain web and Folio service presets
serve different app shapes. Existing apps adopt guidance deliberately, preserving authored
instructions, policy and independent release cadence.

## Discover a service

Run `manifold connections discover "$SERVICE_BASE_URL"` to print a configured service’s public descriptor as JSON. Set the URL to the service base, including its mount path. The reader fetches `.well-known/service.json` under that path. Go apps can call `connections.Discover(ctx, serviceBase)` from `github.com/hollis-labs/manifold/connections`. The result includes the advertised audience, service URLs, scope descriptions and default selections, and OpenAPI location (which may be empty). Discovery performs one read and does not create a grant or save a connection.

## What it shows

- **Apps** (`manifold`): every repository in hollis-labs, hollis-skunkworks and hollis-projects with a
  `manifold.yaml`, or a legacy `surface.yaml`. For each: its Surface pins (the Go module, every `@hollis-labs/surface-*` package and the
  `ui.lock.json` ref), its Substrate pin, its drift from the current Surface release (`current`, `behind`
  by so many minors, patches and releases, `incoherent` when the pins disagree, `unknown`), CI on the
  default branch, open pull requests and what its running instances report. hollis-labs/surface's own
  `examples/demo` is listed as a `framework-example`.
- **App** (`manifold.app`, or a row clicked in Apps): one app's modules and where each comes from, every pin
  with its file, deploy targets from `deploy.yaml`, CI and each instance's `/api/version` (revision,
  modified, Surface Go and page versions, theme hash, and whether it runs the default-branch head).
- **Agent tools**, both `read`: `manifold_apps` and `manifold_app` (an app id, a repository or a key).
  The command `manifold.open` opens Apps, or one app with `{app: ...}`.
- **Shape** (a column of Apps, and the findings in App): each app's conformance, `manifold check` run on the
  files read over the GitHub API. The status is `ok`, `warn`, `incomplete` or `error`. Each finding includes its check id and message.
  When inventory cannot read the selected catalog, it still checks core and local stores. A missing backup is an
  error. Otherwise, unresolved catalog coverage shows as incomplete. Run `manifold check` in a checkout to resolve the pinned sources.
  `generated.current` is not run there (it needs a clone and the Go toolchain); the app's CI runs it.
  Source-dependent metadata is reported as unknown when a checkout is unavailable.
- **Unmanaged** (under Apps): repositories that look like Manifold apps but have no manifest, each with why.
  The signs are Surface's: Surface in go.mod and a main package importing `github.com/hollis-labs/surface/app`;
  a `.folio.yaml` from a `surface-*` or `manifold-*` preset; a package.json depending on
  `@hollis-labs/surface-page`. A `fleet-deploy/v1` deploy.yaml is listed as supporting evidence after a sign,
  never alone: ordinary services deploy the same way. Running Cerberus apps with no manifest are listed too.
- **CLI**: local `manifold inspect [-f path] [--json]` and `manifold preview` discovery;
  optional fleet `manifold apps [--json]` and `manifold drift [--json]`; `manifold generate [-f path] [--install-ui]`
  and `manifold check [-f path] [--json] [--no-generate]`. See `manifold help` and each command's help.
- **Apps are found by their manifest**: `manifold.yaml` (preferred), or `surface.yaml` for an app that has
  not moved yet. Each app records which one it was found by (`manifest`).

The inventory only reads. The current line comes from the Go proxy and npm. Results are kept in memory for five
minutes; Refresh reads everything again.

### GitHub tokens

| Setting | Tokens used |
|---|---|
| `MANIFOLD_GITHUB_TOKEN_DIR` set (how the service runs) | The token for org `X` is the trimmed content of `$MANIFOLD_GITHUB_TOKEN_DIR/X`, one file per org (`hollis-labs`, `hollis-skunkworks`, `hollis-projects`). Nothing else: never `GITHUB_TOKEN`, never `gh auth token` |
| Not set (local development) | `GITHUB_TOKEN`, else what `gh auth token` prints, for every org; without either, unauthenticated (public repositories only) |

With the directory set:

- **Read on every build.** The files are read when an inventory is built (the first view, a refresh, or the
  next request after the five-minute cache expires) and dropped when the build ends. A token is never kept
  between builds, so a file replaced by renaming a new one into place is picked up on the next build.
- **Fails closed per org.** A file that is missing, unreadable, empty or holds more than one token stops that
  org: none of its calls are made, and the notes under Apps say which file and why (the content is never
  shown). The other orgs are still read. With no usable token at all, the inventory is an error.
- **Scopes.** Listing and reading repositories needs contents and metadata read; the CI column needs actions
  read and the PR count pull requests read. Without them those columns show the error instead.

Tokens are never logged or printed: any token text is replaced with `[redacted]` in every error the
inventory carries.

Running instances come from Cerberus resources, with the instances file as overrides. Each running one is
asked for `/api/version` with a 5 s timeout.

| Setting | What it is |
|---|---|
| `MANIFOLD_CERBERUS_LIST` | A command that prints the Cerberus resources as JSON, run without a shell (`cerberus resource list -o json`): their ids, status, URLs and tags |
| `MANIFOLD_CERBERUS_PROJECTS` | Glob patterns of Cerberus project files (`cerberus-project/v1`), separated by `:`; a leading `~/` is the home directory. They give each resource's command, so its binary's name |
| `MANIFOLD_CERBERUS_TAG` | The tag of a resource that runs a Manifold app (default `surface`) |
| `MANIFOLD_INSTANCES` | The instances file (default `~/.config/manifold/instances.yaml`), as in `instances.example.yaml` |

With neither Cerberus setting, no resources are read. A resource is an app's instance when a target of the
app's deploy.yaml restarts it (`restart: [{via: cerberus, resource: <id>}]`), else when it runs a binary the
deploy.yaml installs (or one named for the app), else when its id is the deploy.yaml app or the app's id. A
running resource that matches no app is listed as "no manifest" only when it is known to run a Surface app:
its binary or id is an unmanaged repository's name, or it has the tag and its `/api/version` reports a
Surface Go version. Plain services are left out. An entry of the instances file with a resource's name or
URL replaces it.

## Conformance: `manifold check`

`manifold check` (package `conformance/`) checks the app in the current directory (`cmd/*/manifold.yaml`,
else `cmd/*/surface.yaml`, or `-f`). It exits 1 when a check finds an error; warnings pass.

| Check | Error | Warning |
|---|---|---|
| `manifest.present` | no manifest | |
| `manifest.file` | | the app has only a surface.yaml |
| `manifest.valid` | it does not parse strictly, or its module set does not expand | |
| `modules.reasons` | `core: none` or a `remove:` entry without a reason | |
| `auth.reason` | `auth: off` without a reason | |
| `modules.resolve` | a module cannot be resolved from the app or its selected shared sources, or an on-disk selected source cannot be read | a selected source cannot be inspected without a checkout |
| `views.known` | | selected module or SDK core views cannot be read, including unsupported computed metadata |
| `views.exist` | home, a menu item or pin, or a dev_only view is no view of the app | the same, when selected module or SDK core views are unknown |
| `web.entry` | an app module with views has no `modules/<id>/web/index.tsx` | it names its page with `web:` |
| `generated.current` | generating again (into a scratch copy) changes a committed file | the files come from surface.yaml, not manifold.yaml |
| `pins.exact` | an npm range, or the Go module, the npm packages and the ui.lock.json ref on different versions | every pin is a pre-release; go.mod replaces Surface |
| `deploy.stores` | a deploy.yaml target does not back up, in a `sqlite_backup` preflight, Surface's `surface.db`, the embedded agent's `chat.db` and `agents/<app>/nanite.db` (expected always: the repository cannot show whether a model is configured, and fleet-install skips a missing file), or a module store (`modules/<id>/<id>.db`) | shared store coverage is incomplete when the catalog is unavailable |
| `kinds.core` | | a core module declares no item kind (`Manifest.Kinds`) |

Views and stores come from the checked app's selected source: the collection catalog identifies
packages, and their Go manifests provide the metadata. Older apps resolve their own SDK module
tree. The CLI's embedded collection snapshot is for browsing, never conformance authority.
Unavailable source checkouts and unsupported computed metadata are reported as unknown.

The library is `inventory/` (`github.com/hollis-labs/manifold/inventory`), importable on its own.
`MANIFOLD_LIVE=1 go test ./inventory -run Live` (`make live`) runs it against GitHub for real.

## Set up

Needs Node 24 and Go (the version in `go.mod`).

```sh
make setup    # npm install, download Go dependencies, generate and install the selected registry closure
make check    # generate-check, pins-check, ui-verify, lint, typecheck, build, go vet, go test -race, go build, scan
```

Review and commit setup changes to `package-lock.json`, `ui.lock.json`, `src/components/`, `go.sum` and
the generated files under `cmd/manifold` and `web/src/generated`. CI installs the lockfile, checks
generation and verifies the installed registry copies.

## Run

```sh
make serve    # builds the page and bin/manifold, serves http://127.0.0.1:8196 (data in .data/)
npm run dev   # the page with hot reload against that server
```

The agent panel says what it needs when no model is configured; `docs/agent.md` in the Surface repository covers it.

## Fleet build and deploy

- **`.github/workflows/build.yml`** builds `manifold` with the page embedded, using Substrate's
  `go-app-build` at the workflow's pinned ref. It runs on the build runner, on a push to `main` or
  by hand, and never on a pull request: this repository is public.
  - The page is built to the absolute path `$PWD/cmd/manifold/webui/dist` (`SURFACE_OUT`), where the binary
    embeds it.
  - The workflow artifact carries `deploy.yaml`.
- **`deploy.yaml`** (fleet-deploy/v1) has one target, `linux-manifold`:
  - installs under `~/.local/share/fleet/releases/manifold`, linked as `~/.local/bin/manifold`;
  - restarts through the Cerberus resource `manifold`;
  - checks `http://127.0.0.1:8196/healthz`.
  - backs up Surface's core and embedded-agent databases, plus the identity signing and operator keys,
    before installation; missing files are skipped. The module's inventory JSON is a rebuildable cache.
- **Deploy:** `fleet-install deploy manifold --run <build run id> --repo hollis-labs/manifold --target linux-manifold`.
- **Check the page itself**, not only `/healthz`: a binary built without its page still answers health checks.

## Layout

| Path | What |
|---|---|
| `cmd/manifold/manifold.yaml` | The single app composition authority (`core: none`, own `manifold` module, identity auth and home). Make and CI use the checkout's CLI to generate Go, web and the portable source declaration |
| `scripts/module-sources.ts` | Resolves the generated declaration against the app's readonly Go graph for the released Surface Vite API and normal TypeScript checking |
| `cmd/manifold/cli.go`, `generate.go`, `check.go` | `manifold apps`, `manifold drift`, `manifold generate` and `manifold check` |
| `manifest/` | The app manifest `manifold.yaml`: its strict parser, `manifold.schema.json` for editors, the module set's expansion against the core set, module source resolution, and the call to Surface's generator |
| `modules/core.yaml` | Manifold's core module set, in start order |
| `modules/manifold/` | The module: Go (manifest, routes, tools) and its views in `web/` |
| `inventory/` | The library: discovery, parsing, the line, drift, CI, instances, the cache |
| `src/` | The page: `main.tsx`, the stylesheet and the installed registry components |

## The app manifest: manifold.yaml

`cmd/<app>/manifold.yaml` describes a Manifold app. `manifold generate` (with no `-f`, the one
`cmd/*/manifold.yaml`, else the one `cmd/*/surface.yaml`) reads it and writes the app's generated files
through Surface's generator. Unknown keys are errors; `manifest/manifold.schema.json` is the schema for
editors (`# yaml-language-server: $schema=...`).

```yaml
app: studio
title: Studio
addr: 127.0.0.1:8191
auth: identity            # or explicit off with reason:; omitted auth currently defaults to off
home: assets              # the view opened on an empty desk
modules:
  core: default           # Manifold's core set (modules/core.yaml), or none with reason:
  add: [media, assets, {id: tool, import: example.com/tool, web: "@tool/web"}]
  remove:
    - {id: terminal, reason: not a developer app}
menu:
  groups: [{id: create, title: Create, order: 10}]
  items: [{view: media, group: create, order: 10}, {view: notes, hidden: true}]
  pins: [{view: align, icon: target, label: Align}]
dev_only: [surface.gallery]
log: {level: info}
```

- **The module set** is the core set (or none), then `add` in order, minus `remove`. Removing a module that
  is not in the set, adding one the core set has, and `remove`, `core: none` or `auth: off` without a
  reason are errors. A core module marked `available: false` in `core.yaml` (capture, for now) is skipped
  with a warning.
- **Where a module comes from:** the app's own `modules/<id>` first, then the shared module trees in
  the app-selected collection (legacy pre-v0.29 apps retain their SDK tree). An explicit
  `sources`, `import` or `web` declaration wins.
- **surface.yaml** is still read, with a deprecation warning: its modules become `core: none` plus `add`.

`manifold generate` resolves both app-owned modules and published collection modules.
Go, generated web, Vite and registry installation share its portable source declaration.

## How the interface is built

Read `AGENTS.md`. In short: views are made from the installed `@surface` components, a look is changed in the Surface
registry and synced here, and `npx surface-ui verify` and lint enforce it. The full guide is `docs/gui.md` in
github.com/hollis-labs/surface.

### Published module sources

Manifold uses Surface v0.42.0 and the published `manifold-modules` v0.13.0 collection.
Its own composition remains one app-owned module. The collection's generated catalog
drives reusable-module discovery and catalog enrichment, without a live Registry service.
See [app-selected sources and tools](manifest/README.md) for external app adoption, independent
tool/runtime pins, and the production web configuration. Existing legacy app manifests remain readable.
Platform pins are checked against the app-selected Substrate BOM with `make pins-check`;
there is no second platform pin list in this repository.

## Releasing the CLI

Run `make check`, the supported SDK compatibility and published-collection integration
proofs, and `govulncheck ./...` on the exact clean commit. Reconcile the changelog
and acted-on instructions, merge the reviewed change, and tag the verified main
commit with an immutable Go version (`vX.Y.Z`). Push the tag and verify it from a
fresh tool module before directing other apps to that version. App runtime pins
remain independent of the CLI's SDK. This publishes a tool; it does not deploy an
app, switch active seats or complete source deprecation/removal and live ownership cutover.

## Folio and desk presets

`folio/` and `scaffolding/` are independent Go modules imported with history for
Manifold’s tooling cutover. The renderer and generic presets live in `folio`;
maintained desk and preserved legacy templates live in `scaffolding`.
The factory consumes published `github.com/hollis-labs/manifold/folio v0.1.0`
and `github.com/hollis-labs/manifold/scaffolding v0.2.0`.

The New app UI and `manifold_new_app_preview` tool preview the compiled release's
presets; they do not create a repository. `manifold-desk` is preferred for a new
desk, with identity enabled, an app-owned starter and explicit optional collection
selection. Its supported SDK is 0.42.0; the legacy `surface-desk` and `surface-app`
keep their compatible 0.28.9 defaults. Legacy presets retain explicit version choices.

For `manifold-desk`, omit version inputs. The preview's `release` identifies
the producing CLI, preset pack, Folio, Surface, Substrate, Go floor and optional
collection. A conflicting override fails before rendering. The published CLI
and hosts importing the same tagged library select that CLI in a separate tools
module. An untagged local checkout falls back to the previously tested tool.
Run the returned steps in order, stopping before the reviewed commit. Inspect
the result from the app root with
`GOWORK=off go tool -modfile=tools/go.mod manifold inspect -f cmd/my-app/manifold.yaml --json`
using the rendered app name. Review local overrides before changing a source.

Follow the preview's commands to clone the exact `scaffolding/v0.2.0` pack and
create local files using the destination Folio CLI. There is no `manifold new`
command. The app then uses `make setup`, `make check` and its independently pinned
Manifold generator. This source integration does not itself prove a newly published
root factory release or complete source/seat/deployment cutover.
See [the pack's cutover steps](scaffolding/README.md#release-dependent-cutover).

From the repository root:

```sh
go run ./cmd/manifold pins check
go run ./cmd/manifold pins sync  # repair mirrors from the pinned Substrate BOM
make folio-check
make scaffolding-check
```

`pins` reads `bom/bom.yaml` from the exact Substrate requirement in this root’s
`go.mod`, through Substrate’s BOM API. It rejects a replaced Substrate requirement.
The BOM remains the only authored Go-floor/CI pin authority; generated mirrors
and preset consumers are checked, not a second hand-maintained version list.
`folio-check` also runs the real pinned Substrate integration harness. The
Surface pack’s full published-consumer acceptance is
`cd scaffolding && FOLIO_SURFACE_ACCEPTANCE=all go test -run TestSurfacePresets_Acceptance -count=1 -v .`.
This preservation check is separate from the release-dependent new-app milestone.


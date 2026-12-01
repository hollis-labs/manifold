# Manifold

The Manifold App Manager: a Surface desk app that finds every Manifold app (any repository with a
`surface.yaml`) and shows its modules, its pins and how far it has drifted from the current Surface
release, with CI, open pull requests and what its running instances report.

Work in progress. The first slice, "Apps and drift", is read-only.

A Surface desk app on Surface v0.27.3: a Go server (`github.com/hollis-labs/surface`) and its page
(`@hollis-labs/surface-page`), with one module of its own, `manifold`. It was scaffolded with Folio's
`surface-desk` preset (`.folio.yaml`) and is wired from `cmd/manifold/surface.yaml`.

## What it shows

- **Apps** (`manifold`): every repository in hollis-labs, hollis-skunkworks and hollis-projects with a
  `surface.yaml`. For each: its Surface pins (the Go module, every `@hollis-labs/surface-*` package and the
  `ui.lock.json` ref), its Substrate pin, its drift from the current Surface release (`current`, `behind`
  by so many minors, patches and releases, `incoherent` when the pins disagree, `unknown`), CI on the
  default branch, open pull requests and what its running instances report. hollis-labs/surface's own
  `examples/demo` is listed as a `framework-example`.
- **App** (`manifold.app`, or a row clicked in Apps): one app's modules and where each comes from, every pin
  with its file, deploy targets from `deploy.yaml`, CI and each instance's `/api/version` (revision,
  modified, Surface Go and page versions, theme hash, and whether it runs the default-branch head).
- **Agent tools**, both `read`: `manifold_apps` and `manifold_app` (an app id, a repository or a key).
  The command `manifold.open` opens Apps, or one app with `{app: ...}`.
- **CLI**: `manifold apps [--json]`, `manifold drift [--json]` and `manifold generate [-f path]`.
- **Apps are found by their manifest**: `manifold.yaml` (preferred), or `surface.yaml` for an app that has
  not moved yet. Each app records which one it was found by (`manifest`).

It only reads. The current line comes from the Go proxy and npm. Results are kept in memory for five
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

Running instances are optional: list them in `~/.config/manifold/instances.yaml` (or a file named by
`MANIFOLD_INSTANCES`) as in `instances.example.yaml`. Each is asked for `/api/version` with a 5 s timeout.

The library is `inventory/` (`github.com/hollis-labs/manifold/inventory`), importable on its own.
`MANIFOLD_LIVE=1 go test ./inventory -run Live` (`make live`) runs it against GitHub for real.

## Set up

Needs Node 24 and Go (the version in `go.mod`).

```sh
make setup    # npm install, then the components from the registry at v0.27.3, then go mod tidy
make check    # generate-check, ui-verify, lint, typecheck, build, go vet, go test -race, go build, scan
```

Commit what `make setup` wrote: `package-lock.json`, `ui.lock.json` and `src/components/`, `go.sum`. CI runs
`npm ci` and `npx surface-ui verify`, so it needs them.

## Run

```sh
make serve    # builds the page and bin/manifold, serves http://127.0.0.1:8196 (data in .data/)
npm run dev   # the page with hot reload against that server
```

The agent panel says what it needs when no model is configured; `docs/agent.md` in the Surface repository covers it.

## Fleet build and deploy

- **`.github/workflows/build.yml`** builds `manifold` with the page embedded, using Substrate's
  `go-app-build` at the same pinned commit as Basalisk. It runs on the build runner, on a push to `main` or
  by hand, and never on a pull request: this repository is public.
  - The page is built to the absolute path `$PWD/cmd/manifold/webui/dist` (`SURFACE_OUT`), where the binary
    embeds it.
  - The workflow artifact carries `deploy.yaml`.
- **`deploy.yaml`** (fleet-deploy/v1) has one target, `linux-manifold`:
  - installs under `~/.local/share/fleet/releases/manifold`, linked as `~/.local/bin/manifold`;
  - restarts through the Cerberus resource `manifold`;
  - checks `http://127.0.0.1:8196/healthz`.
  - There's no preflight: the module keeps no data.
- **Deploy:** `fleet-install deploy manifold --run <build run id> --repo hollis-labs/manifold --target linux-manifold`.
- **Check the page itself**, not only `/healthz`: a binary built without its page still answers health checks.

## Layout

| Path | What |
|---|---|
| `cmd/manifold/surface.yaml` | The app: its id, title, address and modules. Everything else in `cmd/manifold` is generated from it (`make generate`), and so is `web/src/generated/manifold.ts`, the page's module list |
| `cmd/manifold/manifold.yaml` | The same app as Manifold's app manifest (`core: none`, with its reason, plus `manifold`; home `manifold`). `manifold generate` reads it; until the switch, `make generate` and CI still generate from `surface.yaml` |
| `cmd/manifold/cli.go`, `generate.go` | `manifold apps`, `manifold drift` and `manifold generate` |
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
auth: identity            # or off, with reason: (not set means off until accounts become the default)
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
  `manifest.SharedModules` (Surface's modules today). An `import` or `web` in `add` wins.
- **surface.yaml** is still read, with a deprecation warning: its modules become `core: none` plus `add`.

`surface generate` resolves the views of this repository's own modules and of Surface's, which is why
the module lives here for now rather than in a repository of its own.

## How the interface is built

Read `AGENTS.md`. In short: views are made from the installed `@surface` components, a look is changed in the Surface
registry and synced here, and `npx surface-ui verify` and lint enforce it. The full guide is `docs/gui.md` in
github.com/hollis-labs/surface.

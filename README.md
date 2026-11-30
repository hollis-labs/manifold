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
- **CLI**: `manifold apps [--json]` and `manifold drift [--json]`.

It only reads. GitHub is reached with `GITHUB_TOKEN`, else `gh auth token`; the current line comes from
the Go proxy and npm. Results are kept in memory for five minutes; Refresh reads everything again.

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

## Layout

| Path | What |
|---|---|
| `cmd/manifold/surface.yaml` | The app: its id, title, address and modules. Everything else in `cmd/manifold` is generated from it (`make generate`), and so is `web/src/generated/manifold.ts`, the page's module list |
| `cmd/manifold/cli.go` | `manifold apps` and `manifold drift` |
| `modules/manifold/` | The module: Go (manifest, routes, tools) and its views in `web/` |
| `inventory/` | The library: discovery, parsing, the line, drift, CI, instances, the cache |
| `src/` | The page: `main.tsx`, the stylesheet and the installed registry components |

`surface generate` resolves the views of this repository's own modules and of Surface's, which is why
the module lives here for now rather than in a repository of its own.

## How the interface is built

Read `AGENTS.md`. In short: views are made from the installed `@surface` components, a look is changed in the Surface
registry and synced here, and `npx surface-ui verify` and lint enforce it. The full guide is `docs/gui.md` in
github.com/hollis-labs/surface.

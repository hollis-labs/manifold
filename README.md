# Manifold

The Manifold App Manager: a Surface desk app that finds every Manifold app (any repository with a
`surface.yaml`) and shows its modules, its pins and how far it has drifted from the current Surface
release, with CI, open pull requests and what its running instances report.

Work in progress. The first slice, "Apps and drift", is read-only.

A Surface desk app on Surface v0.27.3: a Go server (`github.com/hollis-labs/surface`) and its page
(`@hollis-labs/surface-page`).

## Set up

Needs Node 24 and Go (the version in `go.mod`).

```sh
make setup    # npm install, then the components from the registry at v0.27.3, then go mod tidy
make check    # ui-verify, lint, typecheck, build, go vet, go test, go build
```

Commit what `make setup` wrote: `package-lock.json`, `ui.lock.json` and `src/components/`, `go.sum`. CI runs
`npm ci` and `npx surface-ui verify`, so it needs them.

## Run

```sh
make serve    # builds the page and the binary, serves http://127.0.0.1:8196
npm run dev   # the page with hot reload against that server
```

The agent panel says what it needs when no model is configured; `docs/agent.md` in the Surface repository covers it.

## How the interface is built

Read `AGENTS.md`. In short: views are made from the installed `@surface` components, a look is changed in the Surface
registry and synced here, and `npx surface-ui verify` and lint enforce it. The full guide is `docs/gui.md` in
github.com/hollis-labs/surface.

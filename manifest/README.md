# App-selected sources and tooling

An app can explicitly choose shared module sources in `manifold.yaml`:

```yaml
app: desk
modules:
  core: none
  reason: this app selects its own modules
  sources:
    - module: github.com/hollis-labs/manifold-modules
      web_prefix: "@manifold/modules/"
      catalog: collection.json
  add: [notes, files]
```

The collection must already be required at a real, compatible version in the app's
`go.mod`. This declaration does not add or upgrade dependencies. Omitting `sources`
uses the collection for modern apps. Apps directly pinned below Surface v0.29.0 without a
collection requirement retain legacy Surface module discovery; `sources: []` allows only app-owned modules
and explicit imports. The app's `modules/<id>` wins over shared sources. Shared sources
are tried in declaration order. An explicit `import` or `web` still overrides resolution.

The catalog is read from the collection selected by the app's Go graph, including an
already downloaded module cache. Its minimal envelope is
`{surface, modules: [{id, package, web, registryItems}]}`. The existing catalog types
also support richer manifest metadata. The CLI's embedded catalog is not a fallback
for an explicit source. Conformance reads selected modules' Go manifests from that
same checkout for view and store checks.

Generation resolves one source declaration, uses its explicit module references for
Go and web generation, and writes `web/src/generated/<app>.sources.json`. The JSON
contains source module paths and web prefixes, resolved modules, and selected collection
registry requirements. It contains no machine paths. This app's `scripts/module-sources.ts`
resolves that declaration against the full readonly app graph. Vite passes the resolved entries
to Surface v0.29.0's `surfacePage({ moduleSources })`. Normal `npm run typecheck` uses the same
entries through a temporary, ignored config extending the app's `tsconfig.json`. External files
are checked at their real source paths against the app's installed SDK; no source copying or
ambient module declarations are used. App-owned `@/*` aliases remain intact.

After installing the app's npm dependencies, `manifold generate --install-ui` unions
selected collection requirements with the installed `@hollis-labs/surface-page`
package's `surface.registryItems` metadata. It invokes the app's `surface-ui add` for
those roots, letting that installer resolve transitive registry dependencies. It
never requests all registry items and does not remove existing installations. If a selected
registry item needs npm dependencies the app lacks, `surface-ui` prints their exact install
command; install those app dependencies before typechecking/building.
The registry location and version remain the app's `ui.lock.json` choices, including
a local registry. No running module Registry service is required.

Keep the CLI in a separate Go module. From the app root, after choosing an actual
published Manifold tool version in `MANIFOLD_TOOL_VERSION`:

```sh
mkdir -p tools
(cd tools && GOWORK=off go mod init example.com/desk/tools)
(cd tools && GOWORK=off go get -tool github.com/hollis-labs/manifold/cmd/manifold@"$MANIFOLD_TOOL_VERSION")
GOWORK=off go tool -modfile=tools/go.mod manifold generate
```

Keep `tools/go.mod` and `tools/go.sum` with the app. Do not add a Manifold tool requirement
to the app's root `go.mod`, and do not run generation from inside `tools`: source lookup
and generator subprocesses need the app root. The tool version, runtime SDK version,
and collection version are separate choices. The collection's runtime minimum must
still be compatible with the app's Go graph; Go's minimum version selection applies.
Check `go list -m all` and the selected `surface/app` package, not only a lazy single-module
query, when validating that a tool change leaves the runtime pin intact.

Generation uses the app-selected Surface engine. Releases with the `generate` package
run through a temporary adapter compiled in the app graph. Older releases use their
native Surface CLI. Those older engines reject `home`, `menu`, `dev_only`, and new bare
web aliases; compatible explicit relative web entries remain supported. An incompatible
request fails rather than changing the app's SDK pin or silently discarding metadata.

The opt-in behavioral proof builds disposable apps against real Go and page SDK pins,
uses an isolated tools module, builds Go binaries, typechecks generated web, and exercises
registry installation against a local fixture registry:

```sh
go test -tags=integration ./manifest -run TestIsolatedGeneratorCompatibility -count=1 -v
```

The test uses temporary replacements for the CLI under review and a representative
compatible collection. These fixtures are not adoption of a published collection.

Source inspection resolves the **full effective Go graph** in a disposable copy of the
app's modfiles with `-mod=readonly` and `GOWORK=off`. It cannot rewrite the app's pins or
checksums. If a collection requires a higher SDK than the direct pin and Go requires
modfile repair, checking fails with an explicit repair message. Make that dependency
choice separately and rerun; a lazy single-module lookup is not evidence of the runtime
selection. Dependencies must already be downloaded for source inspection.

Conformance reads literal core view IDs from the selected SDK's
`core/internal/kernel/builtin.go`. An unavailable or computed declaration is unknown,
not a fallback to the tool's builtins. A view moved to an optional module must be
contributed by a selected module. Local replacement roots may themselves be symlinks,
but selected catalogs, package entries, Go files and web entries must resolve inside
their declared source. Page registry metadata has the same package boundary.

External module views also need app-root **TypeScript** dependency resolution, separately
from Vite resolution. With `noEmit`, enable `allowImportingTsExtensions` for collection
source imports. This app's normal `tsconfig.json` retains `@/*`, maps the public
page SDK's declared type entry, and supplies app-root dependency/type fallbacks:

```json
"paths": {
  "@/*": ["./src/*"],
  "@hollis-labs/surface-page/sdk": ["./node_modules/@hollis-labs/surface-page/dist/types/sdk/index.d.ts"],
  "*": ["./node_modules/@types/*", "./node_modules/*"]
}
```

Merge these entries with an adopting app's existing aliases; do not replace those aliases.
The SDK entry is the type target advertised by the installed package's public `/sdk`
export. Verify that target when adopting a different release. The wildcard alone does
not resolve export-only subpaths from sources outside the app tree. The compatibility
proof now uses these production settings, including external React and SDK imports and
the app alias, and rejects an invalid SDK view definition. The published adoption proof also exercises actual collection sources through normal
TypeScript and Vite production commands.

Manifold's graph inspector, selected engine and nested generator commands share one Go
environment boundary: `GOWORK=off`, `GO111MODULE=on`, and a deliberate
`GOFLAGS=-mod=readonly`. Inherited tool flags (including `-modfile` and `-overlay`)
cannot redirect generation away from the inspected app graph. A nonempty GOFLAGS also
overrides flags persisted in Go's environment configuration. Ordinary environment,
toolchain/proxy/cache settings and explicit manifest/generation options are preserved.
Prepare required app dependencies explicitly before generation; Manifold does not use
an inherited `-mod=mod` permission to repair the app's pins. The explicit outer
`go tool -modfile=tools/go.mod manifold generate` invocation still builds Manifold from
its isolated tools module; its child generation commands use the app-root graph.

The producer-development workflow in this checkout intentionally uses `go run ./cmd/manifold`
for Make and CI. It does not bootstrap itself with a future tool tag. Consumers should select
a real published Manifold release after review; no release is created by these changes.

The modern integration test copies this app into a disposable directory, composes every
module in the published collection with the normal production configuration, then adds an
app-owned module and proves it reaches generated Go, web, and the built bundle without
changing dependency files:

```sh
go test -tags=integration ./manifest -run TestPublishedCollectionAdoption -count=1 -v
```

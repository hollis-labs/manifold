# Cutover and installed CLI verification

> Legacy app-ade, app-chat, app-dashboard, substrate-frontend and sysop-ui references below are historical. These scaffolds are retired; new UI apps use Surface.

The preset conversion is code and a local CLI replacement, not a live application migration.
Chrispian and the driver review and land the slices. No tag, release publication, service cutover,
Cerberus apply or fleet install is part of this completion assignment.

## Preserve existing projects

Existing `.folio.yaml` breadcrumbs remain untouched. Removed `chat-app`, `go-service-app`, Chimera
and pre-3.0 dashboard presets still fail explicitly with `preset_removed`. The retired frontend presets have no implicit replacement or migration. `folio sync` updates a project within its own preset, never across presets.

The optional user preset directory is read as before. Folio has no database or daemon to migrate.
Its new own `project.yaml` describes current behavior and does not install a runtime or policy gate.

## Installed CLI cutover (separate authorization)

Only after explicit installed-CLI cutover authorization and verified readiness, the driver selects the exact clean main SHA
and records it. Before replacing the executable, record the current PATH resolution, checksum and
`go version -m` output; copy the existing executable to a recoverable backup with its mode preserved.
Build `./cmd/folio` from the monorepo's `folio` module into a temporary file alongside the selected
PATH destination, verify it, then atomically replace the destination. Record the new checksum, source
SHA, version output and backup location in the task report. This does not create a release tag.

Use the installed executable to list presets and show `substrate-app`, `substrate-cli` and `substrate-service`.
Render a scratch project with current explicit framework/BOM inputs. Verify its descriptor, inspect
result, deployment preview and the explicit monorepo path/workflow behavior. The required-tool test suite
already builds and runs generated apps with identity/auth/isolation checks; do not apply a live service
just to prove the CLI replacement.

For rollback, restore the saved executable atomically and verify PATH resolution and checksum against
the recorded original. Generated projects are separate files and are not rolled back by replacing Folio.

## Release separately

The destination module uses `folio/vX.Y.Z` tags in `hollis-labs/manifold`. Historical
Substrate and tools tags stay in their original repositories. A destination release
runs the exact-tree checks in [the README](../README.md#destination-release-checks),
updates the changelog for the actual chosen release and follows maintainer authorization. Never infer a release
number from an old cutover note or retag an existing release. The driver owns the final installation
report; this document does not claim installation has already happened.

See [conversion-notes.md](./conversion-notes.md) for remaining framework/catalog boundaries.

A destination release does not deprecate or remove the source. The Substrate Lead must
publish the Folio deprecation tag before source removal; verified Manifold live cutover
precedes the separate cleanup and any source guidance, seat or Registry ownership change.
The independent pack and root new-app consumer switch only after actual destination releases.

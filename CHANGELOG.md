# Changelog

## [0.5.0] - 2027-01-01

- The maintained desk preview selects one compatible release and rejects conflicting overrides.
  Use scaffolding v0.2.0 with Surface v0.42.0 and optional modules v0.13.0.
- Discover competing local and shared module sources and missing web entries.
  Hosts can preview a release change without opening a plan database.
- Update the embedded catalog and bundled page to this release.

## [0.4.2] - 2026-12-31

- Inventory checks deployment backups for core and local stores even when the selected module catalog is unavailable. Missing backups still produce errors. Without an error, the shape status is `incomplete` until the catalog can be checked.
- A relative backup path under `modules/` or `agents/` no longer counts as a backup of a core database with the same name.
- The bundled desk uses Surface v0.33.2.

## [0.4.1] - 2026-12-12

- Move to Surface v0.33.0: Substrate's telemetry module is wired in (off until **Settings → Integrations → Telemetry**, `HOLLIS_OTEL_ENABLED` or `<APP>_OTEL_ENABLED` turns it on) and traces the whole API by route pattern. `cmd/manifold`'s Substrate manifest and wiring are regenerated. New desks from `newapp` still default to Surface 0.32.0 through preset pack `scaffolding/v0.1.2`.

## [0.4.0] - 2026-12-12

- Read a configured service’s public connection descriptor from Go or with `manifold connections discover`.
- Move to Surface v0.32.0 and manifold-modules v0.3.0 (Substrate `70c58ddc26e8`). The desk picks up Surface's 0.30 restyle (bundled Inter, shared sidebars, timelines, record headers and widgets), owner settlement of requests, Settings → Integrations, and the Chat overlay's **Settle**. `newapp` creates desks from the published preset pack `scaffolding/v0.1.2`, whose `manifold-desk` defaults to Surface 0.32.0, Substrate `70c58ddc26e8` and manifold-modules v0.3.0 and installs the Inter font the new theme imports. The module catalog is regenerated.

## [0.3.1] - 2026-12-02

- Create maintained desks with the published agent-entry preset pack v0.1.1 and isolated CLI v0.3.0, making local inspection and task routing available without changing existing apps or legacy SDK defaults.
- Publish each plan's queued notification before worker execution, preserving FIFO and callback reentrancy/cancellation; fix the event-order race exposed by CI.

## [0.3.0] - 2026-12-02

- Add offline, read-only local app inspection with declared/effective runtime and isolated-tool contracts, selected-release source/docs, web/UI selections, module ownership and actionable unknowns.
- Expose creation preview through a thin preboot CLI and additive structured steps with argv, cwd, prerequisites and effects; preserve existing preview text and APIs.
- Show preboot and actual forwarded SDK help without serving, and make successful command help exit zero.
- Add standalone start-here and selected-release guidance in the independently versioned desk preset source; preserve existing apps' authored instructions and selected contracts.

## [0.2.0] - 2026-12-02

- Consume the published destination Folio and scaffolding modules in the existing new-app UI/tool preview and reproduction path. Prefer the maintained identity-enabled desk, retain explicit legacy choices and SDK defaults, derive the Go floor from the selected BOM, and isolate the published generator tool.
- Patch Vite to 7.3.8.
- Add history-preserving independent Folio and scaffolding modules with their first destination releases. Existing apps and legacy presets retain their pins; source/seat/deployment cutover remains separate.

## [0.1.0] - 2026-12-02

- Generate Go, web, Vite, TypeScript and selected registry requirements from one app-selected manifest/source plan, consuming the independently released module collection.
- Self-compose the Manifold app from `manifold.yaml` on Surface v0.29.0 and collection v0.1.0; use the selected Substrate BOM for platform pins.
- Isolate external CLI tooling from app runtime dependencies and delegate generation to the app-selected SDK, preserving supported older SDK pins.
- Inspect the effective app graph without changing its pins, reject source escapes, and prevent inherited tool flags or workspaces from selecting a different generator.
- Derive catalog metadata from the published collection; preserve honest unknown results for unavailable remote/source metadata and legacy manifest compatibility.
- Include the production web build and declared registry closure in app checks. The consolidated Folio/preset creation path remains a separate cutover.

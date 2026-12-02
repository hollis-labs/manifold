# Changelog

## Unreleased

- Add history-preserving independent Folio and scaffolding modules. Folio has its first destination release; the new Manifold desk preset and root creation-path cutover remain staged. Existing apps and legacy presets retain their pins.

## [0.1.0] - 2026-12-02

- Generate Go, web, Vite, TypeScript and selected registry requirements from one app-selected manifest/source plan, consuming the independently released module collection.
- Self-compose the Manifold app from `manifold.yaml` on Surface v0.29.0 and collection v0.1.0; use the selected Substrate BOM for platform pins.
- Isolate external CLI tooling from app runtime dependencies and delegate generation to the app-selected SDK, preserving supported older SDK pins.
- Inspect the effective app graph without changing its pins, reject source escapes, and prevent inherited tool flags or workspaces from selecting a different generator.
- Derive catalog metadata from the published collection; preserve honest unknown results for unavailable remote/source metadata and legacy manifest compatibility.
- Include the production web build and declared registry closure in app checks. The consolidated Folio/preset creation path remains a separate cutover.

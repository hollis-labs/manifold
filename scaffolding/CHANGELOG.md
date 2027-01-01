# Changelog

## Unreleased

## [0.2.0] - 2027-01-01

- Refresh the maintained desk to Surface v0.42.0 and optional collection v0.13.0.
  Include the theme and terminal dependencies required by the bundled page.
  Keep the CLI in its own graph and hydrate its checksums during setup for inspection.

- Resolve desk tools together so setup preserves newer compatible Surface and
  collection selections. Run Manifold conformance during the generated desk's
  `make check` so Go and web version drift fails the build.

## [0.1.2] - 2026-12-12

- `manifold-desk` defaults to Surface 0.32.0, Substrate `70c58ddc26e8` and the
  manifold-modules collection v0.3.0, and installs `@fontsource-variable/inter`,
  which the Surface 0.30+ theme imports. Legacy Surface presets are unchanged.

## [0.1.1] - 2026-12-02

- Standalone agent entry and selected-release guidance.

## [0.1.0] - 2026-12-02

- Publish the first independent `github.com/hollis-labs/manifold/scaffolding`
  release with preserved Surface preset history. Render and test through the
  published `github.com/hollis-labs/manifold/folio` v0.1.0 API.
- Preserve the legacy Surface app/desk/layer behavior and compatible 0.28.9 defaults.
  Offer the separate Manifold-composed desk on Surface 0.29.0 with explicit optional
  collection v0.1.0 sources, app-owned modules and an isolated published CLI tool graph.
- Download the exact app graph before generation/checks and in generated CI so
  tools-only downloads cannot hide missing collection sources in a cold cache.
  Initial render bootstrap remains explicit; the CLI inspector remains readonly.
- Document public version/health/sign-in surfaces accurately while retaining
  authentication and scopes for protected app data and MCP.
- Exercise published Manifold v0.1.0 without a producer override, cold-cache
  generation, normal VCS-stamped builds, app-owned extension, owner/scoped access
  and offline backup/restore. Root factory adoption and final tagged-pack proof
  follow actual publication; source deprecation/removal and ownership cutover
  remain separate.

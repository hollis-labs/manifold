# Local app discovery

`manifold inspect [-f path] [--json]` describes the checkout without starting an app,
contacting a fleet/provider, generating wiring or preparing dependencies. Run from the app root;
`-f` selects a manifest, whose nearest Go module owns the inspection. Default discovery prefers
`manifold.yaml` and retains legacy `surface.yaml` support.

```sh
GOWORK=off go tool -modfile=tools/go.mod manifold inspect -f cmd/myapp/manifold.yaml --json
```

Use a selected CLI whose help advertises `inspect`. Older pinned tools retain their existing
commands; app metadata and selected-release source remain usable without an upgrade. Go can
compile/download a tool before invoking its command: prepare the tool explicitly or use an
already prepared executable/cache when offline operation is required. The inspection itself
uses offline readonly graph queries with scratch modfiles, preserving app/tool modfiles and
relative replacements; it does not repair pins, install packages or write generated files.
Offline metadata queries disable checksum-server contact as well as proxy/VCS/telemetry and automatic
toolchain downloads. No downloaded dependency is accepted or built in that mode; explicit dependency
preparation and builds retain their normal checksum verification.

## Report and provenance

JSON `schema_version` identifies the report shape. Current groups are:

| Fields | Meaning |
|---|---|
| `root`, `manifest`, `app`, `app_module`, `auth` | Local manifest identity and owning app module; auth reflects the selected manifest/default, not live-server verification |
| `runtime_contracts`, `tool_contracts` | Separate app and optional tools graphs; each contract distinguishes `declared` requirements, `effective` selection, `replacement`, available cached `source`, selected `docs` and `status` |
| `web_contracts`, `ui_registry_ref` | Declared Surface package versions, locally installed package versions/source when present, and the lock's UI ref; no scripts/settings/credentials are returned |
| `source_selection`, `sources`, `modules`, `registry_items` | Explicit or compatibility-default source declarations, resolvable module imports/web entries and app/external ownership, and available selected UI requirement metadata |
| `diagnostics` | Areas/statuses, useful unknowns and explicit `next_action` preparation/check guidance |

Direct requirements are not proof of full effective selection. An unavailable offline graph
keeps readable declarations and independently resolvable app-owned modules useful, while marking
other results unknown. `source_unavailable` distinguishes a known selection from missing cached
source. A replacement remains explicit; local replacement docs must not be presented as the
original published release's docs.

Documentation pointers use available selected source, never an implicit default branch.
GitHub release pointers follow the module's version/tag (including nested module tags);
pseudo-version pointers use their commit revision. These are selected-source navigation hints,
not fresh public proxy/checksum or consumer-readiness verification. If a guide is missing from
an older selected release, report the gap rather than substituting current main. The platform
pin authority remains the selected Substrate BOM, not this report.

A `partial` report can exit zero: useful inspection completed but metadata is unavailable.
Fatal manifest/module input errors fail the command. Even `complete` is **not conformance**:
inspection deliberately does not establish generated freshness, installed UI correctness,
auth/security behavior, successful builds or preset drift. The normal app `make check` is the
build/conformance path; `manifold check --no-generate` intentionally skips generated freshness.

## Explicit preparation and other discovery modes

Missing app sources require explicit preparation through that app's documented workflow.
For a prepared existing app, `GOWORK=off go mod download` is a common prerequisite; maintained
desk presets use `make app-deps` to download the full app graph. Tool downloads alone do not
populate an optional collection's sources. Initial setup can write locks and generated output;
finalize the required full-graph checksums after tidy before committing. A readonly inspection
must not hide that work or change app pins to match the CLI's SDK.

- `manifold help`, `--help` and `<command> --help` describe selected preboot commands and the
  SDK's forwarded app commands without serving. Existing installed tools may advertise less.
- `manifold preview --list --json` lists compiled factory presets. `manifold preview --preset
  manifold-desk --input repo_name=my-app --input shared_modules=notes --json` previews a maintained
  desk with an explicit optional collection selection. Omit shared_modules for an app-owned-only
  starter. Preview uses removable temporary scratch; it does not create/execute an app. Review
  typed `steps` and their cwd/env/prerequisites/effects before running the returned Folio commands;
  the existing `next_steps` strings remain available.
- Creation uses the selected released Folio CLI and matching preset pack. A plain web app can
  use `surface-app`; a backend service can use Folio's `substrate-service` (`folio preset show
  substrate-service`) rather than inheriting desktop assumptions. The desk preview catalog is
  not a second catalog of every Folio service/library preset.
- `folio inspect <target-dir> --json` owns preset provenance/drift; provide the recorded matching
  preset pack. Exit zero means it produced a report, not absence of drift.
- `manifold apps` and `drift` are optional fleet inventory and can use network/credentials.
  They are separate from local inspection. App-binary `tools`/`call` operate against the selected
  running app and require its authentication/configuration; help does not prove an app is running.

An app can adopt these entry points deliberately while preserving authored AGENTS/README,
existing security policy, workflow and selected releases. Do not wholesale overwrite app
instructions, add management tooling to its runtime module, or require Tesseract, Tether,
Registry or a configured agent seat for ordinary local feature work. Deliberate API/provider
integrations remain app choices; Surface's versioned UI registry is a component source, not
a mandatory shared Registry service.

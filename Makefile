.PHONY: setup check build dev typecheck lint ui-verify ui-sync ui-status serve vet test go-build generate generate-check scan live
.PHONY: folio-check scaffolding-check

# The registry items this app installs. surface-ui adds what each depends on and records every file's
# hash in ui.lock.json. To use another component: `npx surface-ui add <name>`, then commit what it wrote.
# A desk app installs what @hollis-labs/surface-page draws with, and the rest of the registry, because
# the Components window (the gallery) draws every item. This list is the registry at v0.27.3.
UI_ITEMS := --for @hollis-labs/surface-page theme avatar breadcrumb card-frame checkbox collapsible \
	context-menu field input-group popover progress resizable scroll-area separator sheet skeleton \
	table tabs text text-editor textarea toggle toggle-group tooltip meta-line

# Once, after `folio new`: install the packages and the components, then commit everything it wrote
# (package-lock.json, ui.lock.json, src/components/, go.sum).
setup:
	npm install
	npx surface-ui add $(UI_ITEMS)
	go mod tidy

# What CI runs.
check: generate-check ui-verify lint typecheck build vet test go-build scan

# The app is cmd/manifold/surface.yaml. Everything else in cmd/manifold, and the page's module list
# (web/src/generated/manifold.ts), is written from it: run this after editing it, and commit the result.
SURFACE_YAML := cmd/manifold/surface.yaml
generate:
	go tool surface generate -f $(SURFACE_YAML)

# Fails when the generated files are not what surface.yaml says.
generate-check: generate
	git diff --exit-code -- cmd/manifold web/src/generated

build: ui-verify
	npm run build

dev:
	npm run dev

typecheck:
	npm run typecheck

lint:
	npm run lint

# Fails when an installed component differs from the registry at the lock's ref: a look is changed in
# the registry, never here.
ui-verify:
	npx surface-ui verify

# After moving "ref" in ui.lock.json and the @hollis-labs/surface-* versions to a new Surface release.
ui-sync:
	npx surface-ui sync

ui-status:
	npx surface-ui status

vet:
	go vet ./...

test:
	go test -race ./...

# The opt-in live inventory test: GitHub, the Go proxy and npm, for real.
live:
	MANIFOLD_LIVE=1 go test ./inventory -run Live -count=1 -v

# Independent destination tooling modules. CI also installs the lint tools
# required by Folio's generated-consumer conformance tests.
folio-check:
	go run ./cmd/manifold pins check
	sh folio/scripts/check-platform-pins-drift.sh folio
	sh folio/scripts/check-platform-pins-drift.sh folio --self-test
	cd folio && GOWORK=off go vet ./...
	FOLIO_SUBSTRATE_VERSION=$$(go run ./cmd/manifold pins substrate-version); \
		cd folio && GOWORK=off FOLIO_REQUIRE_TOOLS=1 FOLIO_SUBSTRATE_VERSION=$$FOLIO_SUBSTRATE_VERSION go test -race ./...

scaffolding-check:
	cd scaffolding && GOWORK=off go vet ./... && GOWORK=off go test -race ./...

# The repository is public: no secrets, internal hosts or addresses, or personal paths.
scan:
	python3 scripts/scan-public --ref HEAD

# The binary embeds the page built into cmd/manifold/webui/dist, so build the page first.
go-build:
	go build -o bin/manifold ./cmd/manifold

# The app on 127.0.0.1:8196. Its data is in .data/ unless MANIFOLD_DATA_DIR says otherwise.
DATA_DIR ?= .data
serve: build go-build
	MANIFOLD_DATA_DIR=$(DATA_DIR) ./bin/manifold serve

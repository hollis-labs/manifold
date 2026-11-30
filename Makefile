.PHONY: setup check build dev typecheck lint ui-verify ui-sync ui-status serve vet test go-build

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
check: ui-verify lint typecheck build vet test go-build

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
	go test ./...

# The binary embeds the page built into webui/dist, so build the page first.
go-build:
	go build -o manifold .

# The app on 127.0.0.1:8196. Its data is in .data/ unless MANIFOLD_DATA_DIR says otherwise.
DATA_DIR ?= .data
serve: build go-build
	MANIFOLD_DATA_DIR=$(DATA_DIR) ./manifold serve

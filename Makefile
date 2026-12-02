.PHONY: setup check build dev typecheck lint ui-verify ui-sync ui-status serve vet test go-build generate generate-check scan live pins-check

# Install only the app page and selected module registry closure.
setup:
	npm install
	go mod download
	go run ./cmd/manifold generate -f cmd/manifold/manifold.yaml --install-ui

# What CI runs.
check: generate-check pins-check ui-verify lint typecheck build vet test go-build scan

# Producer development builds this checkout's CLI; external apps isolate their released tool.
MANIFOLD_YAML := cmd/manifold/manifold.yaml
generate:
	go run ./cmd/manifold generate -f $(MANIFOLD_YAML)

# Compare generation in a disposable copy, including uncommitted outputs under review.
generate-check:
	go run ./cmd/manifold check -f $(MANIFOLD_YAML)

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

# Platform versions come from the app-selected Substrate BOM.
pins-check:
	go tool substrate pins check --app .

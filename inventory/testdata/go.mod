module example.com/desk

go 1.26.11

tool (
	github.com/hollis-labs/substrate/cmd/substrate
	github.com/hollis-labs/surface/cmd/surface
)

require (
	github.com/hollis-labs/substrate v0.1.1-0.20261129211305-786189ce2e4c // the line's
	github.com/hollis-labs/surface v0.27.1
)

require github.com/spf13/cobra v1.10.2 // indirect

replace github.com/hollis-labs/libs/core/util => ../libs/core/util

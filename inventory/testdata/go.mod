module example.com/desk

go 1.26.12

tool (
	github.com/hollis-labs/substrate/cmd/substrate
	github.com/hollis-labs/surface/cmd/surface
)

require (
	github.com/hollis-labs/substrate v0.1.1-0.20261212004249-df3801dfba6e // indirect; the line's
	github.com/hollis-labs/surface v0.27.1 // indirect
)

require gopkg.in/yaml.v3 v3.0.1 // indirect

replace github.com/hollis-labs/libs/core/util => ../libs/core/util

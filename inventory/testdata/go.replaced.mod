module example.com/local

go 1.26.11

require github.com/hollis-labs/surface v0.27.3

replace (
	github.com/hollis-labs/surface => ../surface
)

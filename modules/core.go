// Package modules is Manifold's module tree: modules/<id> is one module. This package itself
// only carries the core set, core.yaml, for the manifest package to read.
package modules

import _ "embed"

// CoreYAML is core.yaml: Manifold's core module set, in start order.
//
//go:embed core.yaml
var CoreYAML []byte

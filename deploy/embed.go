// Package deploy carries the harness adapter into the controller binary.
// Linux runner images copy the same file; Windows VMs receive it on every run.
package deploy

import _ "embed"

//go:embed adapter.mjs
var Adapter []byte

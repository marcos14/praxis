// Package deploy carries the harness adapter and the interface robot into the controller
// binary. Linux runner images copy the adapter; Windows VMs receive both on every run, so
// changing them never requires a new VM image.
package deploy

import "embed"

//go:embed adapter.mjs
var Adapter []byte

// Robo is the interface test core (folder robo: the robo command, the uirobot library for
// Robot Framework and its guide). Python, Robot Framework and Pillow come from the image.
//
//go:embed all:robo
var Robo embed.FS

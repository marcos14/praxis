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

// Navegador is the web navigation test tool of Linux products (folder navegador: the navegar
// command, the platform Playwright configuration and reporter, the live screen bridge and the
// guide), mounted read-only in every Linux container. Node, @playwright/test, Chromium and
// Xvnc come from the runner image.
//
//go:embed navegador
var Navegador embed.FS

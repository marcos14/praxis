// Package deploy carries the harness adapter and the interface robot into the controller
// binary. Windows VMs receive both on every run and Linux containers get the adapter mounted on
// every run (decision 87), so changing them never requires a new VM or runner image.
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

// Leitor is the reader of public pages and PDFs of the deep triage (folder leitor: the leitor
// command and, for Windows, the script that turns the pages of a PDF into images), delivered in
// the input of the stage. Node and the browser come from the image (decision 115).
//
//go:embed leitor
var Leitor embed.FS

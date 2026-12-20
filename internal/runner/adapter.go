package runner

import (
	"os"
	"path/filepath"

	"github.com/marcos14/praxis/deploy"
)

// The adapter goes with the controller (decision 87). A Linux container runs the adapter this
// controller embeds (deploy.Adapter), written next to each run and mounted read-only over the
// path the runner image keeps its own copy at, the way Windows VMs receive it on every job. The
// image of a product, rebuilt by hand and rarely, never decides which adapter runs: an image built
// before a change of the adapter, one that lacks the file and one with an entrypoint of its own
// all run the adapter of the controller in use (the container gets --entrypoint node anyway).
const (
	// AdapterDir is the folder under runs/<run> that holds the copy while the run lasts.
	AdapterDir   = "adapter"
	adapterFile  = "adapter.mjs"
	adapterMount = "/opt/praxis/adapter.mjs"
)

// writeAdapter writes the embedded adapter to dir, readable by the container user: it holds no
// secret.
func writeAdapter(dir string) error {
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, adapterFile), deploy.Adapter, 0644)
}

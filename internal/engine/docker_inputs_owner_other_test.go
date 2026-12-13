//go:build !unix

package engine

import (
	"os"
	"testing"
)

func logSourceCopyOwner(t *testing.T, info os.FileInfo) {
	t.Helper()
	t.Logf("cópia da fonte: modo %v; uid POSIX indisponível nesta plataforma", info.Mode())
}

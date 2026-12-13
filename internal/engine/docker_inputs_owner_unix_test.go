//go:build unix

package engine

import (
	"os"
	"syscall"
	"testing"
)

func logSourceCopyOwner(t *testing.T, info os.FileInfo) {
	t.Helper()
	t.Logf("cópia da fonte: dono uid %d, modo %v; controlador uid %d", info.Sys().(*syscall.Stat_t).Uid, info.Mode(), os.Geteuid())
}

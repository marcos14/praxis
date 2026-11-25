//go:build !windows

package monitor

import (
	"os"
	"syscall"
)

// disk returns the size and the free space of the filesystem that holds path.
func disk(path string) (total, free uint64) {
	var s syscall.Statfs_t
	if syscall.Statfs(path, &s) != nil {
		return 0, 0
	}
	return s.Blocks * uint64(s.Bsize), s.Bavail * uint64(s.Bsize)
}

// allocated is the space a file takes on disk: a VM disk is sparse.
func allocated(info os.FileInfo) uint64 {
	if s, ok := info.Sys().(*syscall.Stat_t); ok && s.Blocks > 0 {
		return uint64(s.Blocks) * 512
	}
	return uint64(info.Size())
}

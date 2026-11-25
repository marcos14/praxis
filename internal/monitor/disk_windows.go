package monitor

import "os"

// The controller in production runs on Linux; on Windows the disk is not measured.
func disk(string) (total, free uint64) { return 0, 0 }

func allocated(info os.FileInfo) uint64 { return uint64(info.Size()) }

package runner

import "os"

func owner(os.FileInfo) (uid, gid int, ok bool) { return 0, 0, false }

func blocks(info os.FileInfo) int64 { return info.Size() }

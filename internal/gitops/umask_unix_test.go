//go:build !windows

package gitops

import "syscall"

func syscallUmask(mask int) int { return syscall.Umask(mask) }

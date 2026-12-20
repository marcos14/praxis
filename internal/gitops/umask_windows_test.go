//go:build windows

package gitops

func syscallUmask(mask int) int { return mask }

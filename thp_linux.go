package main

import "golang.org/x/sys/unix"

// Chromium inherits this process setting across fork and exec.
func disableTransparentHugePages() error {
	return unix.Prctl(unix.PR_SET_THP_DISABLE, 1, 0, 0, 0)
}

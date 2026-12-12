//go:build !linux

package main

import "errors"

func disableTransparentHugePages() error {
	return errors.New("XHS_DISABLE_THP 仅适用于 Linux")
}

// SPDX-License-Identifier: GPL-3.0-or-later
//go:build windows

package gamedl

import (
	"os"
	"syscall"
)

func reparse(info os.FileInfo) bool {
	if info.Mode()&os.ModeSymlink != 0 {
		return true
	}
	if data, ok := info.Sys().(*syscall.Win32FileAttributeData); ok {
		return data.FileAttributes&syscall.FILE_ATTRIBUTE_REPARSE_POINT != 0
	}
	return false
}

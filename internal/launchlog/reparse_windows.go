//go:build windows

// SPDX-License-Identifier: GPL-3.0-or-later

package launchlog

import (
	"os"
	"syscall"

	"golang.org/x/sys/windows"
)

func isReparse(fi os.FileInfo) bool {
	attrs, ok := fi.Sys().(*syscall.Win32FileAttributeData)
	return fi.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 || (ok && attrs.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0)
}

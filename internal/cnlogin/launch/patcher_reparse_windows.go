// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package launch

import (
	"os"
	"syscall"

	"golang.org/x/sys/windows"
)

func isReparsePoint(st os.FileInfo) bool {
	if st == nil || st.Mode()&os.ModeSymlink != 0 {
		return true
	}
	data, ok := st.Sys().(*syscall.Win32FileAttributeData)
	return ok && data.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0
}

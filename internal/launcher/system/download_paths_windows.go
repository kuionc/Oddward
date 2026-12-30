// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package system

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/nerv-base/Oddward/internal/gameres"
	"golang.org/x/sys/windows"
)

func downloadValidatePath(path string) error {
	if !filepath.IsAbs(path) || len(filepath.VolumeName(path)) != 2 || strings.ContainsAny(path, "\x00\r\n") {
		return gameres.ErrPathUnsafe
	}
	return nil
}

func downloadReparse(fi os.FileInfo) bool {
	attrs, ok := fi.Sys().(*syscall.Win32FileAttributeData)
	return fi.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 || ok && attrs.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0
}

func downloadFree(path string) (int64, error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	var free uint64
	if err := windows.GetDiskFreeSpaceEx(p, &free, nil, nil); err != nil {
		return 0, err
	}
	return int64(min(free, 1<<63-1)), nil
}

func downloadPathKey(path string) string { return strings.ToUpper(path) }

func downloadSamePath(a, b string) bool { return strings.EqualFold(a, b) }

func downloadRelativePath(parent, child string) (string, error) {
	return filepath.Rel(strings.ToUpper(parent), strings.ToUpper(child))
}

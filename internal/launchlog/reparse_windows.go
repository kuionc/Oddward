//go:build windows

// SPDX-License-Identifier: GPL-3.0-or-later

package launchlog

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"

	"golang.org/x/sys/windows"
)

func isReparse(fi os.FileInfo) bool {
	attrs, ok := fi.Sys().(*syscall.Win32FileAttributeData)
	return fi.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 || (ok && attrs.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0)
}

// openAppendNoFollow opens or creates path for atomic append without following
// a reparse point at the leaf (closing the Lstat-to-OpenFile TOCTOU window) and
// grants FILE_SHARE_DELETE so concurrent processes can rotate cleanly.
func openAppendNoFollow(path string) (*os.File, int64, error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, 0, err
	}
	h, err := windows.CreateFile(
		p,
		windows.FILE_APPEND_DATA|windows.FILE_READ_ATTRIBUTES|windows.SYNCHRONIZE,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil,
		windows.OPEN_ALWAYS,
		windows.FILE_ATTRIBUTE_NORMAL|windows.FILE_FLAG_OPEN_REPARSE_POINT,
		0,
	)
	if err != nil {
		return nil, 0, err
	}
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(h, &info); err != nil {
		_ = windows.CloseHandle(h)
		return nil, 0, err
	}
	if info.FileAttributes&(windows.FILE_ATTRIBUTE_REPARSE_POINT|windows.FILE_ATTRIBUTE_DIRECTORY) != 0 {
		_ = windows.CloseHandle(h)
		return nil, 0, errors.New("launchlog: refusing symlink or non-regular log target")
	}
	size := int64(info.FileSizeHigh)<<32 | int64(info.FileSizeLow)
	return os.NewFile(uintptr(h), path), size, nil
}

// renameNoOverwrite renames oldPath to newPath without replacing an existing
// file so concurrent launcher processes cannot clobber each other's rotated logs.
func renameNoOverwrite(oldPath, newPath string) (exists bool, err error) {
	from, err := windows.UTF16PtrFromString(oldPath)
	if err != nil {
		return false, err
	}
	to, err := windows.UTF16PtrFromString(newPath)
	if err != nil {
		return false, err
	}
	err = windows.MoveFileEx(from, to, 0)
	if errors.Is(err, windows.ERROR_ALREADY_EXISTS) || errors.Is(err, windows.ERROR_FILE_EXISTS) {
		return true, nil
	}
	return false, err
}

// lockDir acquires an advisory cross-process exclusive lock inside dir to
// serialize rotation, sequence selection, pruning, and clearing across multiple
// main launcher instances.
func lockDir(dir string) (func(), error) {
	lockPath := filepath.Join(dir, ".oddward-log.lock")
	p, err := windows.UTF16PtrFromString(lockPath)
	if err != nil {
		return nil, err
	}
	h, err := windows.CreateFile(
		p,
		windows.GENERIC_READ|windows.GENERIC_WRITE,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil,
		windows.OPEN_ALWAYS,
		windows.FILE_ATTRIBUTE_HIDDEN|windows.FILE_FLAG_OPEN_REPARSE_POINT,
		0,
	)
	if err != nil {
		return nil, err
	}
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(h, &info); err != nil {
		_ = windows.CloseHandle(h)
		return nil, err
	}
	if info.FileAttributes&(windows.FILE_ATTRIBUTE_REPARSE_POINT|windows.FILE_ATTRIBUTE_DIRECTORY) != 0 {
		_ = windows.CloseHandle(h)
		return nil, errors.New("launchlog: refusing symlink lock file")
	}
	var ol windows.Overlapped
	if err := windows.LockFileEx(h, windows.LOCKFILE_EXCLUSIVE_LOCK, 0, 1, 0, &ol); err != nil {
		_ = windows.CloseHandle(h)
		return nil, err
	}
	return func() {
		var uol windows.Overlapped
		_ = windows.UnlockFileEx(h, 0, 1, 0, &uol)
		_ = windows.CloseHandle(h)
	}, nil
}

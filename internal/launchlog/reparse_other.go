//go:build !windows

// SPDX-License-Identifier: GPL-3.0-or-later

package launchlog

import (
	"errors"
	"os"
)

func isReparse(fi os.FileInfo) bool {
	return fi.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0
}

func openAppendNoFollow(path string) (*os.File, int64, error) {
	if fi, err := os.Lstat(path); err == nil {
		if isReparse(fi) || !fi.Mode().IsRegular() {
			return nil, 0, errors.New("launchlog: refusing symlink or non-regular log target")
		}
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return nil, 0, err
	}
	fi, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, 0, err
	}
	if !fi.Mode().IsRegular() {
		_ = f.Close()
		return nil, 0, errors.New("launchlog: refusing non-regular log target")
	}
	return f, fi.Size(), nil
}

func renameNoOverwrite(oldPath, newPath string) (exists bool, err error) {
	if _, err := os.Lstat(newPath); err == nil {
		return true, nil
	}
	return false, os.Rename(oldPath, newPath)
}

func lockDir(string) (func(), error) {
	return func() {}, nil
}

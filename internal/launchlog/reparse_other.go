//go:build !windows

// SPDX-License-Identifier: GPL-3.0-or-later

package launchlog

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

func isReparse(fi os.FileInfo) bool {
	return fi.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0
}

func openAppendNoFollow(path string) (*os.File, int64, error) {
	fd, err := unix.Open(path, unix.O_CREAT|unix.O_WRONLY|unix.O_APPEND|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0600)
	if err != nil {
		return nil, 0, err
	}
	f := os.NewFile(uintptr(fd), path)
	fi, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, 0, err
	}
	if !fi.Mode().IsRegular() {
		_ = f.Close()
		return nil, 0, errors.New("launchlog: refusing symlink or non-regular log target")
	}
	return f, fi.Size(), nil
}

func renameNoOverwrite(oldPath, newPath string) (exists bool, err error) {
	if _, err := os.Lstat(newPath); err == nil {
		return true, nil
	}
	return false, os.Rename(oldPath, newPath)
}

func lockDir(dir string) (func(), error) {
	path := filepath.Join(dir, ".oddward-log.lock")
	fd, err := unix.Open(path, unix.O_CREAT|unix.O_RDWR|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0600)
	if err != nil {
		return nil, err
	}
	if err := unix.Flock(fd, unix.LOCK_EX); err != nil {
		_ = unix.Close(fd)
		return nil, fmt.Errorf("launchlog: lock directory: %w", err)
	}
	return func() {
		_ = unix.Flock(fd, unix.LOCK_UN)
		_ = unix.Close(fd)
	}, nil
}

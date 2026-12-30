// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package database

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

// replaceMirrorFile renames temp over path without following symlinks, refusing
// to replace a non-regular or read-only file, and flushes the directory entry.
func replaceMirrorFile(temp, path string) error {
	dir := filepath.Dir(path)
	dirfd, err := openDirFd(dir)
	if err != nil {
		return err
	}
	defer unix.Close(dirfd)
	name := filepath.Base(path)
	var st unix.Stat_t
	err = unix.Fstatat(dirfd, name, &st, unix.AT_SYMLINK_NOFOLLOW)
	switch {
	case err == nil:
		if st.Mode&unix.S_IFMT != unix.S_IFREG || st.Nlink != 1 {
			return &os.LinkError{Op: "rename", Old: temp, New: path, Err: fmt.Errorf("%w: mirror target is not a plain regular file", ErrUnsafePath)}
		}
		if st.Mode&0o222 == 0 {
			return &os.LinkError{Op: "rename", Old: temp, New: path, Err: fmt.Errorf("replace read-only mirror: %w", os.ErrPermission)}
		}
	case errors.Is(err, unix.ENOENT):
	default:
		return err
	}
	tempDir := filepath.Dir(temp)
	tempBase := filepath.Base(temp)
	if tempDir != dir {
		// WriteMirror always stages in the target directory; refuse anything else.
		return &os.LinkError{Op: "rename", Old: temp, New: path, Err: fmt.Errorf("%w: temp file is outside target directory", ErrUnsafePath)}
	}
	if err := unix.Renameat(dirfd, tempBase, dirfd, name); err != nil {
		return &os.LinkError{Op: "rename", Old: temp, New: path, Err: err}
	}
	if err := unix.Fsync(dirfd); err != nil {
		return err
	}
	return nil
}

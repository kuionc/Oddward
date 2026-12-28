// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !windows && !linux

package database

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// replaceMirrorFile renames temp over path, refusing to replace a file that is
// marked read-only, and flushes the directory entry so a power loss cannot leave
// the mirror missing after the database recorded it.
func replaceMirrorFile(temp, path string) error {
	info, err := os.Lstat(path)
	switch {
	case err == nil:
		if !info.Mode().IsRegular() {
			return &os.LinkError{Op: "rename", Old: temp, New: path, Err: errors.New("mirror target is not a regular file")}
		}
		if info.Mode().Perm()&0o222 == 0 {
			return &os.LinkError{Op: "rename", Old: temp, New: path, Err: fmt.Errorf("replace read-only mirror: %w", os.ErrPermission)}
		}
	case errors.Is(err, os.ErrNotExist):
	default:
		return err
	}
	if err := os.Rename(temp, path); err != nil {
		return err
	}
	dir, err := os.Open(filepath.Dir(path))
	if err != nil {
		return err
	}
	syncErr := dir.Sync()
	closeErr := dir.Close()
	return errors.Join(syncErr, closeErr)
}

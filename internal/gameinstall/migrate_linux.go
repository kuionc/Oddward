// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package gameinstall

import (
	"errors"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

func migrationPathEqual(a, b string) bool {
	return filepath.Clean(a) == filepath.Clean(b)
}

func migrationPathKey(path string) string { return path }

func migrationPathsOverlap(a, b string) bool {
	return txnPathsOverlap(filepath.Clean(a), filepath.Clean(b))
}

func migrationRootPath(name string) (string, error) {
	if err := txnAbsoluteSafe(name); err != nil {
		return "", err
	}
	clean := filepath.Clean(name)
	if clean == string(filepath.Separator) {
		return "", ErrUnsafeTarget
	}
	if err := txnLocalFilesystem(clean); err != nil {
		return "", err
	}
	return clean, nil
}

// migrationMove atomically renames a same-volume path without replacing an
// existing destination and flushes the parent directory entry.
func migrationMove(root *os.Root, from, to string) error {
	if err := txnSafe(root, from, false); err != nil {
		return err
	}
	if err := txnSafe(root, to, true); err != nil {
		return err
	}
	dir := root.Name()
	if dir == "" || !filepath.IsAbs(dir) {
		return ErrUnsafeTarget
	}
	oldName := filepath.Join(dir, filepath.FromSlash(from))
	newName := filepath.Join(dir, filepath.FromSlash(to))
	if err := unix.Renameat2(unix.AT_FDCWD, oldName, unix.AT_FDCWD, newName, unix.RENAME_NOREPLACE); err != nil {
		if errors.Is(err, unix.EEXIST) || errors.Is(err, unix.EISDIR) || errors.Is(err, unix.ENOTEMPTY) {
			return ErrUnsafeTarget
		}
		return err
	}
	parent, err := os.Open(filepath.Dir(newName))
	if err != nil {
		return err
	}
	defer parent.Close()
	return parent.Sync()
}

// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package gacha

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unicode/utf8"

	"golang.org/x/sys/unix"
)

func validPathSyntax(path string) error {
	if len(path) == 0 || len(path) > 32768 || !utf8.ValidString(path) {
		return errors.New("expected an ordinary absolute local Linux path")
	}
	if !filepath.IsAbs(path) || strings.HasPrefix(path, "//") || strings.ContainsRune(path, 0) {
		return errors.New("expected an ordinary absolute local Linux path")
	}
	for _, r := range path {
		if r < 0x20 || r == 0x7f {
			return errors.New("unsupported gacha path component")
		}
	}
	return nil
}

// checkLocalPath refuses symlinked ancestors and linked leaf files while
// allowing missing app-owned components that the caller creates afterwards.
func checkLocalPath(ctx context.Context, path string, directory bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := validPathSyntax(path); err != nil {
		return err
	}
	clean := filepath.Clean(path)
	parts := strings.Split(strings.TrimPrefix(clean, "/"), "/")
	current := "/"
	for i, part := range parts {
		if err := ctx.Err(); err != nil {
			return err
		}
		if part == "" {
			continue
		}
		current = filepath.Join(current, part)
		info, err := os.Lstat(current)
		if errors.Is(err, os.ErrNotExist) {
			return ctx.Err()
		}
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return errors.New("gacha path must not contain symlinks")
		}
		if i != len(parts)-1 || directory {
			if !info.IsDir() {
				return errors.New("gacha ancestors must be directories")
			}
			continue
		}
		if !info.Mode().IsRegular() {
			return errors.New("gacha target must be a regular file")
		}
		if st, ok := info.Sys().(*syscall.Stat_t); ok && st.Nlink != 1 {
			return errors.New("gacha path must not contain reparse points or multi-link files")
		}
	}
	return ctx.Err()
}

// moveFile renames one file without replacing an existing destination.
func moveFile(from, to string) error {
	err := unix.Renameat2(unix.AT_FDCWD, from, unix.AT_FDCWD, to, unix.RENAME_NOREPLACE)
	if err == nil {
		dir, openErr := os.Open(filepath.Dir(to))
		if openErr != nil {
			return openErr
		}
		syncErr := dir.Sync()
		closeErr := dir.Close()
		return errors.Join(syncErr, closeErr)
	}
	if !errors.Is(err, unix.ENOSYS) && !errors.Is(err, unix.EINVAL) {
		return err
	}
	if _, statErr := os.Lstat(to); statErr == nil {
		return os.ErrExist
	}
	return os.Rename(from, to)
}

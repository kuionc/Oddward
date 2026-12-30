// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package gamemedia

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
		return errors.New("gamemedia: expected an ordinary absolute local Linux path")
	}
	if !filepath.IsAbs(path) || strings.HasPrefix(path, "//") || strings.ContainsRune(path, 0) {
		return errors.New("gamemedia: expected an ordinary absolute local Linux path")
	}
	for _, r := range path {
		if r < 0x20 || r == 0x7f {
			return errors.New("gamemedia: unsupported path component")
		}
	}
	return nil
}

// checkLocalPath rejects symlinked ancestors and linked leaf files. Missing
// components are allowed because callers create app-owned cache paths.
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
			return errors.New("gamemedia: cache path must not contain symlinks")
		}
		if i != len(parts)-1 || directory {
			if !info.IsDir() {
				return errors.New("gamemedia: cache ancestors must be directories")
			}
			continue
		}
		if !info.Mode().IsRegular() {
			return errors.New("gamemedia: cache target must be a regular file")
		}
		if st, ok := info.Sys().(*syscall.Stat_t); ok && st.Nlink != 1 {
			return errors.New("gamemedia: reparse or multiple-link cache target is unsupported")
		}
	}
	return ctx.Err()
}

func openVerifiedReadFile(ctx context.Context, path string) (*os.File, error) {
	if err := checkLocalPath(ctx, filepath.Dir(path), true); err != nil {
		return nil, err
	}
	fd, err := unix.Open(path, unix.O_RDONLY|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: path, Err: err}
	}
	f := os.NewFile(uintptr(fd), path)
	info, err := f.Stat()
	if err == nil && (!info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0) {
		err = errors.New("gamemedia: cache target must be a regular file")
	}
	if err == nil {
		if st, ok := info.Sys().(*syscall.Stat_t); ok && st.Nlink != 1 {
			err = errors.New("gamemedia: multiple-link cache target is unsupported")
		}
	}
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	return f, nil
}

func replaceFile(stage, destination string) error {
	if err := os.Rename(stage, destination); err != nil {
		return err
	}
	dir, err := os.Open(filepath.Dir(destination))
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}

func replaceFileNoFlush(stage, destination string) error {
	return os.Rename(stage, destination)
}

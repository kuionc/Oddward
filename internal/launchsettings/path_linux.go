// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package launchsettings

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unicode/utf8"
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
			return errors.New("unsupported launch settings path component")
		}
	}
	return nil
}

// checkLocalPath rejects symlinked ancestors and multi-link leaf files. Missing
// components are allowed for retained choices and app-owned parents.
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
			return errors.New("linked or irregular launch settings path is unsupported")
		}
		if i != len(parts)-1 || directory {
			if !info.IsDir() {
				return errors.New("launch settings ancestors and game root must be directories")
			}
			continue
		}
		if !info.Mode().IsRegular() {
			return errors.New("launch settings target must be a regular file")
		}
		if st, ok := info.Sys().(*syscall.Stat_t); ok && st.Nlink != 1 {
			return errors.New("launch settings target must be a regular single-link file")
		}
	}
	return ctx.Err()
}

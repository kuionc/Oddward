// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type linuxPaths struct {
	Data   string
	Config string
	Cache  string
}

// resolveLinuxPaths applies the XDG Base Directory defaults. Relative XDG
// environment values are ignored as the specification requires.
func resolveLinuxPaths(getenv func(string) string, home string) linuxPaths {
	base := func(envKey, fallback string) string {
		if value := getenv(envKey); value != "" && filepath.IsAbs(value) {
			return filepath.Clean(value)
		}
		return filepath.Join(home, fallback)
	}
	return linuxPaths{
		Data:   filepath.Join(base("XDG_DATA_HOME", filepath.Join(".local", "share")), "oddward"),
		Config: filepath.Join(base("XDG_CONFIG_HOME", ".config"), "oddward"),
		Cache:  filepath.Join(base("XDG_CACHE_HOME", ".cache"), "oddward"),
	}
}

// ensureUserDirectory creates missing components with owner-only permissions.
// Existing directories are left unchanged, and symbolic links are rejected.
func ensureUserDirectory(path string) error {
	clean := filepath.Clean(path)
	if !filepath.IsAbs(clean) || clean == "/" {
		return fmt.Errorf("unsafe directory %q", path)
	}
	parts := strings.Split(strings.TrimPrefix(clean, "/"), "/")
	current := "/"
	for _, part := range parts {
		if part == "" || part == "." {
			continue
		}
		current = filepath.Join(current, part)
		info, err := os.Lstat(current)
		if errors.Is(err, os.ErrNotExist) {
			if err := os.Mkdir(current, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
				return err
			}
			info, err = os.Lstat(current)
			if err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			return fmt.Errorf("unsafe directory component %q", current)
		}
	}
	return nil
}

// ensurePrivateDir creates path and missing ancestors with owner-only
// permissions. Existing ancestors are never chmodded and symbolic links in any
// component are rejected. Only the target directory is forced to 0700.
func ensurePrivateDir(path string) error {
	clean := filepath.Clean(path)
	if !filepath.IsAbs(clean) || clean == "/" {
		return fmt.Errorf("unsafe data directory %q", path)
	}
	parts := strings.Split(strings.TrimPrefix(clean, "/"), "/")
	current := "/"
	for i, part := range parts {
		if part == "" || part == "." {
			continue
		}
		current = filepath.Join(current, part)
		info, err := os.Lstat(current)
		switch {
		case errors.Is(err, os.ErrNotExist):
			if err := os.Mkdir(current, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
				return err
			}
			info, err = os.Lstat(current)
			if err != nil {
				return err
			}
		case err != nil:
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			return fmt.Errorf("unsafe directory component %q", current)
		}
		if i == len(parts)-1 {
			if err := os.Chmod(current, 0o700); err != nil {
				return err
			}
		}
	}
	return nil
}

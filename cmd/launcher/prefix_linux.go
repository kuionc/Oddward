// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package main

import (
	"os"
	"path/filepath"
	"strings"
)

// inferLinuxProtonPrefix derives STEAM_COMPAT_DATA_PATH from a game root that
// lives inside a Wine/Proton prefix. It understands the Faugus layout
// (<prefix>/drive_c/...), the standard Proton layout
// (<prefix>/pfx/drive_c/...), and selections made through dosdevices/c.
// It returns "" when no existing prefix root can be identified.
func inferLinuxProtonPrefix(root string) string {
	root = strings.TrimSpace(root)
	if root == "" || !filepath.IsAbs(root) {
		return ""
	}
	candidates := []string{root}
	if resolved, err := filepath.EvalSymlinks(root); err == nil && resolved != root {
		candidates = append(candidates, resolved)
	}
	for _, candidate := range candidates {
		if prefix := inferPrefixFromPath(candidate); prefix != "" {
			return prefix
		}
	}
	return ""
}

func inferPrefixFromPath(path string) string {
	clean := filepath.Clean(path)
	parts := strings.Split(clean, string(filepath.Separator))
	for i := len(parts) - 1; i >= 0; i-- {
		switch {
		case strings.EqualFold(parts[i], "drive_c") && i > 0:
			parent := absoluteJoin(parts[:i])
			if parent == "" || parent == string(filepath.Separator) {
				continue
			}
			if strings.EqualFold(filepath.Base(parent), "pfx") && filepath.Dir(parent) != parent {
				parent = filepath.Dir(parent)
			}
			if isLinuxProtonPrefix(parent) {
				return parent
			}
		case strings.EqualFold(parts[i], "dosdevices") && i > 0 && i+2 < len(parts) && strings.EqualFold(parts[i+1], "c"):
			prefix := absoluteJoin(parts[:i])
			if prefix != "" && prefix != string(filepath.Separator) && isLinuxProtonPrefix(prefix) {
				return prefix
			}
		}
	}
	return ""
}

// absoluteJoin keeps the leading separator of an absolute split path.
func absoluteJoin(parts []string) string {
	if len(parts) == 0 {
		return ""
	}
	if parts[0] == "" {
		return string(filepath.Separator) + filepath.Join(parts[1:]...)
	}
	return filepath.Join(parts...)
}

func isLinuxProtonPrefix(prefix string) bool {
	if prefix == "" || !filepath.IsAbs(prefix) {
		return false
	}
	hasDriveC := isDirectory(filepath.Join(prefix, "drive_c")) ||
		isDirectory(filepath.Join(prefix, "pfx", "drive_c"))
	if !hasDriveC {
		return false
	}
	for _, marker := range []string{
		"dosdevices",
		filepath.Join("pfx", "dosdevices"),
		"system.reg",
		filepath.Join("pfx", "system.reg"),
	} {
		if _, err := os.Stat(filepath.Join(prefix, marker)); err == nil {
			return true
		}
	}
	return false
}

func isDirectory(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// resolveLinuxProtonPrefix prefers an explicit --prefix/ODDWARD_PREFIX value,
// then a prefix inferred from the selected game root, and finally the isolated
// Oddward default prefix.
func resolveLinuxProtonPrefix(root, configured string) string {
	if configured = strings.TrimSpace(configured); configured != "" {
		return configured
	}
	if inferred := inferLinuxProtonPrefix(root); inferred != "" {
		return inferred
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		return filepath.Join(home, ".local", "share", "oddward", "proton")
	}
	return ""
}

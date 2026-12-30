// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package launcherfiles

import (
	"path/filepath"
	"strings"
)

func bridgePointerFor(root, _ string) (string, error) {
	return filepath.ToSlash(filepath.Join(LauncherDir(root), "WPGameClientSDK_64.dll")), nil
}

func pointerRefersTo(root, _, raw string) bool {
	raw = strings.TrimSpace(raw)
	if raw == "" || strings.ContainsRune(raw, 0) {
		return false
	}
	bridge, err := filepath.Abs(filepath.FromSlash(raw))
	if err != nil {
		return false
	}
	want, err := filepath.Abs(filepath.Join(LauncherDir(root), "WPGameClientSDK_64.dll"))
	if err != nil {
		return false
	}
	return strings.EqualFold(filepath.Clean(bridge), filepath.Clean(want))
}

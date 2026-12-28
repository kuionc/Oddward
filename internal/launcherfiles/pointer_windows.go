// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package launcherfiles

import (
	"path/filepath"
	"strings"
)

func bridgePointer(root string) string {
	return filepath.ToSlash(filepath.Join(LauncherDir(root), "WPGameClientSDK_64.dll"))
}

func pointerRefersTo(root, raw string) bool {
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

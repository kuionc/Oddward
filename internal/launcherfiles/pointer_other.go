// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !linux && !windows

package launcherfiles

import (
	"os"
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
	got, err := filepath.Abs(filepath.FromSlash(raw))
	if err != nil {
		return false
	}
	want, err := filepath.Abs(filepath.Join(LauncherDir(root), "WPGameClientSDK_64.dll"))
	if err != nil {
		return false
	}
	if strings.EqualFold(filepath.Clean(got), filepath.Clean(want)) {
		return true
	}
	infoA, errA := os.Stat(got)
	infoB, errB := os.Stat(want)
	return errA == nil && errB == nil && os.SameFile(infoA, infoB)
}

// SPDX-License-Identifier: GPL-3.0-or-later
//go:build linux

package launcherfiles

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/nerv-base/Oddward/internal/cnlogin/winepath"
)

// bridgePointerFor returns the Windows path written to GameLauncher.config
// using the selected prefix's actual dosdevices mapping.
func bridgePointerFor(root, prefix string) (string, error) {
	bridge := filepath.Join(LauncherDir(root), "WPGameClientSDK_64.dll")
	if strings.TrimSpace(prefix) == "" {
		prefix = winepath.InferPrefix(root)
	}
	return winepath.HostToWindows(prefix, bridge)
}

func pointerRefersTo(root, prefix, raw string) bool {
	raw = strings.TrimSpace(raw)
	if raw == "" || strings.ContainsRune(raw, 0) {
		return false
	}
	expected := filepath.Join(LauncherDir(root), "WPGameClientSDK_64.dll")
	if strings.TrimSpace(prefix) == "" {
		prefix = winepath.InferPrefix(root)
	}
	var local string
	if len(raw) >= 3 && raw[1] == ':' && (raw[2] == '\\' || raw[2] == '/') {
		var err error
		local, err = winepath.WindowsToHost(prefix, raw)
		if err != nil {
			return false
		}
	} else if filepath.IsAbs(raw) {
		local = filepath.Clean(raw)
	} else {
		return false
	}
	return sameLocalPath(local, expected)
}

func sameLocalPath(a, b string) bool {
	a, b = filepath.Clean(a), filepath.Clean(b)
	if strings.EqualFold(a, b) {
		return true
	}
	infoA, errA := os.Stat(a)
	infoB, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(infoA, infoB)
}

// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package launcherfiles

import (
	"os"
	"path/filepath"
	"strings"
)

// bridgePointer returns the Windows path written to GameLauncher.config.
// Wine/Proton exposes the host filesystem root as Z:, which works for both
// prefix-internal and prefix-external game installations.
func bridgePointer(root string) string {
	bridge := filepath.Join(LauncherDir(root), "WPGameClientSDK_64.dll")
	return `Z:` + strings.ReplaceAll(filepath.Clean(bridge), "/", `\`)
}

func pointerRefersTo(root, raw string) bool {
	raw = strings.TrimSpace(raw)
	if raw == "" || strings.ContainsRune(raw, 0) {
		return false
	}
	expected := filepath.Join(LauncherDir(root), "WPGameClientSDK_64.dll")
	if local, ok := pointerLocalPath(root, raw); ok && sameLocalPath(local, expected) {
		return true
	}
	return false
}

func pointerLocalPath(root, raw string) (string, bool) {
	upper := strings.ToUpper(raw)
	switch {
	case strings.HasPrefix(upper, `Z:\`), strings.HasPrefix(upper, `Z:/`):
		rest := strings.TrimLeft(strings.ReplaceAll(raw[3:], `\`, "/"), "/")
		return filepath.Clean("/" + rest), true
	case len(raw) >= 3 && raw[1] == ':' && (raw[2] == '\\' || raw[2] == '/'):
		driveC := pointerDriveC(root)
		if driveC == "" {
			return "", false
		}
		rest := strings.TrimLeft(strings.ReplaceAll(raw[3:], `\`, "/"), "/")
		return filepath.Clean(filepath.Join(driveC, filepath.FromSlash(rest))), true
	case filepath.IsAbs(raw):
		return filepath.Clean(raw), true
	default:
		return "", false
	}
}

func pointerDriveC(root string) string {
	clean := filepath.Clean(root)
	parts := strings.Split(clean, string(filepath.Separator))
	for i, part := range parts {
		if strings.EqualFold(part, "drive_c") {
			return strings.Join(parts[:i+1], string(filepath.Separator))
		}
	}
	return ""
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

// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !linux && !windows

package gameinstall

import (
	"path/filepath"
)

func migrationBridge(target, _ string) (string, error) {
	return filepath.ToSlash(filepath.Join(target, "NTELauncher", "WPGameClientSDK_64.dll")), nil
}

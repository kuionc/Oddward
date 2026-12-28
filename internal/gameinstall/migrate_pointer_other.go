// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !linux && !windows

package gameinstall

import (
	"path/filepath"
)

func migrationBridge(target string) string {
	return filepath.ToSlash(filepath.Join(target, "NTELauncher", "WPGameClientSDK_64.dll"))
}

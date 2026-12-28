// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package gameinstall

import (
	"path/filepath"
	"strings"
)

// migrationBridge uses Wine's Z: mapping so the Windows game and helper can
// resolve the bridge regardless of whether the game lives inside the prefix.
func migrationBridge(target string) string {
	bridge := filepath.Join(target, "NTELauncher", "WPGameClientSDK_64.dll")
	return `Z:` + strings.ReplaceAll(filepath.Clean(bridge), "/", `\`)
}

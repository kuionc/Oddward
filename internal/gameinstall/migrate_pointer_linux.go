// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package gameinstall

import (
	"path/filepath"
	"strings"

	"github.com/nerv-base/Oddward/internal/cnlogin/winepath"
)

// migrationBridge resolves the Windows path of the helper bridge through the
// selected prefix's actual Wine drive mappings. Callers that do not know a
// prefix fall back to inference, preserving the Z: mapping for roots outside a
// prefix.
func migrationBridge(target, prefix string) (string, error) {
	bridge := filepath.Join(target, "NTELauncher", "WPGameClientSDK_64.dll")
	if strings.TrimSpace(prefix) == "" {
		prefix = winepath.InferPrefix(target)
	}
	return winepath.HostToWindows(prefix, bridge)
}

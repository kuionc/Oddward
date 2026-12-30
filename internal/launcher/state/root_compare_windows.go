//go:build windows

// SPDX-License-Identifier: GPL-3.0-or-later

package state

import (
	"path/filepath"
	"strings"
)

// Windows paths are case-insensitive and alias a trailing separator/dot.
func sameManagedRootPath(a, b string) bool {
	return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
}

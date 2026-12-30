//go:build !windows

// SPDX-License-Identifier: GPL-3.0-or-later

package state

import "path/filepath"

// Linux paths are case-sensitive; compare only cleaned path spellings.
func sameManagedRootPath(a, b string) bool {
	return filepath.Clean(a) == filepath.Clean(b)
}

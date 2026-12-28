// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !windows

package game

import (
	"fmt"
	"path/filepath"
	"strings"
)

// rejectUnsupportedPathForm rejects empty, NUL-containing and UNC-like POSIX
// paths before any filesystem access. Absolute POSIX paths and paths relative
// to the current directory are accepted; linked ancestors are rejected later.
func rejectUnsupportedPathForm(p string) error {
	if p == "" {
		return fmt.Errorf("path is empty")
	}
	if strings.ContainsRune(p, 0) {
		return fmt.Errorf("unsupported path form %q: contains a NUL byte", p)
	}
	if strings.HasPrefix(p, "//") {
		return fmt.Errorf("unsupported path form %q: UNC-like paths are not supported", p)
	}
	return nil
}

// volumeRoot returns the filesystem root of an absolute POSIX path.
func volumeRoot(p string) (string, error) {
	if !filepath.IsAbs(p) {
		return "", fmt.Errorf("unsupported path form %q: not an absolute path", p)
	}
	return string(filepath.Separator), nil
}

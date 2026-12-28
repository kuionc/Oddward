//go:build linux

// SPDX-License-Identifier: GPL-3.0-or-later
package gameinstall

import (
	"os"
	"path/filepath"
	"testing"
)

// blockPathForRemoval blocks directory mutations in the file's parent on Linux,
// where unlinking or renaming an open file succeeds.
func blockPathForRemoval(t *testing.T, path string) func() {
	t.Helper()
	parent := filepath.Dir(path)
	if err := os.Chmod(parent, 0o500); err != nil {
		t.Fatal(err)
	}
	done := false
	release := func() {
		if done {
			return
		}
		done = true
		_ = os.Chmod(parent, 0o700)
	}
	t.Cleanup(release)
	return release
}

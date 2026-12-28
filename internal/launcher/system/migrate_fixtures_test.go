// SPDX-License-Identifier: GPL-3.0-or-later

package system

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// migrationTestTarget returns an empty migration target. On Linux migration
// targets must live inside an existing usable Proton/Wine prefix.
func migrationTestTarget(t *testing.T) string {
	t.Helper()
	if runtime.GOOS != "linux" {
		return t.TempDir()
	}
	prefix := filepath.Join(t.TempDir(), "prefix")
	for _, dir := range []string{filepath.Join(prefix, "drive_c"), filepath.Join(prefix, "dosdevices")} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	target := filepath.Join(prefix, "drive_c", "migrated")
	if err := os.Mkdir(target, 0o700); err != nil {
		t.Fatal(err)
	}
	return target
}

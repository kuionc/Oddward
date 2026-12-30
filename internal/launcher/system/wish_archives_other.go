// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !windows

package system

import (
	"os"
	"path/filepath"
)

// replaceExport atomically replaces destination with stage. Both paths share a
// directory; syncing that directory makes the rename durable.
func replaceExport(stage, destination string) error {
	if err := os.Rename(stage, destination); err != nil {
		return err
	}
	dir, err := os.Open(filepath.Dir(destination))
	if err != nil {
		return err
	}
	syncErr := dir.Sync()
	closeErr := dir.Close()
	if syncErr != nil {
		return syncErr
	}
	return closeErr
}

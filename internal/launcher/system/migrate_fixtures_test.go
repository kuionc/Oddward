// SPDX-License-Identifier: GPL-3.0-or-later

package system

import (
	"testing"
)

// migrationTestTarget returns an empty migration target; the game directory
// no longer has to live inside a Proton prefix.
func migrationTestTarget(t *testing.T) string {
	t.Helper()
	return t.TempDir()
}

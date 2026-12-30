// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !windows && !linux

package game

import "errors"

// checkLocalVolume rejects selections on targets without a volume classifier so
// they never guess which volumes are local.
func checkLocalVolume(string) error {
	return errors.New("volume classification is unsupported on this platform")
}

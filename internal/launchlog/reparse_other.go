//go:build !windows

// SPDX-License-Identifier: GPL-3.0-or-later

package launchlog

import "os"

func isReparse(fi os.FileInfo) bool {
	return fi.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0
}

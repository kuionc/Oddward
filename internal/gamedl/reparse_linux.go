// SPDX-License-Identifier: GPL-3.0-or-later
//go:build linux

package gamedl

import "os"

func reparse(info os.FileInfo) bool {
	return info.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0
}

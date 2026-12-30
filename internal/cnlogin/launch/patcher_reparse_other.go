// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !windows

package launch

import "os"

func isReparsePoint(st os.FileInfo) bool {
	return st == nil || st.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0
}

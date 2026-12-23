// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !windows

package weboverlay

import "github.com/nerv-base/Oddward/internal/process"

// helperIdentity is only needed to authenticate a helper before Win32 window
// binding. Non-Windows platforms have no such binding yet, so a caller that
// requests BindWindow or EmbedWindow fails closed.
func helperIdentity(int) (process.Identity, error) {
	return process.Identity{}, ErrHelper
}

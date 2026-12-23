// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !windows

package session

// hostDisconnected recognizes host failures returned by non-Windows host
// implementations. No non-Windows host implementation exists yet.
func hostDisconnected(error) bool {
	return false
}

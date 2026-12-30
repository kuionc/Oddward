// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux && !(amd64 || arm64)

package desktopactivation

// Token is unavailable on Linux architectures without the MyGo GTK backend.
func Token() string { return "" }

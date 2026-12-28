// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !windows && !linux

package netcfg

// ReadSystemProxy has no system proxy backend on this target.
func ReadSystemProxy() SystemProxy { return SystemProxy{} }

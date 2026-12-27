// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package main

import (
	"path/filepath"
	"strings"

	"github.com/nerv-base/Oddward/internal/cnlogin/loginui"
	"github.com/nerv-base/Oddward/internal/cnlogin/weboverlay"
	"github.com/nerv-base/Oddward/internal/overlaywin"
)

// resolveLoginUI returns the executable and fixed role arguments for the
// isolated login window helper.
//
// By default it invokes the running launcher image itself with loginui.Mode
// (pure Go + MyGo Native UI). Passing an explicit -login-ui (or
// ODDWARD_LOGIN_UI) path overrides the helper executable.
func resolveLoginUI(executable, override string) (string, []string) {
	override = strings.TrimSpace(override)
	if override == "" {
		// Prefer the kernel's running image path over os.Executable() so a
		// renamed/replaced image still launches the exact matching binary.
		if image, err := overlaywin.CurrentImagePath(); err == nil && image != "" {
			return image, []string{loginui.Mode}
		}
		return executable, []string{loginui.Mode}
	}
	if absolute, err := filepath.Abs(override); err == nil {
		return absolute, nil
	}
	return override, nil
}

// resolveWebUI returns the running launcher image path and fixed role argument
// for the isolated Edge WebView2 in-game web activity overlay helper.
func resolveWebUI(executable string) (string, []string) {
	if image, err := overlaywin.CurrentImagePath(); err == nil && image != "" {
		return image, []string{weboverlay.Mode}
	}
	return executable, []string{weboverlay.Mode}
}

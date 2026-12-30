// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package main

import (
	"github.com/nerv-base/Oddward/internal/launcher"
)

type linuxLauncherWindow interface {
	Minimize()
	Close()
	Hide()
	Show()
	Focus()
	IsVisible() bool
	IsMinimized() bool
}

func restoreAfterTrayLoss(w linuxLauncherWindow, s *launcher.Shell) {
	if !s.Model.Closed && !w.IsVisible() && !s.TrayUsable() {
		s.WindowOperated()
		s.ShowWindow()
	}
}

func installLinuxWindowControls(w linuxLauncherWindow, s *launcher.Shell) {
	s.Minimize = func() {
		// Wayland has no minimize request, so a native call is a no-op under
		// compositors such as niri that also ship no taskbar. Keep the window
		// reachable through the tray instead and use native minimize only when
		// no tray host can restore it.
		if s.TrayUsable() {
			s.WindowOperated()
			w.Hide()
			return
		}
		w.Minimize()
	}
	s.CloseWindow = w.Close
	s.HideWindow = w.Hide
	s.ShowWindow = func() {
		w.Show()
		w.Focus()
	}
	s.WindowVisible = func() bool { return w.IsVisible() && !w.IsMinimized() }
}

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

func installLinuxWindowControls(w linuxLauncherWindow, s *launcher.Shell) {
	s.Minimize = w.Minimize
	s.CloseWindow = w.Close
	s.HideWindow = w.Hide
	s.ShowWindow = func() {
		w.Show()
		w.Focus()
	}
	s.WindowVisible = func() bool { return w.IsVisible() && !w.IsMinimized() }
}

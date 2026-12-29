// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package main

import (
	"github.com/egoist/mygo"

	"github.com/nerv-base/Oddward/internal/launcher"
	"github.com/nerv-base/Oddward/internal/launcher/state"
)

type linuxWindowLifecycle interface {
	OnClose(func(*mygo.CloseEvent)) func()
	OnClosed(func()) func()
	Hide()
	Invalidate()
}

func installLinuxWindowClose(w linuxWindowLifecycle, s *launcher.Shell, onClosed func()) {
	if onClosed != nil {
		w.OnClosed(onClosed)
	}
	w.OnClose(func(e *mygo.CloseEvent) {
		if s.Model.Closed {
			return
		}
		if s.Model.CloseToTray && s.TrayUsable() {
			e.PreventDefault()
			s.WindowOperated()
			w.Hide()
			return
		}
		previous := s.CloseWindow
		s.CloseWindow = nil
		s.Dispatch(state.Event{Kind: state.RequestQuit})
		s.CloseWindow = previous
		if !s.Model.Closed {
			e.PreventDefault()
			w.Invalidate()
		}
	})
}

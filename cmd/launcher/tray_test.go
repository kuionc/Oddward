// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"testing"

	"github.com/nerv-base/Oddward/internal/launcher"
	"github.com/nerv-base/Oddward/internal/launcher/state"
)

func TestQuitFromTrayClosesIdleAndBusyShell(t *testing.T) {
	for name, phase := range map[string]state.ManagedPhase{
		"idle-ready":    state.ManagedReady,
		"busy-starting": state.ManagedStarting,
	} {
		t.Run(name, func(t *testing.T) {
			shell := launcher.NewShell(state.InitialNormal())
			t.Cleanup(shell.Dispose)
			shell.Model.Managed.Phase = phase
			quitFromTray(shell)
			if !shell.Model.Closed {
				t.Fatalf("tray quit did not close shell: phase=%v overlay=%v", phase, shell.Model.Overlay)
			}
		})
	}
}

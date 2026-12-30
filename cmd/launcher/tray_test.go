// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"testing"

	"github.com/nerv-base/Oddward/internal/launcher"
	"github.com/nerv-base/Oddward/internal/launcher/state"
)

func TestLaunchFromTrayDoesNotPauseRunningUpdate(t *testing.T) {
	shell := launcher.NewShell(state.InitialNormal())
	t.Cleanup(shell.Dispose)
	shell.Model.Managed.Phase = state.ManagedReady
	shell.Model.Managed.Root = "/games/nte"
	shell.Model.Managed.RiskAccepted = true
	shell.Model.Download.Located = true
	shell.Model.Download.Kind, shell.Model.Download.Phase, shell.Model.Download.Stage = state.DownloadUpdate, state.DownloadRunning, state.StageNetwork
	if p := state.Present(shell.Model); p.Primary != "暂停下载" {
		t.Fatalf("fixture should be a formal update in progress: %+v", p)
	}
	shown := 0
	launchFromTray(shell, func() { shown++ })
	if shown != 1 {
		t.Fatalf("busy tray launch should show the main window: shown=%d", shown)
	}
	if shell.Model.Download.Phase != state.DownloadRunning || shell.Model.Managed.Phase != state.ManagedReady {
		t.Fatalf("tray launch changed busy state: download=%+v managed=%+v", shell.Model.Download, shell.Model.Managed)
	}
}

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

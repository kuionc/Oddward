// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package main

import (
	"testing"

	"github.com/egoist/mygo"

	"github.com/nerv-base/Oddward/internal/launcher"
	"github.com/nerv-base/Oddward/internal/launcher/state"
)

type fakeCloseWindow struct {
	fakeLinuxLauncherWindow
	closeFn  func(*mygo.CloseEvent)
	closedFn func()
}

func (w *fakeCloseWindow) OnClose(fn func(*mygo.CloseEvent)) func() {
	w.closeFn = fn
	return func() {}
}

func (w *fakeCloseWindow) OnClosed(fn func()) func() {
	w.closedFn = fn
	return func() {}
}

func (w *fakeCloseWindow) Invalidate() {}

func TestLinuxWindowCloseHidesToTrayAndFallsBackToQuitWithoutTrayHost(t *testing.T) {
	shell := launcher.NewShell(state.InitialNormal())
	t.Cleanup(shell.Dispose)
	shell.Model.Managed.Phase = state.ManagedReady
	shell.Model.CloseToTray = true
	shell.TrayAvailable = func() bool { return true }
	w := &fakeCloseWindow{fakeLinuxLauncherWindow: fakeLinuxLauncherWindow{visible: true}}
	disposed := 0
	installLinuxWindowClose(w, shell, func() { disposed++ })

	e := &mygo.CloseEvent{}
	w.closeFn(e)
	if !e.DefaultPrevented() || !w.hidden || w.visible {
		t.Fatalf("close with tray did not hide window: prevented=%v hidden=%v visible=%v", e.DefaultPrevented(), w.hidden, w.visible)
	}
	if shell.Model.Closed || disposed != 0 {
		t.Fatalf("hidden close quit launcher: closed=%v disposed=%d", shell.Model.Closed, disposed)
	}

	// Without a StatusNotifierWatcher/panel, hiding would strand the window;
	// closing falls back to the normal quit path.
	shell.TrayAvailable = func() bool { return false }
	e = &mygo.CloseEvent{}
	w.closeFn(e)
	if e.DefaultPrevented() || !shell.Model.Closed {
		t.Fatalf("close without tray host did not quit: prevented=%v closed=%v", e.DefaultPrevented(), shell.Model.Closed)
	}
	if w.closedFn != nil {
		w.closedFn()
	}
	if disposed != 1 {
		t.Fatalf("dispose calls = %d, want 1", disposed)
	}
}

func TestLinuxCloseButtonHidesToTrayOrQuits(t *testing.T) {
	shell := launcher.NewShell(state.InitialNormal())
	t.Cleanup(shell.Dispose)
	shell.Model.Managed.Phase = state.ManagedReady
	shell.Model.CloseToTray = true
	shell.TrayAvailable = func() bool { return true }
	w := &fakeCloseWindow{fakeLinuxLauncherWindow: fakeLinuxLauncherWindow{visible: true}}
	installLinuxWindowClose(w, shell, nil)
	if shell.RequestClose == nil {
		t.Fatal("close button handler was not installed")
	}

	shell.RequestClose()
	if !w.hidden || w.visible || w.closed || shell.Model.Closed {
		t.Fatalf("close button with tray did not hide window: hidden=%v visible=%v closed=%v modelClosed=%v",
			w.hidden, w.visible, w.closed, shell.Model.Closed)
	}

	shell.Model.CloseToTray = false
	w.visible = true
	shell.RequestClose()
	if !shell.Model.Closed || shell.Model.Overlay == state.ConfirmQuit {
		t.Fatalf("close button without close-to-tray did not request quit: closed=%v overlay=%v", shell.Model.Closed, shell.Model.Overlay)
	}
}

func TestLaunchFromTrayShowsWindowWhenPrimaryNeedsUI(t *testing.T) {
	shell := launcher.NewShell(state.InitialNormal())
	t.Cleanup(shell.Dispose)
	shell.Model.Page = state.LauncherSettings
	shown := 0
	launchFromTray(shell, func() { shown++ })
	if shown != 1 {
		t.Fatalf("tray launch from settings page did not show window: %d", shown)
	}
}

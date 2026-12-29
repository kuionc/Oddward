// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package main

import (
	"testing"

	"github.com/nerv-base/Oddward/internal/launcher"
)

type fakeLinuxLauncherWindow struct {
	visible        bool
	minimized      bool
	hidden         bool
	shown          bool
	focused        bool
	minimizedCalls int
	closed         bool
}

func (w *fakeLinuxLauncherWindow) Minimize()         { w.minimized = true; w.minimizedCalls++ }
func (w *fakeLinuxLauncherWindow) Close()            { w.closed = true }
func (w *fakeLinuxLauncherWindow) Hide()             { w.hidden = true; w.visible = false }
func (w *fakeLinuxLauncherWindow) Show()             { w.shown = true; w.visible = true; w.hidden = false }
func (w *fakeLinuxLauncherWindow) Focus()            { w.focused = true }
func (w *fakeLinuxLauncherWindow) IsVisible() bool   { return w.visible }
func (w *fakeLinuxLauncherWindow) IsMinimized() bool { return w.minimized }

func TestLinuxWindowControlsSupportHideRestoreAndVisibility(t *testing.T) {
	w := &fakeLinuxLauncherWindow{visible: true}
	shell := &launcher.Shell{}
	installLinuxWindowControls(w, shell)
	if shell.HideWindow == nil || shell.ShowWindow == nil || shell.WindowVisible == nil {
		t.Fatalf("window controls incomplete: hide=%v show=%v visible=%v", shell.HideWindow != nil, shell.ShowWindow != nil, shell.WindowVisible != nil)
	}
	if !shell.WindowVisible() {
		t.Fatal("visible window reported hidden")
	}
	shell.HideWindow()
	if !w.hidden || shell.WindowVisible() {
		t.Fatalf("hide did not update window state: hidden=%v visible=%v", w.hidden, shell.WindowVisible())
	}
	shell.ShowWindow()
	if !w.shown || !w.focused || !w.visible || !shell.WindowVisible() {
		t.Fatalf("show did not restore and focus window: %+v", w)
	}
	w.minimized = true
	if shell.WindowVisible() {
		t.Fatal("minimized window reported visible")
	}
}

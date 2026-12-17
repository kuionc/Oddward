// SPDX-License-Identifier: GPL-3.0-or-later
package launcher

import (
	"context"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/nerv-base/Oddward/internal/launcher/state"
)

func TestNativeEditionPicker(t *testing.T) {
	m := state.InitialNormal()
	m.Managed.Phase = state.ManagedUnlocated
	m.ReducedMotion = true
	s := NewShell(m)
	defer s.Dispose()
	tt := ui.NewTester(s.View, 1024, 631)
	if err := tt.Click("下载游戏"); err != nil {
		t.Fatal(err)
	}
	selected, ok := tt.AccessByRole(ui.RoleButton, "极致 · FHD，已选择")
	hd, found := tt.AccessByRole(ui.RoleButton, "高清 · HD")
	folder, _ := tt.AccessByRole(ui.RoleButton, "选择目录")
	if !ok || !found || hd.Disabled || selected.Bounds.X+selected.Bounds.W > hd.Bounds.X || hd.Bounds.Y+hd.Bounds.H > folder.Bounds.Y {
		t.Fatalf("edition picker: selected=%+v hd=%+v", selected, hd)
	}
	pixel := func(r ui.Rect) uint32 {
		red, green, blue, _ := tt.Image().At(int(r.X+9), int(r.Y+r.H/2)).RGBA()
		return red>>8<<16 | green>>8<<8 | blue>>8
	}
	before := pixel(selected.Bounds)
	if before == pixel(hd.Bounds) {
		t.Fatal("selection has no visible highlight")
	}
	if err := tt.Click("高清 · HD"); err != nil {
		t.Fatal(err)
	}
	tt.MoveTo(ui.Point{X: 1, Y: 1})
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleButton, "高清 · HD，已选择"); !ok || s.Model.Download.InstallBranch != state.GameEditionHD || pixel(selected.Bounds) == before {
		t.Fatal("edition change did not update selection")
	}
}

func TestNativeEditionGameSettings(t *testing.T) {
	for _, running := range []bool{false, true} {
		m := normalFixture(state.ManagedReady)
		m.ReducedMotion = true
		m.Download.Branch = state.GameEditionFHD
		m.Download.Current = "1.6.6"
		m.Download.GameRunning = running
		m.Download.Request = 1
		s := NewShell(m)
		defer s.Dispose()
		requests := make(chan DownloadRequest, 1)
		s.GameDownloads = downloadBackendFunc(func(ctx context.Context, r DownloadRequest, _ func(state.Event)) state.Event {
			if r.Effect.Kind == state.EffectDownloadPlan {
				requests <- r
			}
			return state.Event{}
		})
		tt := ui.NewTester(s.View, 1024, 631)
		if err := tt.Click("游戏设置"); err != nil {
			t.Fatal(err)
		}
		dialog, _ := tt.AccessByRole(ui.RoleDialog, "游戏设置")
		button, ok := tt.AccessByRole(ui.RoleButton, "下载并切换到高清")
		if !ok || button.Disabled != running || !tt.HasText("极致 · FHD") || button.Bounds.X+button.Bounds.W > dialog.Bounds.X+dialog.Bounds.W || button.Bounds.Y+button.Bounds.H > dialog.Bounds.Y+dialog.Bounds.H {
			t.Fatalf("running=%v switch=%+v", running, button)
		}
		if !running {
			if err := tt.Click("下载并切换到高清"); err != nil || s.Model.Overlay != state.NoOverlay || s.Model.Download.PendingBranch != state.GameEditionHD {
				t.Fatalf("switch failed: %v %+v", err, s.Model.Download)
			}
			if req := receiveDownload(t, requests); req.Branch != state.GameEditionHD || req.Effect.Kind != state.EffectDownloadPlan {
				t.Fatalf("switch request: %+v", req)
			}
		}
	}
}

// SPDX-License-Identifier: GPL-3.0-or-later

package launcher

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/nerv-base/Oddward/internal/launcher/state"
)

func TestOpeningHandoff(t *testing.T) {
	for _, mode := range []string{"finish", "esc", "click", "reduce", "system", "contrast", "opaque", "dialog"} {
		t.Run(mode, func(t *testing.T) {
			m := gameDataFixtureModel()
			m.AccentFollow = false
			m.ReducedMotion = mode == "reduce"
			m.Station.BeginWelcome("0.5.2-dev.3")
			s := NewShell(m)
			defer s.Dispose()
			s.PlayOpening = true
			tt := ui.NewTester(s.View, 1024, 631)
			tt.Frame()
			opening := func() bool { _, ok := tt.AccessByRole(ui.RoleButton, "跳过开场动画"); return ok }
			if mode != "reduce" {
				if !opening() || tt.HasText("愿意分享匿名使用统计吗？") {
					t.Fatal("开场应先于问候弹窗显示")
				}
				switch mode {
				case "esc":
					tt.Key(0, ui.KeyEscape)
				case "click":
					if err := tt.Click("跳过开场动画"); err != nil {
						t.Fatal(err)
					}
				case "system":
					tt.SetPreferences(ui.Preferences{ReduceMotion: true})
				case "contrast":
					tt.SetPreferences(ui.Preferences{HighContrast: true})
				case "opaque":
					tt.SetPreferences(ui.Preferences{ReduceTransparency: true})
				case "dialog":
					s.Dispatch(state.Event{Kind: state.RequestQuit})
				default:
					tt.Advance(900 * time.Millisecond)
					if !opening() {
						t.Fatal("开场过早消失")
					}
					tt.Advance(1100 * time.Millisecond)
				}
			}
			tt.Frame()
			if opening() {
				t.Fatal("开场仍在拦截操作")
			}
			if mode != "dialog" && (!tt.HasText("愿意分享匿名使用统计吗？") || s.Model.Station.Telemetry) {
				t.Fatal("结束开场必须保留待确认的问候弹窗")
			}
			tt.Advance(3 * time.Second)
			if opening() {
				t.Fatal("开场重复播放")
			}
		})
	}
}

func TestOpeningSignalAndHome(t *testing.T) {
	m := gameDataFixtureModel()
	m.AccentFollow = false
	s := NewShell(m)
	defer s.Dispose()
	s.PlayOpening = true
	tt := ui.NewTester(s.View, 1280, 720)
	tt.Frame()
	first := tt.Image().RGBAAt(640, 360)
	if first.G < 200 {
		t.Errorf("首帧缺少中央调谐光点: %v", first)
	}
	tt.Advance(950 * time.Millisecond)
	if tt.Image().RGBAAt(640, 360) == first {
		t.Error("唱片未覆盖起始信号")
	}
	tt.Advance(time.Second)
	if s.PlayOpening || s.Model.Page != state.Home || s.Model.Overlay != state.NoOverlay {
		t.Fatal("正常开场结束后应交回首页")
	}
}

func TestOpeningBeforeUpdateAndWelcome(t *testing.T) {
	m := settled(state.Ready)
	m.Update = state.UpdateState{Phase: state.SelfUpdateCurrent, Current: "0.5.2", ShowNotesAfterUpdate: true}
	m.Station.BeginWelcome(m.Update.Current)
	s := NewShell(m)
	defer s.Dispose()
	s.PlayOpening = true
	s.PostUpdatePromptPending = true
	s.PostUpdatePromptFrom = "0.5.1"
	tt := ui.NewTester(s.View, 1280, 720)
	tt.Frame()
	if s.Model.Overlay != state.NoOverlay {
		t.Fatal("更新说明抢占开场")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if s.Model.Overlay != state.UpdateDetails || tt.HasText("愿意分享匿名使用统计吗？") {
		t.Fatal("跳过后应先呈现待显示的更新说明")
	}
	s.Dispatch(state.Event{Kind: state.Dismiss})
	tt.Frame()
	if !tt.HasText("愿意分享匿名使用统计吗？") {
		t.Fatal("关闭更新说明后应显示问候")
	}
}

// SPDX-License-Identifier: GPL-3.0-or-later
package launcher

import (
	"context"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/nerv-base/Oddward/internal/launcher/state"
)

type welcomeReceiver struct {
	stationReceiver
	started chan struct{}
}

func (b welcomeReceiver) Active(context.Context) error {
	select {
	case b.started <- struct{}{}:
	default:
	}
	return nil
}

func TestCloudWelcomeWindow(t *testing.T) {
	for i, tag := range []string{"zh-Hans", "zh-Hant", "ja", "ko", "en"} {
		t.Run(tag, func(t *testing.T) {
			m := gameDataFixtureModel()
			m.AccentFollow = false
			m.ReducedMotion = true
			if i > 1 {
				m.Station.WelcomeVersion = "0.5.2-cloud.3"
				m.Station.Telemetry = true
			}
			s := NewShell(m)
			defer s.Dispose()
			backend := welcomeReceiver{started: make(chan struct{}, 2)}
			s.Telemetry = backend
			s.TelemetryVersion = "0.5.2-cloud.4"
			saved := make(chan state.StationPreferences, 2)
			s.SaveStation = func(p state.StationPreferences) error { saved <- p; return nil }
			s.PrepareWelcome(i != 0)
			s.syncStation()
			stationPortraits(t, s)
			tt := ui.NewTester(s.View, 1024, 631)
			tt.SetLocale(tag)
			defer tt.SetLocale("")
			tt.Advance(time.Second)
			tt.Frame()
			if !tt.HasText(Localize("匿名统计能帮助我们了解 Oddward 的使用情况。")) {
				t.Fatal("缺少简短的用途说明")
			}
			label := Localize("我同意参与匿名使用统计")
			if b, ok := tt.AccessByRole(ui.RoleCheckBox, label); !ok || !b.Checked || s.station.cancel != nil || len(saved) != 0 {
				t.Fatal("应预选并等待确认", tt.Texts())
			}
			title := Localize("欢迎使用 Oddward")
			if i != 0 {
				title = Localize("欢迎回来")
			}
			if dlg, ok := tt.AccessByRole(ui.RoleDialog, title); !ok || dlg.Bounds.Y < 0 || dlg.Bounds.Y+dlg.Bounds.H > 631 {
				t.Fatal("问候标题或弹窗位置有误", title)
			}
			if dir := os.Getenv("ODDWARD_REPORT_PREVIEW"); dir != "" {
				f, err := os.Create(filepath.Join(dir, "welcome-"+tag+".png"))
				if err != nil {
					t.Fatal(err)
				}
				defer f.Close()
				if err := png.Encode(f, tt.Image()); err != nil {
					t.Fatal(err)
				}
			}
			switch i {
			case 1:
				if clickFailed(tt, label) {
					t.Fatal("无法取消勾选")
				}
				tt.Frame()
				if clickFailed(tt, Localize("保持关闭并继续")) {
					t.Fatal("关闭后无法继续", tt.Texts())
				}
			case 2:
				tt.Key(0, ui.KeyEscape)
			case 3:
				if clickFailed(tt, Localize("暂不开启")) {
					t.Fatal("无法拒绝")
				}
			default:
				if clickFailed(tt, Localize("同意并继续")) {
					t.Fatal("无法同意")
				}
			}
			want := i == 0 || i == 4
			select {
			case p := <-saved:
				if p.Telemetry != want || p.WelcomeVersion != s.TelemetryVersion {
					t.Fatal("写入选择错误")
				}
			case <-time.After(time.Second):
				t.Fatal("未保存选择", tt.Texts())
			}
			s.station.writes.Wait()
			s.syncStation()
			tt.Frame()
			if _, ok := tt.AccessByRole(ui.RoleCheckBox, label); ok || s.Model.Station.Welcome.Version != "" || (s.station.cancel != nil) != want {
				t.Fatal("保存后状态错误")
			}
			if want {
				select {
				case <-backend.started:
				case <-time.After(time.Second):
					t.Fatal("同意后没有调度统计")
				}
			} else if len(backend.started) > 0 {
				t.Fatal("拒绝后不应调度统计")
			}
		})
	}
}

func TestCloudWelcomeUnavailablePreferences(t *testing.T) {
	m := state.Initial()
	m.Station.SaveFailed = true
	m.Station.Telemetry = true
	s := NewShell(m)
	defer s.Dispose()
	s.Telemetry = welcomeReceiver{started: make(chan struct{}, 1)}
	s.TelemetryVersion = "0.5.2-cloud.4"
	s.SaveStation = func(state.StationPreferences) error { return nil }
	s.PrepareWelcome(true)
	s.syncStation()
	if s.station.cancel != nil || s.Model.Station.Telemetry {
		t.Fatal("无法保存偏好时不应启动统计")
	}
}

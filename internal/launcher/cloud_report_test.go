// SPDX-License-Identifier: GPL-3.0-or-later
package launcher

import (
	"context"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/nerv-base/Oddward/internal/launcher/state"
)

type cloudFake struct {
	stationReceiver
	sent chan [3]string
}

func (cloudFake) ValidReport(message, details string) bool {
	return message == "" || message == "Gallery freezes on zoom"
}

type previewJournal struct{}

func (previewJournal) Failure(part, old, next string) {}
func (previewJournal) Clear()                         {}
func (previewJournal) Phase(download, managed uint8)  {}
func (previewJournal) Snapshot(download, managed uint8) string {
	return "T-043s launcher start\nT-011s gallery timeout\nT-000s D0.M3"
}

func (c cloudFake) ReportDetails(_ context.Context, code, id, message, diagnostics, log string) (string, error) {
	c.sent <- [3]string{message, diagnostics, log}
	return id, nil
}
func TestCloudFeedback(t *testing.T) {
	for _, tag := range []string{"zh-Hans", "zh-Hant", "ja", "ko", "en"} {
		t.Run(tag, func(t *testing.T) {
			m := gameDataFixtureModel()
			m.AccentFollow = false
			m.ReducedMotion = true
			s := NewShell(m)
			defer s.Dispose()
			fake := cloudFake{stationReceiver{make(chan string, 1)}, make(chan [3]string, 1)}
			s.Telemetry = fake
			s.CloudLog = previewJournal{}
			s.TelemetryVersion = "0.5.2-cloud.2"
			s.CloudSystem = "win=22631;arch=amd64"
			s.TelemetryURL = "https://in.example.com"
			s.syncStation()
			s.Dispatch(state.Event{Kind: state.Navigate, Page: state.LauncherSettings})
			s.selectSettingsSection(state.SettingsAbout)
			tt := ui.NewTester(s.View, 1024, 631)
			tt.SetLocale(tag)
			defer tt.SetLocale("")
			tt.Advance(time.Second)
			s.Dispatch(state.Event{Kind: state.StationReport, StationIndex: 3})
			tt.Frame()
			if clickFailed(tt, Localize("问题描述")) {
				t.Fatal("缺少可编辑的问题描述")
			}
			tt.Type("12345678910")
			tt.Frame()
			if b, ok := tt.AccessByRole(ui.RoleButton, Localize("确认提交")); !ok || !b.Disabled {
				t.Fatal("包含手机号时不允许发送")
			}
			tt.Key(0, ui.KeyEscape)
			tt.Frame()
			s.Dispatch(state.Event{Kind: state.StationReport, StationIndex: 3})
			tt.Frame()
			if clickFailed(tt, Localize("问题描述")) {
				t.Fatal("重新打开失败")
			}
			tt.Type("Gallery freezes on zoom")
			tt.Frame()
			if b, ok := tt.AccessByRole(ui.RoleSwitch, Localize("附带诊断和脱敏日志")); !ok || !b.Checked {
				t.Fatal("问题上报默认包含诊断和脱敏日志")
			}
			if clickFailed(tt, Localize("附带诊断和脱敏日志")) {
				t.Fatal("无法取消附件")
			}
			tt.Frame()
			if _, diagnosis, attachment := s.station.feedback.payload(); diagnosis != "" || attachment != "" {
				t.Fatal("取消后仍附带日志")
			}
			if clickFailed(tt, Localize("附带诊断和脱敏日志")) {
				t.Fatal("无法恢复附件")
			}
			tt.Advance(time.Second)
			tt.Frame()
			_, _, preview := s.station.feedback.payload()
			if !strings.Contains(preview, "gallery timeout") || strings.Contains(preview, "private") {
				t.Fatal(preview)
			}
			if out := os.Getenv("ODDWARD_REPORT_PREVIEW"); out != "" {
				f, err := os.Create(filepath.Join(out, "report-"+tag+".png"))
				if err != nil {
					t.Fatal(err)
				}
				defer f.Close()
				if err := png.Encode(f, tt.Image()); err != nil {
					t.Fatal(err)
				}
			}
			if len(fake.sent) != 0 || clickFailed(tt, Localize("确认提交")) {
				t.Fatal("报告提交时机有误", tt.Texts())
			}
			select {
			case data := <-fake.sent:
				if data[2] != preview || data[0] != "Gallery freezes on zoom" || !strings.Contains(data[1], ";arch=amd64;events=") {
					t.Fatal(data)
				}
			case <-time.After(time.Second):
				t.Fatal("增强上报未送达")
			}
		})
	}
}

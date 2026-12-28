// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package launcher

import (
	"context"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/nerv-base/Oddward/internal/launcher/state"
)

type fakeProtonBackend struct {
	saved  []state.ProtonSettings
	detect state.ProtonDetection
	err    error
}

func (f *fakeProtonBackend) SaveProtonSettings(_ context.Context, settings state.ProtonSettings) error {
	if f.err != nil {
		return f.err
	}
	f.saved = append(f.saved, settings)
	return nil
}

func (f *fakeProtonBackend) DetectProton(context.Context) (state.ProtonDetection, error) {
	return f.detect, f.err
}

func protonSettingsFixture() state.Model {
	m := normalFixture(state.ManagedReady)
	m.ReducedMotion = true
	m.Proton = state.ProtonSettingsState{
		Settings:     state.DefaultProtonSettings(),
		Capabilities: state.ProtonCapabilities{HasGamescope: true, HasNVIDIA: true, HasGameMode: true, HasMangoHud: true},
		Loaded:       true,
	}
	return m
}

func TestProtonSettingsPageVisibleOnLinuxAndEditsSaved(t *testing.T) {
	m := protonSettingsFixture()
	s := NewShell(m)
	t.Cleanup(s.Dispose)
	backend := &fakeProtonBackend{detect: state.ProtonDetection{Capabilities: state.ProtonCapabilities{HasGamescope: true}}}
	backend.detect.SetCandidates([]string{"/opt/dw-proton/proton"})
	s.ProtonBackend = backend
	tt := ui.NewTester(s.View, 1280, 1600)
	if err := tt.Click("启动器设置"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Proton"); err != nil {
		t.Fatal(err)
	}
	if s.Model.Page != state.LauncherSettings || s.Model.SettingsSection != state.SettingsProton {
		t.Fatalf("section = %v page = %v", s.Model.SettingsSection, s.Model.Page)
	}
	for _, want := range []string{"Proton 启动", "运行环境", "启动包装器", "性能与兼容性", "自定义环境变量"} {
		if !tt.HasText(want) {
			t.Errorf("missing text %q", want)
		}
	}
	for _, label := range []string{"Wayland", "SDL 控制器输入", "Gamescope", "GameMode", "MangoHud", "启用 FSYNC", "启用 ESYNC", "PRIME 独显渲染"} {
		if _, ok := tt.AccessByRole(ui.RoleSwitch, label); !ok {
			t.Errorf("missing switch %q", label)
		}
	}
	// Defaults expose Wayland and SDL on, and preserve unsaved form edits across sections.
	wayland, _ := tt.AccessByRole(ui.RoleSwitch, "Wayland")
	if !wayland.Checked {
		t.Fatal("Wayland default should be on")
	}
	if err := tt.Click("Wayland"); err != nil {
		t.Fatal(err)
	}
	if s.ProtonForm.UseWayland || s.Model.Proton.Settings.UseWayland != true {
		t.Fatal("editing form must not change saved state")
	}
	scrollProtonTo(t, tt, "保存")
	if err := tt.Click("保存"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "proton saved", func() bool { return s.Model.Proton.Saved })
	if len(backend.saved) != 1 || backend.saved[0].UseWayland {
		t.Fatalf("saved = %+v", backend.saved)
	}
	if !tt.HasText("Proton 设置已保存，下次启动游戏生效") {
		t.Fatal("missing saved confirmation")
	}
}

func TestProtonSettingsDetectRefreshesCapabilitiesAndCandidates(t *testing.T) {
	m := protonSettingsFixture()
	s := NewShell(m)
	t.Cleanup(s.Dispose)
	backend := &fakeProtonBackend{}
	backend.detect = state.ProtonDetection{Capabilities: state.ProtonCapabilities{HasGamescope: true, HasNTSync: true}}
	backend.detect.SetCandidates([]string{"/steam/Proton/proton"})
	s.ProtonBackend = backend
	tt := ui.NewTester(s.View, 1280, 1600)
	s.Dispatch(state.Event{Kind: state.Navigate, Page: state.LauncherSettings})
	s.selectSettingsSection(state.SettingsProton)
	tt.Frame()
	scrollProtonTo(t, tt, "重新检测")
	if err := tt.Click("重新检测"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "proton detected", func() bool { return !s.Model.Proton.Detecting && s.Model.Proton.CandidateCount == 1 })
	if !s.Model.Proton.Capabilities.HasNTSync || s.Model.Proton.Candidates[0] != "/steam/Proton/proton" {
		t.Fatalf("detection = %+v", s.Model.Proton)
	}
}

func scrollProtonTo(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	box, ok := tt.Find(label)
	if !ok {
		t.Fatalf("missing %q", label)
	}
	tt.Scroll(ui.Point{X: 650, Y: 400}, 0, box.Y-310)
	tt.Advance(time.Second)
	tt.Frame()
}

func TestProtonSettingsDisablesUnavailableTools(t *testing.T) {
	m := normalFixture(state.ManagedReady)
	m.ReducedMotion = true
	m.Proton = state.ProtonSettingsState{Settings: state.DefaultProtonSettings(), Loaded: true}
	s := NewShell(m)
	t.Cleanup(s.Dispose)
	tt := ui.NewTester(s.View, 1280, 1600)
	s.Dispatch(state.Event{Kind: state.Navigate, Page: state.LauncherSettings})
	s.selectSettingsSection(state.SettingsProton)
	tt.Frame()
	scrollProtonTo(t, tt, "Gamescope")
	if sw, ok := tt.AccessByRole(ui.RoleSwitch, "Gamescope"); !ok || !sw.Disabled {
		t.Fatalf("Gamescope switch = %+v, %v; want disabled", sw, ok)
	}
	if !tt.HasText("未检测到 gamescope，安装后才能启用。") {
		t.Fatal("missing missing-gamescope hint")
	}
	scrollProtonTo(t, tt, "DLSS 升级")
	if sw, ok := tt.AccessByRole(ui.RoleSwitch, "DLSS 升级"); !ok || !sw.Disabled {
		t.Fatalf("DLSS switch = %+v, %v; want disabled", sw, ok)
	}
	if !tt.HasText("未检测到 NVIDIA 驱动，DLSS 与 Vulkan Reflex 选项已禁用。") {
		t.Fatal("missing NVIDIA-only hint")
	}
}

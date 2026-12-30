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

type fakeAccountStorageBackend struct {
	status    state.AccountBackendStatus
	saved     []string
	detectErr error
	saveErr   error
	calls     int
}

func (f *fakeAccountStorageBackend) SaveAccountStorage(_ context.Context, backend string) error {
	if f.saveErr != nil {
		return f.saveErr
	}
	f.saved = append(f.saved, backend)
	return nil
}

func (f *fakeAccountStorageBackend) DetectAccountStorage(context.Context) (state.AccountBackendStatus, error) {
	f.calls++
	return f.status, f.detectErr
}

func TestProtonSettingsShowsLinuxAccountBackendCardAndSaves(t *testing.T) {
	m := protonSettingsFixture()
	m.Proton.Account = state.AccountBackendState{
		Loaded: true,
		Status: state.AccountBackendStatus{
			Stored: "auto", Effective: "auto", ActiveStorageKind: "memory",
			SecretServiceAvailable: false, SecretServiceError: "The name is not activatable",
			BitwardenAvailable: false, BitwardenError: "Bitwarden CLI is not logged in; run bw login first",
		},
	}
	s := NewShell(m)
	t.Cleanup(s.Dispose)
	backend := &fakeProtonBackend{detect: state.ProtonDetection{}}
	accountsBackend := &fakeAccountStorageBackend{status: state.AccountBackendStatus{
		Stored: "bitwarden", Effective: "bitwarden", ActiveStorageKind: "memory",
		SecretServiceAvailable: true, BitwardenAvailable: true, BitwardenSummary: "已解锁",
	}}
	s.ProtonBackend = backend
	s.AccountStorageBackend = accountsBackend
	tt := ui.NewTester(s.View, 1280, 2400)
	s.Dispatch(state.Event{Kind: state.Navigate, Page: state.LauncherSettings})
	s.selectSettingsSection(state.SettingsProton)
	tt.Frame()
	for _, want := range []string{
		"Linux 账号存储（主密钥后端）", "下次启动生效：自动（优先 Secret Service，其次 Bitwarden）",
		"当前会话存储：内存会话（不持久化）", "当前为内存会话：账号不会持久化，塔吉多关联与抽卡同步不可用。",
		"不可用：The name is not activatable", "不可用：Bitwarden CLI is not logged in; run bw login first",
	} {
		if !tt.HasText(want) {
			t.Errorf("missing account backend text %q", want)
		}
	}
	for _, label := range []string{"自动（优先 Secret Service，其次 Bitwarden）", "Secret Service", "Bitwarden", "重新检测后端"} {
		if _, ok := tt.AccessByRole(ui.RoleButton, label); !ok {
			t.Errorf("missing account backend button %q", label)
		}
	}
	scrollProtonTo(t, tt, "重新检测后端")
	if err := tt.Click("Bitwarden"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "account backend saved", func() bool { return s.Model.Proton.Account.Saved })
	if len(accountsBackend.saved) != 1 || accountsBackend.saved[0] != "bitwarden" {
		t.Fatalf("saved backends = %v", accountsBackend.saved)
	}
	if !tt.HasText("账号存储后端已保存，下次启动生效") {
		t.Fatal("missing account backend saved message")
	}
	scrollProtonTo(t, tt, "重新检测后端")
	if err := tt.Click("重新检测后端"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "account backend detected", func() bool {
		return accountsBackend.calls > 0 && !s.Model.Proton.Account.Detecting && s.Model.Proton.Account.Status.Stored == "bitwarden"
	})
	if !tt.HasText("Bitwarden：可用（已解锁）") {
		t.Fatal("missing Bitwarden available summary")
	}
}

func TestAccountBackendCardShowsStorageLocationsAndAccountBackends(t *testing.T) {
	m := protonSettingsFixture()
	m.Station.Privacy = false
	m.HomeAccounts.Count = 1
	m.HomeAccounts.Accounts[0] = state.SavedAccount{ID: "saved-1", Label: "测试账号", Protection: "secret-service"}
	m.Proton.Account = state.AccountBackendState{
		Loaded: true,
		Status: state.AccountBackendStatus{
			Stored: "bitwarden", Effective: "bitwarden", ActiveStorageKind: "bitwarden",
			BitwardenAvailable: true, BitwardenSummary: "已解锁",
		},
	}
	s := NewShell(m)
	t.Cleanup(s.Dispose)
	s.LocalDataDir = "/tmp/oddward-data"
	opened := ""
	s.OpenFolder = func(path string) { opened = path }
	tt := ui.NewTester(s.View, 1280, 2400)
	s.Dispatch(state.Event{Kind: state.Navigate, Page: state.LauncherSettings})
	s.selectSettingsSection(state.SettingsProton)
	tt.Frame()
	for _, want := range []string{
		"主密钥位置：Bitwarden 安全笔记：Oddward Accounts Master Key",
		"加密账号数据：/tmp/oddward-data/oddward.db",
		"账号镜像目录：/tmp/oddward-data/accounts",
		"已保存账号加密方式：",
		"测试账号 — Secret Service",
		"有已保存账号由其他后端加密，当前无法读取。",
	} {
		if !tt.HasText(want) {
			t.Errorf("missing account storage text %q", want)
		}
	}
	scrollProtonTo(t, tt, "打开文件夹")
	if err := tt.Click("打开文件夹"); err != nil {
		t.Fatal(err)
	}
	if opened != "/tmp/oddward-data" {
		t.Fatalf("opened folder = %q, want account data directory", opened)
	}
}

// SPDX-License-Identifier: GPL-3.0-or-later

package launcher

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/nerv-base/Oddward/internal/launcher/state"
)

func TestLauncherSettingsSwitchesSectionsInPlace(t *testing.T) {
	m := normalFixture(state.ManagedReady)
	m.ReducedMotion = true
	s := NewShell(m)
	t.Cleanup(s.Dispose)
	tt := ui.NewTester(s.View, 1024, 631)
	for _, step := range []struct{ click, text string }{
		{"启动器设置", "关闭窗口时最小化到托盘"},
		{"外观", "动态背景"},
		{"下载与网络", "跟随系统"},
		{"文件", "游戏安装"},
		{"关于", "GPL-3.0-or-later"},
		{"常规", "关闭窗口时最小化到托盘"},
	} {
		if err := tt.Click(step.click); err != nil {
			t.Fatal(err)
		}
		if s.Model.Overlay != state.NoOverlay || s.Model.Page != state.LauncherSettings || !tt.HasText(step.text) {
			t.Fatalf("%s must show %q in the launcher settings page, page=%v overlay=%v", step.click, step.text, s.Model.Page, s.Model.Overlay)
		}
		if _, ok := tt.AccessByRole(ui.RoleDialog, "启动器设置"); ok {
			t.Fatal("launcher settings must not be modal")
		}
	}
	if err := tt.Click("游戏主页"); err != nil || s.Model.Page != state.Home {
		t.Fatalf("the main rail must stay actionable in settings: %v, page=%v", err, s.Model.Page)
	}
	if err := tt.Click("启动器设置"); err != nil {
		t.Fatal(err)
	}
	for _, label := range []string{"背景来源", "状态预览", "开发工具 · 仅模拟交互流程"} {
		if tt.HasText(label) {
			t.Errorf("regular settings expose %q", label)
		}
	}
}

func TestLauncherSettingsOnlyShowsLauncherControls(t *testing.T) {
	m := normalFixture(state.ManagedReady)
	m.ReducedMotion = true
	s := NewShell(m)
	t.Cleanup(s.Dispose)
	tt := ui.NewTester(s.View, 1024, 631)
	if err := tt.Click("启动器设置"); err != nil {
		t.Fatal(err)
	}
	if s.Model.Page != state.LauncherSettings || s.Model.Overlay != state.NoOverlay {
		t.Fatal("launcher settings must occupy its own page")
	}
	for _, want := range []struct {
		role  ui.AccessRole
		label string
	}{
		{ui.RoleTab, "常规"}, {ui.RoleTab, "外观"}, {ui.RoleTab, "下载与网络"}, {ui.RoleTab, "文件"}, {ui.RoleTab, "关于"},
	} {
		if _, ok := tt.AccessByRole(want.role, want.label); !ok {
			t.Errorf("missing launcher settings control %q", want.label)
		}
	}
	if err := tt.Click("外观"); err != nil {
		t.Fatal(err)
	}
	for _, want := range []struct {
		role  ui.AccessRole
		label string
	}{
		{ui.RoleSwitch, "动态背景"}, {ui.RoleSwitch, "减少动态效果"}, {ui.RoleSwitch, "强调色跟随版本主视觉"},
	} {
		if _, ok := tt.AccessByRole(want.role, want.label); !ok {
			t.Errorf("missing launcher settings control %q", want.label)
		}
	}
	for _, label := range []string{"下载设置", "高级启动诊断", "启动 Plugin 宿主", "使用 Plugin 模式"} {
		if _, ok := tt.Find(label); ok {
			t.Errorf("launcher settings exposes %q", label)
		}
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, "游戏目录"); ok {
		t.Fatal("launcher settings exposes the game directory picker")
	}
}

func TestLauncherUpdateDetailsCenteredModal(t *testing.T) {
	m := normalFixture(state.ManagedReady)
	m.ReducedMotion = true
	m.Update.Phase, m.Update.Version = state.SelfUpdateAvailable, "0.2.0"
	s := NewShell(m)
	t.Cleanup(s.Dispose)
	tt := ui.NewTester(s.View, 1024, 631)
	for _, label := range []string{"启动器设置", "关于", "查看更新"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	dialog, ok := tt.AccessByRole(ui.RoleDialog, "Oddward 更新")
	if !ok {
		t.Fatal("expected centered update modal dialog")
	}
	r := dialog.Bounds
	if r.W < 800 || r.H < 500 || !near(r.X+r.W/2, 512, 2) || !near(r.Y+r.H/2, 315.5, 2) {
		t.Fatalf("expected wide centered update modal in 1024x631 window, got %+v", r)
	}
}

func TestHomeGameSettingsRoutes(t *testing.T) {
	m := normalFixture(state.ManagedReady)
	m.ReducedMotion = true
	s := NewShell(m)
	t.Cleanup(s.Dispose)
	tt := ui.NewTester(s.View, 1024, 631)
	click := func(label string) {
		t.Helper()
		button, ok := tt.AccessByRole(ui.RoleButton, label)
		if !ok || button.Disabled {
			t.Fatalf("button %q unavailable", label)
		}
		r := button.Bounds
		tt.ClickAt(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
	}
	var shell ui.Rect
	wantDialog := func(label string) {
		t.Helper()
		dialog, ok := tt.AccessByRole(ui.RoleDialog, label)
		r := dialog.Bounds
		if !ok || r.X < 24 || r.Y < 24 || !near(r.X+r.W/2, 512, 1) || !near(r.Y+r.H/2, 315.5, 1) {
			t.Fatalf("expected %q centered in the whole 1024×631 window, found=%t bounds=%+v", label, ok, r)
		}
		if label == "游戏设置" {
			if !near(r.W, 683, 12) || !near(r.H, 454, 12) {
				t.Fatalf("expected game settings to occupy about two-thirds of the width and 72%% of the height, bounds=%+v", r)
			}
			if shell == (ui.Rect{}) {
				shell = r
			} else if shell != r {
				t.Fatalf("game settings changed bounds from %+v to %+v", shell, r)
			}
		}
	}

	click("游戏设置")
	wantDialog("游戏设置")
	if _, ok := tt.AccessByRole(ui.RoleTab, "基本信息"); ok {
		t.Fatal("game settings is a single page now; it must not carry launcher-style tabs")
	}
	path, hasPath := tt.Find(m.Managed.Root)
	if !hasPath || path.X+path.W > shell.X+shell.W {
		t.Fatalf("expected the known game path inside the dialog, found=%t bounds=%+v", hasPath, path)
	}
	for _, label := range []string{"动态背景", "减少动态效果", "检查更新", "网络", "关于", "状态预览", "下载设置"} {
		if _, ok := tt.Find(label); ok {
			t.Errorf("game settings exposes launcher control %q", label)
		}
	}
	click("定位游戏")
	wantDialog("游戏设置")
	if browse, ok := tt.AccessByRole(ui.RoleButton, "浏览游戏目录"); !ok || browse.Disabled || browse.Bounds.X < shell.X || browse.Bounds.X+browse.Bounds.W > shell.X+shell.W {
		t.Fatalf("game settings must show the existing directory picker: found=%t browse=%+v path=%+v shell=%+v", ok, browse.Bounds, path, shell)
	}
	// A previous directory check can report a long diagnostic. Actions should
	// stay visible while the message scrolls in the dialog body.
	detail := "无法检查所选目录，请查看游戏目录或重新选择已有安装。 "
	for range 5 {
		detail += detail
	}
	s.Model.Managed.Error = detail
	s.markDirty(dirtyOverlay)
	tt.Frame()
	if apply, ok := tt.AccessByRole(ui.RoleButton, "定位此目录"); !ok || apply.Bounds.Y+apply.Bounds.H > shell.Y+shell.H-24 {
		t.Fatalf("directory settings must show its locate action when a long error is present, found=%t bounds=%+v", ok, apply.Bounds)
	}
	click("返回")
	s.Model.Managed.Error = ""
	s.markDirty(dirtyOverlay)
	wantDialog("游戏设置")
	click("关闭面板")
	if s.Model.Overlay != state.NoOverlay || s.Model.Page != state.Home {
		t.Fatalf("closing game settings must return to home, overlay=%v page=%v", s.Model.Overlay, s.Model.Page)
	}

	click("游戏设置")
	tt.Key(0, ui.KeyEscape)
	if s.Model.Overlay != state.NoOverlay || s.Model.Page != state.Home {
		t.Fatalf("Escape must close the modal and return to home, overlay=%v page=%v", s.Model.Overlay, s.Model.Page)
	}
	click("游戏设置")
	tt.ClickAt(ui.Point{X: 1, Y: 1})
	if s.Model.Overlay != state.NoOverlay || s.Model.Page != state.Home {
		t.Fatalf("a backdrop click must dismiss the modal, overlay=%v page=%v", s.Model.Overlay, s.Model.Page)
	}
}

type fakeTajiduoSettingsBackend struct {
	mu            sync.Mutex
	status        WishLinkStatus
	failKeepalive bool
	autoCalls     []bool
	keepCalls     []bool
	started       int
	onStateChange func()
}

func (f *fakeTajiduoSettingsBackend) Status(context.Context) (WishLinkStatus, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.status, nil
}
func (f *fakeTajiduoSettingsBackend) SendSMS(context.Context, string, string) error       { return nil }
func (f *fakeTajiduoSettingsBackend) Login(context.Context, string, string, string) error { return nil }
func (f *fakeTajiduoSettingsBackend) LoginSaved(context.Context, string) error            { return nil }
func (f *fakeTajiduoSettingsBackend) Roles(context.Context, string) ([]WishLinkRole, error) {
	return nil, nil
}
func (f *fakeTajiduoSettingsBackend) Bind(context.Context, string, string) error     { return nil }
func (f *fakeTajiduoSettingsBackend) Complete(context.Context, string, string) error { return nil }
func (f *fakeTajiduoSettingsBackend) Cancel(context.Context, string) error           { return nil }
func (f *fakeTajiduoSettingsBackend) Unlink(context.Context, string) error           { return nil }
func (f *fakeTajiduoSettingsBackend) Fetch(context.Context, string, string) (WishImportReport, error) {
	return WishImportReport{}, nil
}
func (f *fakeTajiduoSettingsBackend) SetAutoRecover(_ context.Context, _ string, enabled bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.autoCalls = append(f.autoCalls, enabled)
	f.status.AutoRecover = enabled
	return nil
}
func (f *fakeTajiduoSettingsBackend) SetKeepalive(_ context.Context, _ string, enabled bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.keepCalls = append(f.keepCalls, enabled)
	if f.failKeepalive {
		return errors.New("disk full")
	}
	f.status.Keepalive = enabled
	return nil
}
func (f *fakeTajiduoSettingsBackend) StartKeepalive() {
	f.mu.Lock()
	f.started++
	f.mu.Unlock()
}
func (f *fakeTajiduoSettingsBackend) SetOnStateChange(fn func()) {
	f.mu.Lock()
	f.onStateChange = fn
	f.mu.Unlock()
}

func TestLauncherSettingsTajiduoSessionUnlinkedDisabled(t *testing.T) {
	m := normalFixture(state.ManagedReady)
	m.ReducedMotion = true
	s := NewShell(m)
	t.Cleanup(s.Dispose)
	tt := ui.NewTester(s.View, 1280, 720)
	if err := tt.Click("启动器设置"); err != nil {
		t.Fatal(err)
	}
	for _, label := range []string{"登录失效时自动恢复", "后台低频保持塔吉多登录"} {
		sw, ok := tt.AccessByRole(ui.RoleSwitch, label)
		if !ok {
			t.Fatalf("missing Tajiduo session switch %q", label)
		}
		if !sw.Disabled || sw.Checked {
			t.Fatalf("switch %q when unlinked: disabled=%t checked=%t, want disabled=true checked=false", label, sw.Disabled, sw.Checked)
		}
	}
	// High-contrast + reduced transparency must keep the card readable and accessible.
	tt.SetPreferences(ui.Preferences{HighContrast: true, ReduceTransparency: true, ReduceMotion: true})
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleSwitch, "登录失效时自动恢复"); !ok {
		t.Fatal("Tajiduo session switch missing under high contrast")
	}
}

func TestLauncherSettingsTajiduoSessionLinkedToggleRollbackAndPassiveRefresh(t *testing.T) {
	m := normalFixture(state.ManagedReady)
	m.ReducedMotion = true
	m.HomeAccounts.Count = 1
	m.HomeAccounts.Current = "acct-1"
	m.HomeAccounts.Accounts[0] = state.SavedAccount{ID: "acct-1", Label: "138****0000"}
	s := NewShell(m)
	t.Cleanup(s.Dispose)

	fb := &fakeTajiduoSettingsBackend{
		status: WishLinkStatus{AccountID: "acct-1", RoleID: "123", Linked: true},
	}
	s.WishLinkBackend = fb
	s.TajiduoSessionBackend = fb

	tt := ui.NewTester(s.View, 1280, 720)
	if err := tt.Click("启动器设置"); err != nil {
		t.Fatal(err)
	}

	waitFor := func(desc string, cond func() bool) {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			tt.Frame()
			if cond() {
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %s", desc)
	}

	waitFor("linked status loaded in general settings", func() bool {
		return s.Model.Wish.Link.Phase == state.WishLinked
	})

	fb.mu.Lock()
	started := fb.started
	fb.mu.Unlock()
	if started != 1 {
		t.Fatalf("StartKeepalive called %d times, want 1", started)
	}

	// Scroll settings content down if needed so switches are inside viewport.
	tt.Scroll(ui.Point{X: 700, Y: 400}, 0, 300)
	tt.Frame()

	autoSw, ok := tt.AccessByRole(ui.RoleSwitch, "登录失效时自动恢复")
	if !ok || autoSw.Disabled || autoSw.Checked {
		t.Fatalf("linked auto-recover switch unexpected: found=%t disabled=%t checked=%t", ok, autoSw.Disabled, autoSw.Checked)
	}
	tt.ClickAt(ui.Point{X: autoSw.Bounds.X + autoSw.Bounds.W/2, Y: autoSw.Bounds.Y + autoSw.Bounds.H/2})
	waitFor("auto-recover persisted", func() bool {
		return s.Model.Wish.Link.AutoRecover && s.Model.Wish.Link.AutoRecoverSaved
	})
	if sw, ok := tt.AccessByRole(ui.RoleSwitch, "登录失效时自动恢复"); !ok || !sw.Checked {
		t.Fatalf("auto-recover switch did not reflect checked state: found=%t checked=%t", ok, sw.Checked)
	}

	// Failure on Keepalive write must roll back the switch and show inline error.
	fb.mu.Lock()
	fb.failKeepalive = true
	fb.mu.Unlock()
	keepSw, ok := tt.AccessByRole(ui.RoleSwitch, "后台低频保持塔吉多登录")
	if !ok || keepSw.Disabled || keepSw.Checked {
		t.Fatalf("linked keepalive switch unexpected: found=%t disabled=%t checked=%t", ok, keepSw.Disabled, keepSw.Checked)
	}
	tt.ClickAt(ui.Point{X: keepSw.Bounds.X + keepSw.Bounds.W/2, Y: keepSw.Bounds.Y + keepSw.Bounds.H/2})
	waitFor("keepalive rollback on write error", func() bool {
		return s.Model.Wish.Link.KeepaliveError && !s.Model.Wish.Link.Keepalive
	})
	if !tt.HasText("无法保存「后台低频保持塔吉多登录」，已恢复原状态。") {
		t.Fatal("missing inline keepalive save error notice")
	}

	// Passive background keepalive state change notification updates UI without popup.
	fb.mu.Lock()
	fb.status.Linked = false
	fb.status.NeedsRelink = true
	notify := fb.onStateChange
	fb.mu.Unlock()
	if notify == nil {
		t.Fatal("SetOnStateChange was not registered")
	}
	notify()
	waitFor("passive NeedsRelink refresh", func() bool {
		return s.Model.Wish.Link.Phase == state.WishNeedsRelink
	})
	if !tt.HasText("关联已失效") {
		t.Fatal("general settings did not show NeedsRelink badge after passive state change")
	}
}

// SPDX-License-Identifier: GPL-3.0-or-later
package launcher

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/nerv-base/Oddward/internal/launcher/state"
)

func TestWishLinkNoticeConsentAndEscape(t *testing.T) {
	s := NewShell(settled(state.Ready))
	defer s.Dispose()
	s.Model.Page = state.WishAnalysis
	s.Dispatch(state.Event{Kind: state.WishLinkStatus, WishAccountID: "synthetic-account"})
	s.Dispatch(state.Event{Kind: state.WishLinkStart})
	tt := ui.NewTester(func() { c := ui.Current(); c.SetTheme(s.theme); s.wishLinkOverlayMount() }, 1280, 720)
	if _, ok := tt.AccessByRole(ui.RoleDialog, "关联塔吉多"); !ok {
		t.Fatal("notice dialog missing")
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, "用已保存的游戏账号"); !ok {
		t.Fatal("saved-credential action missing")
	}
	tt.Click("用短信登录")
	if s.Model.Wish.Link.Step != state.WishLinkNotice {
		t.Fatal("unchecked consent continued")
	}
	tt.Click("我已阅读并同意")
	tt.Click("用短信登录")
	if s.Model.Wish.Link.Step != state.WishLinkPhone {
		t.Fatal("consent did not advance")
	}
	tt.Key(0, ui.KeyEscape)
	if s.Model.Wish.Link.Phase == state.WishLinking {
		t.Fatal("escape did not cancel")
	}
}
func TestWishLinkRoleListNeverBindsDuringRender(t *testing.T) {
	s := NewShell(settled(state.Ready))
	defer s.Dispose()
	s.Model.Page = state.WishAnalysis
	s.Model.Wish.Link = state.WishLinkState{AccountID: "synthetic-account", Phase: state.WishLinking, Step: state.WishLinkRole}
	s.wishLink.roles = []WishLinkRole{{ID: "123", Name: "测试角色", Bound: true}, {ID: "456", Name: "另一个角色"}}
	for _, prefs := range []ui.Preferences{{}, {HighContrast: true}, {ReduceTransparency: true}} {
		tt := ui.NewTester(func() { c := ui.Current(); c.SetTheme(s.theme); s.wishLinkOverlayMount() }, 1280, 720)
		tt.SetPreferences(prefs)
		tt.Frame()
		a, ok := tt.AccessByRole(ui.RoleButton, "选择已绑定角色 测试角色")
		if !ok || a.Bounds.W <= 0 {
			t.Fatal("bound role selection missing")
		}
		if _, ok := tt.AccessByRole(ui.RoleButton, "绑定 另一个角色"); !ok {
			t.Fatal("explicit bind missing")
		}
		if s.Model.Wish.Link.Busy {
			t.Fatal("render bound a role")
		}
	}
}

func TestWishLinkAccountFailureShowsShortHintAndOpensStorage(t *testing.T) {
	m := settled(state.Ready)
	m.Page = state.WishAnalysis
	m.Wish.Link = state.WishLinkState{
		AccountID:   "synthetic-account",
		Phase:       state.WishLinking,
		ReturnPhase: state.WishLinkNone,
		Step:        state.WishLinkNotice,
		Failure:     state.WishLinkAccountUnreadable,
	}
	s := NewShell(m)
	defer s.Dispose()
	tt := ui.NewTester(func() { c := ui.Current(); c.SetTheme(s.theme); s.wishLinkOverlayMount() }, 1280, 720)
	if !tt.HasText("无法读取已保存的游戏账号") {
		t.Fatal("short account failure hint missing")
	}
	if tt.HasText("无法保存塔吉多关联，请重试") || tt.HasText("无法保存塔吉多关联，请重新关联") {
		t.Fatal("saved-account unlock failure showed save-failure copy")
	}
	scrollButtonIntoView(t, tt, "账号存储设置")
	if err := tt.Click("账号存储设置"); err != nil {
		t.Fatal(err)
	}
	if s.Model.Page != state.LauncherSettings || s.Model.SettingsSection != state.SettingsProton || s.Model.Overlay != state.NoOverlay {
		t.Fatalf("after storage action page=%v section=%v overlay=%v", s.Model.Page, s.Model.SettingsSection, s.Model.Overlay)
	}
}

func scrollButtonIntoView(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	box, ok := tt.Find(label)
	if !ok {
		t.Fatalf("missing %q", label)
	}
	tt.Scroll(ui.Point{X: 640, Y: 360}, 0, box.Y-360)
	tt.Advance(time.Second)
	tt.Frame()
}

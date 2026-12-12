// SPDX-License-Identifier: GPL-3.0-or-later

package launcher

import (
	"math"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/nerv-base/Oddward/internal/launcher/state"
)

func TestPageSwitchDirectionalGlideAndSettle(t *testing.T) {
	s := NewShell(normalFixture(state.ManagedReady))
	defer s.Dispose()
	tt := ui.NewTester(s.View, 1280, 720)
	tt.Advance(time.Second)
	tt.Frame()

	// Forward tab transition: Home (0) -> WishAnalysis (1) enters from the right.
	if err := tt.Click("抽卡分析"); err != nil {
		t.Fatalf("click 抽卡分析: %v", err)
	}
	if !tt.HasText("ODDWARD // WISH ARCHIVE") {
		t.Fatal("target page must be immediately accessible during transition")
	}
	midWish, ok := tt.Find("ODDWARD // WISH ARCHIVE")
	if !ok {
		t.Fatal("wish kicker missing mid-transition")
	}
	tt.Advance(time.Second)
	tt.Frame()
	settledWish, ok := tt.Find("ODDWARD // WISH ARCHIVE")
	if !ok {
		t.Fatal("wish kicker missing after settle")
	}
	if midWish.X <= settledWish.X+2 {
		t.Fatalf("forward transition Home->Wish must enter from right: mid.X=%.2f settled.X=%.2f", midWish.X, settledWish.X)
	}
	if tt.Animating() || tt.FrameRequested() {
		t.Fatalf("wish page did not settle cleanly: animating=%v frameReq=%v", tt.Animating(), tt.FrameRequested())
	}

	// Forward tab transition: Wish (1) -> CheckIn (2) enters from the right.
	if err := tt.Click("每日签到"); err != nil {
		t.Fatalf("click 每日签到: %v", err)
	}
	midCheckIn, ok := tt.Find("ODDWARD // DAILY CHECK-IN")
	if !ok {
		t.Fatal("checkin kicker missing mid-transition")
	}
	tt.Advance(time.Second)
	tt.Frame()
	settledCheckIn, ok := tt.Find("ODDWARD // DAILY CHECK-IN")
	if !ok {
		t.Fatal("checkin kicker missing after settle")
	}
	if midCheckIn.X <= settledCheckIn.X+2 {
		t.Fatalf("forward transition Wish->CheckIn must enter from right: mid.X=%.2f settled.X=%.2f", midCheckIn.X, settledCheckIn.X)
	}

	// Backward tab transition: CheckIn (2) -> Wish (1) enters from the left.
	if err := tt.Click("抽卡分析"); err != nil {
		t.Fatalf("click 抽卡分析 (back): %v", err)
	}
	backWish, ok := tt.Find("ODDWARD // WISH ARCHIVE")
	if !ok {
		t.Fatal("wish kicker missing during backward transition")
	}
	tt.Advance(time.Second)
	tt.Frame()
	if backWish.X >= settledWish.X-2 {
		t.Fatalf("backward transition CheckIn->Wish must enter from left: mid.X=%.2f settled.X=%.2f", backWish.X, settledWish.X)
	}

	// Depth transition: Wish (1) -> LauncherSettings (5) enters vertically.
	if err := tt.Click("启动器设置"); err != nil {
		t.Fatalf("click 启动器设置: %v", err)
	}
	midSettings, ok := tt.Find("ODDWARD // PREFERENCES")
	if !ok {
		t.Fatal("settings kicker missing mid-transition")
	}
	tt.Advance(time.Second)
	tt.Frame()
	settledSettings, ok := tt.Find("ODDWARD // PREFERENCES")
	if !ok {
		t.Fatal("settings kicker missing after settle")
	}
	if midSettings.Y <= settledSettings.Y+1.5 {
		t.Fatalf("settings page must enter with subtle vertical depth: mid.Y=%.2f settled.Y=%.2f", midSettings.Y, settledSettings.Y)
	}
	if tt.Animating() || tt.FrameRequested() {
		t.Fatalf("settings page did not settle cleanly: animating=%v frameReq=%v", tt.Animating(), tt.FrameRequested())
	}

	// Return to Home: LauncherSettings -> Home settles with zero idle rebuilds.
	if err := tt.Click("游戏主页"); err != nil {
		t.Fatalf("click 游戏主页: %v", err)
	}
	tt.Advance(time.Second)
	tt.Frame()
	if tt.Animating() || tt.FrameRequested() {
		t.Fatalf("home page did not settle cleanly: animating=%v frameReq=%v", tt.Animating(), tt.FrameRequested())
	}
}

func TestPageSwitchRespectsReducedMotion(t *testing.T) {
	checkInstant := func(t *testing.T, tt *ui.Tester) {
		t.Helper()
		if err := tt.Click("抽卡分析"); err != nil {
			t.Fatalf("click 抽卡分析: %v", err)
		}
		immediate, ok := tt.Find("ODDWARD // WISH ARCHIVE")
		if !ok {
			t.Fatal("wish kicker missing")
		}
		tt.Advance(time.Second)
		tt.Frame()
		settled, _ := tt.Find("ODDWARD // WISH ARCHIVE")
		if math.Abs(float64(immediate.X-settled.X)) > 0.5 || math.Abs(float64(immediate.Y-settled.Y)) > 0.5 {
			t.Fatalf("reduced motion must skip slide pose: immediate=%+v settled=%+v", immediate, settled)
		}
		if err := tt.Click("启动器设置"); err != nil {
			t.Fatalf("click 启动器设置: %v", err)
		}
		if tt.Animating() {
			t.Fatal("settings transition animated despite reduced motion")
		}
	}

	t.Run("AppReducedMotion", func(t *testing.T) {
		m := normalFixture(state.ManagedReady)
		m.ReducedMotion = true
		s := NewShell(m)
		defer s.Dispose()
		tt := ui.NewTester(s.View, 1280, 720)
		tt.Frame()
		checkInstant(t, tt)
	})

	t.Run("SystemReducedMotion", func(t *testing.T) {
		s := NewShell(normalFixture(state.ManagedReady))
		defer s.Dispose()
		tt := ui.NewTester(s.View, 1280, 720)
		tt.SetPreferences(ui.Preferences{ReduceMotion: true})
		tt.Advance(time.Second)
		tt.Frame()
		checkInstant(t, tt)
	})
}

func TestOverlaySheetAnimatesEnterAndExit(t *testing.T) {
	// Use F8 (Scenarios side sheet) so we verify real lateral slide on Enter and fade on Exit.
	s := NewShell(normalFixture(state.ManagedReady))
	defer s.Dispose()
	tt := ui.NewTester(s.View, 1280, 720)
	tt.Advance(time.Second)
	tt.Frame()

	tt.Key(0, ui.KeyF8)
	midPanel, ok := tt.AccessByRole(ui.RoleDialog, "状态预览")
	if !ok {
		t.Fatal("scenarios dialog missing right after F8")
	}
	tt.Advance(time.Second)
	tt.Frame()
	settledPanel, ok := tt.AccessByRole(ui.RoleDialog, "状态预览")
	if !ok {
		t.Fatal("scenarios dialog missing after settle")
	}
	if midPanel.Bounds.X >= settledPanel.Bounds.X-2 {
		t.Fatalf("left side sheet must slide in from the left: mid.X=%.2f settled.X=%.2f", midPanel.Bounds.X, settledPanel.Bounds.X)
	}

	// Dismiss and verify smooth exit transition before settling.
	tt.Key(0, ui.KeyEscape)
	if s.Model.Overlay != state.NoOverlay {
		t.Fatalf("escape did not dismiss overlay: %v", s.Model.Overlay)
	}
	if !tt.Animating() {
		t.Fatal("dismissing overlay sheet did not animate exit")
	}
	tt.Advance(time.Second)
	tt.Frame()
	if tt.Animating() || tt.FrameRequested() {
		t.Fatalf("overlay exit did not settle cleanly: animating=%v frameReq=%v", tt.Animating(), tt.FrameRequested())
	}
}

func TestSettingsSectionSwitchAnimatesAndSettles(t *testing.T) {
	s := NewShell(normalFixture(state.ManagedReady))
	defer s.Dispose()
	tt := ui.NewTester(s.View, 1280, 720)
	if err := tt.Click("启动器设置"); err != nil {
		t.Fatalf("open settings: %v", err)
	}
	tt.Advance(time.Second)
	tt.Frame()

	if err := tt.Click("外观"); err != nil {
		t.Fatalf("switch to appearance section: %v", err)
	}
	midHeading, ok := tt.Find("动态背景")
	if !ok {
		t.Fatal("appearance section content missing immediately after switch")
	}
	tt.Advance(time.Second)
	tt.Frame()
	settledHeading, ok := tt.Find("动态背景")
	if !ok {
		t.Fatal("appearance section content missing after settle")
	}
	if midHeading.Y <= settledHeading.Y+1 {
		t.Fatalf("settings section must glide vertically into place: mid.Y=%.2f settled.Y=%.2f", midHeading.Y, settledHeading.Y)
	}
	if tt.Animating() || tt.FrameRequested() {
		t.Fatalf("settings section did not settle cleanly: animating=%v frameReq=%v", tt.Animating(), tt.FrameRequested())
	}
}

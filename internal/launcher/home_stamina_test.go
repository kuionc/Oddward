// SPDX-License-Identifier: GPL-3.0-or-later

package launcher

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/nerv-base/Oddward/internal/launcher/state"
)

func TestHomeStaminaCardOnlyWithLinkedRole(t *testing.T) {
	s := NewShell(normalFixture(state.ManagedReady))
	tt := ui.NewTester(s.View, 1280, 720)
	if tt.HasText("本性像素") {
		t.Fatal("home shows stamina before a role snapshot exists")
	}
	s.Dispose()

	m := normalFixture(state.ManagedReady)
	m.CheckIn.Linked = true
	m.CheckIn.Loaded = true
	m.CheckIn.Role = state.CheckInRole{
		RoleID: "218020980063", Name: "小小绫波丽", Level: 57, WorldLevel: 6,
		Stamina: 320, StaminaMax: 320,
		CityStamina: 92, CityStaminaMax: 120,
		DayValue: 100, WeekRemain: 2, CharCount: 23,
		FetchedAt: time.Now(),
	}
	s = NewShell(m)
	defer s.Dispose()
	tt = ui.NewTester(s.View, 1280, 720)
	if tt.HasText("体力和活跃度") {
		t.Fatal("home stamina card is visible before its icon is opened")
	}
	if err := tt.Click("查看体力与活跃度"); err != nil {
		t.Fatalf("home stamina icon is not clickable: %v", err)
	}
	start, ok := tt.Find("体力和活跃度，本性像素 320/320，已满")
	if !ok {
		t.Fatal("home stamina card did not appear")
	}
	tt.Advance(200 * time.Millisecond)
	card, ok := tt.Find("体力和活跃度，本性像素 320/320，已满")
	if !ok {
		t.Fatal("home stamina card is missing after opening its icon")
	}
	if start.Y <= card.Y {
		t.Fatalf("home stamina card has no upward enter transition: start=%v settled=%v", start, card)
	}
	if card.X < 800 || card.Y < 160 || card.Y+card.H > 720-homeBottom-actionHeight ||
		card.X+card.W > 1280-dockRight {
		t.Fatalf("home stamina card leaves its command-deck area: %+v", card)
	}
	for _, text := range []string{"都市活力", "每周一 05:00 回满", "今日活跃度", "周本剩余", "刷新体力", "鉴别等级"} {
		if !tt.HasText(text) {
			t.Fatalf("home stamina card is missing %q", text)
		}
	}
	if tt.HasText("每周一 05:00 +5") {
		t.Fatal("home stamina card still shows incorrect +5 weekly city stamina copy")
	}
	if tt.HasText("轨外之境") {
		t.Fatal("home stamina card still shows the unsupported track progress")
	}
	if err := tt.Click("刷新体力"); err != nil {
		t.Fatalf("home stamina refresh is not clickable: %v", err)
	}
	if s.Model.CheckIn.StatusPhase == state.CheckStatusIdle {
		t.Fatal("home stamina refresh did not request a new status read")
	}
	tt.ClickAt(ui.Point{X: 300, Y: 200})
	tt.Advance(200 * time.Millisecond)
	if tt.HasText("体力和活跃度") {
		t.Fatal("clicking away did not close the stamina card")
	}

	m.CheckIn.NeedsRelink = true
	s = NewShell(m)
	defer s.Dispose()
	tt = ui.NewTester(s.View, 1280, 720)
	if tt.HasText("本性像素") {
		t.Fatal("home shows a stale stamina card while the grant needs relinking")
	}
}

func TestHomeStaminaPopoverGeometry(t *testing.T) {
	m := normalFixture(state.ManagedReady)
	m.CheckIn.Linked = true
	m.CheckIn.Loaded = true
	m.CheckIn.Role = state.CheckInRole{
		RoleID: "218020980063", Name: "小小绫波丽", Level: 57, WorldLevel: 6,
		Stamina: 320, StaminaMax: 320,
		CityStamina: 92, CityStaminaMax: 120,
		DayValue: 100, WeekRemain: 2, CharCount: 23,
		FetchedAt: time.Now(),
	}
	s := NewShell(m)
	defer s.Dispose()
	tt := ui.NewTester(s.View, 1280, 720)
	if err := tt.Click("查看体力与活跃度"); err != nil {
		t.Fatalf("click stamina pill: %v", err)
	}
	tt.Advance(200 * time.Millisecond)

	popover, ok := tt.Find("体力和活跃度，本性像素 320/320，已满")
	if !ok {
		t.Fatal("stamina popover missing")
	}
	const tol float32 = 0.5
	inRect := func(inner, outer ui.Rect) bool {
		return inner.X >= outer.X-tol && inner.Y >= outer.Y-tol &&
			inner.X+inner.W <= outer.X+outer.W+tol && inner.Y+inner.H <= outer.Y+outer.H+tol
	}
	for _, tile := range []struct{ title, value string }{
		{Localize("今日活跃度"), "100 / 100"},
		{Localize("周本剩余"), "2 / 3"},
	} {
		capsule, ok := tt.AccessByRole(ui.RoleGroup, tile.title)
		if !ok {
			t.Fatalf("stamina stat capsule %q missing", tile.title)
		}
		if !inRect(capsule.Bounds, popover) {
			t.Fatalf("stamina stat capsule %q leaves popover: capsule=%+v popover=%+v", tile.title, capsule.Bounds, popover)
		}
		for _, label := range []string{tile.title, tile.value} {
			text, ok := tt.AccessByRole(ui.RoleText, label)
			if !ok {
				t.Fatalf("stamina stat text %q missing", label)
			}
			if !inRect(text.Bounds, capsule.Bounds) {
				t.Fatalf("stamina stat text %q leaves its capsule: text=%+v capsule=%+v", label, text.Bounds, capsule.Bounds)
			}
			if !inRect(text.Bounds, popover) {
				t.Fatalf("stamina stat text %q leaves popover: text=%+v popover=%+v", label, text.Bounds, popover)
			}
		}
	}
}

func TestHomeStaminaCardShowsCorrectionNotes(t *testing.T) {
	m := normalFixture(state.ManagedReady)
	m.CheckIn.Linked = true
	m.CheckIn.Loaded = true
	m.CheckIn.Role = state.CheckInRole{
		RoleID: "218020980063", Name: "小小绫波丽", Level: 57, WorldLevel: 6,
		Stamina: 320, StaminaMax: 320,
		CityStamina: 700, CityStaminaMax: 700, CityStaminaAssumed: true,
		DayValue: 100, WeekRemainMissing: true, CharCount: 23,
		FetchedAt: time.Now(),
	}
	s := NewShell(m)
	defer s.Dispose()
	tt := ui.NewTester(s.View, 1280, 720)
	if err := tt.Click("查看体力与活跃度"); err != nil {
		t.Fatalf("home stamina icon is not clickable: %v", err)
	}
	tt.Frame()
	for _, want := range []string{"周重置 · 按满显示", "未同步"} {
		if !tt.HasText(want) {
			t.Fatalf("home stamina card missing %q", want)
		}
	}
	if tt.HasText("每周一 05:00 回满") {
		t.Fatal("home stamina card showed the normal weekly reset copy for an assumed value")
	}
}

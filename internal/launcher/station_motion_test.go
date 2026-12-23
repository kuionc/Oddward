// SPDX-License-Identifier: GPL-3.0-or-later

package launcher

import (
	"bytes"
	"context"
	"image"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/nerv-base/Oddward/internal/gacha"
	"github.com/nerv-base/Oddward/internal/gamemedia"
	"github.com/nerv-base/Oddward/internal/launcher/state"
)

func TestCoverTuningMotion(t *testing.T) {
	for _, mode := range []string{"normal", "app", "system"} {
		t.Run(mode, func(t *testing.T) {
			m := gameDataFixtureModel()
			m.AccentFollow = false
			m.ReducedMotion = mode == "app"

			s := NewShell(m)
			defer s.Dispose()
			tt := ui.NewTester(s.View, 1280, 720)
			if mode == "system" {
				tt.SetPreferences(ui.Preferences{ReduceMotion: true})
			}
			tt.Advance(time.Second)
			// 只比较盘沿，排除名称和悬停反馈。
			rim := func() []byte {
				img := tt.Image()
				var out []byte
				for y := 52; y < 430; y++ {
					out = append(out, img.Pix[img.PixOffset(535, y):img.PixOffset(745, y)]...)
				}
				return out
			}
			before := rim()
			if err := tt.Click("下一张封面"); err != nil || s.Model.CoverID() != "1004" {
				t.Fatal("封面需即时切换", err)
			}
			tt.Advance(120 * time.Millisecond)
			if bytes.Equal(before, rim()) == (mode == "normal") {
				t.Errorf("盘沿动效与偏好不符")
			}
			if err := tt.Click("上一张封面"); err != nil || s.Model.CoverID() != "1078" {
				t.Fatal("切换期间应能反向操作", err)
			}
			tt.Advance(time.Second)
			tt.Frame()
			if !bytes.Equal(before, rim()) {
				t.Error("盘沿没有归位")
			}
		})
	}
}

func TestStationPoolSlide(t *testing.T) {
	m := normalFixture(state.ManagedReady)
	m.AccentFollow = false
	m.Page = state.WishAnalysis
	a := wishArchiveFixture()
	m.Wish = state.WishState{RoleID: a.RoleID, Phase: state.WishReady}
	s := NewShell(m)
	defer s.Dispose()
	s.wish.archive, s.wish.stats, s.wish.roles = a, gacha.Statistics(a), []string{a.RoleID}
	tt := ui.NewTester(s.View, 1280, 720)
	tt.Advance(time.Second)
	tab, ok := tt.Find("常驻卡池")
	if !ok {
		t.Fatal("缺少中间卡池")
	}
	x, y := int(tab.X+30), int(tab.Y+8)
	bg := tt.Image().RGBAAt(x, y)
	if err := tt.Click("弧盘池"); err != nil || s.Model.Wish.AlbumPool != 2 {
		t.Fatal("卡池需即时响应", err)
	}
	crossed := false
	for range 12 {
		tt.Advance(20 * time.Millisecond)
		if !sameColor(bg, tt.Image().RGBAAt(x, y), 5) {
			crossed = true
		}
	}
	if !crossed {
		t.Error("选中底板应滑过中间卡池")
	}
	tt.Advance(time.Second)
	if !sameColor(bg, tt.Image().RGBAAt(x, y), 3) {
		t.Error("卡池底板有残留")
	}
}

func TestStationLaunchRecordSettlesOnHover(t *testing.T) {
	m := normalFixture(state.ManagedReady)
	m.AccentFollow = false
	s := NewShell(m)
	defer s.Dispose()
	tt := ui.NewTester(s.View, 1280, 720)
	tt.Advance(time.Second)
	btn, ok := tt.Find("启动游戏")
	if !ok || btn.W < stationLaunchWidth-1 {
		t.Fatalf("找不到启动按钮 %+v", btn)
	}
	tt.MoveTo(ui.Point{X: btn.X + 40, Y: btn.Y + 30})
	tt.Advance(time.Second)
	tt.Frame()
	if tt.FrameRequested() {
		t.Fatal("鼠标停留时唱片应已停稳")
	}
}

func TestCoverArtArrivesFromSelectedSide(t *testing.T) {
	m := gameDataFixtureModel()
	m.AccentFollow = false
	s := NewShell(m)
	defer s.Dispose()
	for _, id := range []string{"1078", "1004"} {
		s.wishIcons.remember(gamemedia.DetailKey(id), ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 120, 120))))
	}
	tt := ui.NewTester(s.View, 1280, 720)
	tt.Advance(time.Second)
	for i, id := range []string{"1004", "1078"} {
		key, dir := ui.KeyRight, float32(1)
		if i == 1 {
			key, dir = ui.KeyLeft, -1
		}
		tt.Key(0, key)
		start, ok := tt.Find("角色封面 " + id)
		tt.Advance(350 * time.Millisecond)
		end, found := tt.Find("角色封面 " + id)
		if !ok || !found {
			t.Fatal("缺少封面", id)
		}
		if (start.X-end.X)*dir < 5 {
			t.Errorf("新封面方向不符 %v -> %v", start.X, end.X)
		}
	}
}

func TestEquipmentTrackSelection(t *testing.T) {
	m := gameDataFixtureModel()
	m.AccentFollow = false
	ch := &m.CheckIn.Role.Details.Characters[0]
	ch.CurtainItems = []state.CheckInCurtainItem{{Core: true, Name: "中心"}, {Area: 5, Name: "外圈"}}
	s := NewShell(m)
	defer s.Dispose()
	tt := ui.NewTester(s.View, 1280, 720)
	if clickFailed(tt, "游戏数据") || clickFailed(tt, "角色 合成角色") {
		t.Fatal("打开档案失败")
	}
	tt.Advance(time.Second)
	center, ok := tt.Find("查看第 1 件装备 中心")
	if !ok || clickFailed(tt, "查看第 2 件装备 外圈") || s.Model.Station.Record.Piece != 1 {
		t.Fatal("装备切换失败")
	}
	// 第一块占据右上四分之一圈，在弧段靠近末端采样。
	diameter := center.W / (2 * .14)
	radius := diameter / 2
	x, y := int(center.Center().X+radius-5), int(center.Center().Y-radius*.12)
	before := tt.Image().RGBAAt(x, y)
	tt.Advance(300 * time.Millisecond)
	if sameColor(before, tt.Image().RGBAAt(x, y), 5) {
		t.Error("选中弧段没有展开")
	}
}

func TestSleeveAndLaunchFeedback(t *testing.T) {
	for _, reduced := range []bool{false, true} {
		m := normalFixture(state.ManagedReady)
		m.AccentFollow = false
		m.ReducedMotion = reduced
		s := NewShell(m)
		defer s.Dispose()
		s.Dispatch(state.Event{Kind: state.NewsRequested})
		s.Dispatch(state.Event{Kind: state.NewsLoaded, Token: s.Model.NewsRequest, Rows: state.ProjectNews(officialFeed()), Banners: projectedBannerFixture()})
		tt := ui.NewTester(s.View, 1280, 720)
		tt.Advance(time.Second)
		cover, ok := tt.Find("查看官方公告")
		if !ok {
			t.Fatal("缺少公告封套")
		}
		x, y := int(homeLeft+10+123+135+sleeveTravel/2), int(cover.Center().Y)
		before := tt.Image().RGBAAt(x, y)
		tt.MoveTo(cover.Center())
		tt.Advance(300 * time.Millisecond)
		if sameColor(before, tt.Image().RGBAAt(x, y), 3) != reduced {
			t.Errorf("封套唱片悬停反馈与偏好不符，减少动效=%v，%v %v", reduced, cover, before)
		}
		btn, ok := tt.Find("启动游戏")
		if !ok {
			t.Fatal("缺少启动按钮")
		}
		tt.MoveTo(btn.Center())
		tt.PressButton(btn.Center(), 0, 1)
		tt.Advance(180 * time.Millisecond)
		down, _ := tt.Find("启动游戏")
		if (down.W < btn.W-2) == reduced {
			t.Errorf("按压反馈与偏好不符，减少动效=%v，%v %v", reduced, btn, down)
		}
		tt.ReleaseButton(ui.Point{X: 500, Y: 450}, 0)
		tt.Advance(300 * time.Millisecond)
		if !sameColor(before, tt.Image().RGBAAt(x, y), 3) {
			t.Error("悬停结束未归位")
		}
	}
}

func TestRailPageMotion(t *testing.T) {
	for _, reduced := range []bool{false, true} {
		m := normalFixture(state.ManagedReady)
		m.AccentFollow = false
		m.ReducedMotion = reduced
		s := NewShell(m)
		defer s.Dispose()
		tt := ui.NewTester(s.View, 1280, 720)
		tt.Advance(time.Second)
		for _, step := range []struct {
			target, caption string
			dir             float32
		}{
			{"抽卡分析", "开始记录你的抽卡数据", 1},
			{"每日签到", "尚未关联塔吉多", 1},
			{"抽卡分析", "开始记录你的抽卡数据", -1},
		} {
			rail, hasButton := tt.AccessByRole(ui.RoleButton, step.target)
			if clickFailed(tt, step.target) {
				t.Fatal(step.target)
			}
			first, ok := tt.Find(step.caption)
			if !ok {
				t.Fatal(step.caption)
			}
			tt.Advance(320 * time.Millisecond)
			last, _ := tt.Find(step.caption)
			fixed, _ := tt.AccessByRole(ui.RoleButton, step.target)
			if !hasButton || rail.Bounds != fixed.Bounds || !near(first.X, last.X, .5) {
				t.Fatal("导航或正文发生横移", step.target, rail.Bounds, fixed.Bounds, first, last)
			}
			if reduced && first != last || !reduced && (first.Y-last.Y)*step.dir < 2 {
				t.Errorf("导航应固定，正文沿纵向切换 %s %v → %v", step.target, first, last)
			}
		}
		for _, target := range []string{"每日签到", "抽卡分析", "游戏主页"} {
			if clickFailed(tt, target) {
				t.Fatal(target)
			}
			tt.Advance(40 * time.Millisecond)
		}
		tt.Advance(time.Second)
		if s.Model.Page != state.Home || tt.Animating() || tt.FrameRequested() {
			t.Error("快速切页后未停稳")
		}
	}
}

func TestStationDialogDepth(t *testing.T) {
	m := normalFixture(state.ManagedReady)
	m.AccentFollow = false
	s := NewShell(m)
	defer s.Dispose()
	tt := ui.NewTester(s.View, 1280, 720)
	tt.Advance(time.Second)
	if clickFailed(tt, "游戏设置") {
		t.Fatal("游戏设置")
	}
	dialog, ok := tt.AccessByRole(ui.RoleDialog, "游戏设置")
	if !ok {
		t.Fatal("弹窗应立即可用")
	}
	tt.Advance(350 * time.Millisecond)
	rest, _ := tt.AccessByRole(ui.RoleDialog, "游戏设置")
	if dialog.Bounds.Center().Y < rest.Bounds.Center().Y+2 || dialog.Bounds.W >= rest.Bounds.W {
		t.Error("居中弹窗应从下方轻抬", dialog.Bounds, rest.Bounds)
	}
	if clickFailed(tt, "管理语音包") {
		t.Fatal("语音管理")
	}
	entering, ok := tt.Find("返回")
	tt.Advance(300 * time.Millisecond)
	end, _ := tt.Find("返回")
	if !ok || entering.X < end.X+2 {
		t.Error("语音包应从右侧进入", entering, end)
	}
	tt.Key(0, ui.KeyEscape)
	back, ok := tt.Find("管理语音包")
	tt.Advance(300 * time.Millisecond)
	home, _ := tt.Find("管理语音包")
	if !ok || back.X > home.X-2 || s.Model.Overlay != state.GameSettings {
		t.Error("返回应从左侧接回主菜单", back, home)
	}
	tt.Key(0, ui.KeyEscape)
	if !tt.Animating() || s.Model.Overlay != state.NoOverlay {
		t.Fatal("关闭后应立即释放弹窗状态并播放退场")
	}
	tt.Advance(350 * time.Millisecond)
	if tt.Animating() {
		t.Error("弹窗退场未结束")
	}
}

func TestSecondaryLayerMotion(t *testing.T) {
	m := normalFixture(state.ManagedReady)
	m.AccentFollow = false
	m.Overlay = state.GameSettings
	m.Library = state.LibraryState{Task: state.LibraryUsage, Completed: true, Source: m.Managed.Root}
	s := NewShell(m)
	defer s.Dispose()
	s.GameUsage = func(context.Context, string) ([5]int64, [5]int64, error) { return [5]int64{}, [5]int64{}, nil }
	tt := ui.NewTester(s.View, 1280, 720)
	tt.Advance(time.Second)
	if _, ok := tt.AccessByRole(ui.RoleDialog, "游戏存储占用"); !ok {
		t.Fatal("缺少占用弹窗")
	}
	tt.Key(0, ui.KeyEscape)
	if !tt.Animating() || s.Model.Library.Completed || s.Model.Overlay != state.GameSettings {
		t.Error("只应退出占用弹窗并保留游戏设置")
	}
	tt.Advance(300 * time.Millisecond)
	if tt.Animating() {
		t.Error("退出动效应结束")
	}
}

func TestStationButtonPressMotion(t *testing.T) {
	for _, reduced := range []bool{false, true} {
		m := normalFixture(state.ManagedReady)
		m.AccentFollow = false
		m.Overlay = state.GameSettings
		m.ReducedMotion = reduced
		s := NewShell(m)
		defer s.Dispose()
		tt := ui.NewTester(s.View, 1280, 720)
		tt.Advance(time.Second)
		for _, name := range []string{"管理语音包", "关闭面板"} {
			b, ok := tt.Find(name)
			if !ok {
				t.Fatal(name)
			}
			tt.MoveTo(b.Center())
			tt.Advance(250 * time.Millisecond)
			tt.PressButton(b.Center(), 0, 1)
			tt.Advance(36 * time.Millisecond)
			if tt.Animating() == reduced {
				t.Error("按压过渡与偏好不符", name, reduced)
			}
			if name == "管理语音包" {
				pressed, _ := tt.Find(name)
				if (pressed.W < b.W-.5) == reduced {
					t.Error("普通按钮按下应轻微收缩", pressed, b)
				}
			}
			tt.ReleaseButton(ui.Point{X: 620, Y: 72}, 0)
			tt.Advance(260 * time.Millisecond)
			if s.Model.VoicePack.DetailsOpen || s.Model.Overlay != state.GameSettings || tt.Animating() {
				t.Error("移出释放后应复位", name)
			}
		}
	}
}

func TestSwitchPressAndInputFocus(t *testing.T) {
	m := normalFixture(state.ManagedReady)
	m.AccentFollow = false
	m.Page = state.LauncherSettings
	m.SettingsSection = state.SettingsAppearance
	m.Media = state.MediaPlaying
	s := NewShell(m)
	defer s.Dispose()
	tt := ui.NewTester(s.View, 1280, 720)
	tt.Advance(time.Second)
	button, ok := tt.AccessByRole(ui.RoleSwitch, "动态背景")
	if !ok {
		t.Fatal("未找到开关")
	}
	b := button.Bounds
	tt.MoveTo(b.Center())
	tt.Advance(250 * time.Millisecond)
	// 两个位置都在滑块中线上，按下时滑块边缘应向内收。
	first := tt.Image()
	tt.PressButton(b.Center(), 0, 1)
	tt.Advance(160 * time.Millisecond)
	pressed := tt.Image()
	changed := false
	for _, offset := range []float32{3, 21} {
		x, y := int(b.X+offset+1), int(b.Center().Y)
		if !sameColor(first.RGBAAt(x, y), pressed.RGBAAt(x, y), 35) {
			changed = true
		}
	}
	if !changed {
		t.Error("开关滑块缺少按压反馈")
	}
	tt.ReleaseButton(b.Center(), 0)
	tt.Advance(300 * time.Millisecond)
	if clickFailed(tt, "下载与网络") {
		t.Fatal("无法打开下载页")
	}
	tt.Advance(300 * time.Millisecond)
	field, ok := tt.AccessByRole(ui.RoleTextField, Localize("限速（KiB/s，0 为不限）"))
	if !ok {
		t.Fatal("未找到限速输入框", tt.Texts())
	}
	tt.MoveTo(field.Bounds.Center())
	tt.Advance(250 * time.Millisecond)
	tt.ClickAt(field.Bounds.Center())
	tt.Advance(35 * time.Millisecond)
	if !tt.Animating() {
		t.Error("输入框应渐亮焦点边框")
	}
}

func TestRosterDepthMotion(t *testing.T) {
	for _, reduced := range []bool{false, true} {
		m := gameDataFixtureModel()
		m.Page = state.GameData
		m.AccentFollow = false
		m.ReducedMotion = reduced
		s := NewShell(m)
		defer s.Dispose()
		tt := ui.NewTester(s.View, 1280, 720)
		tt.Advance(time.Second)
		for _, step := range []struct {
			target, heading string
			direction       float32
		}{
			{"角色 合成角色", "返回角色列表", 1},
			{"返回角色列表", "角色 合成角色", -1},
		} {
			if clickFailed(tt, step.target) {
				t.Fatal(step.target)
			}
			first, ok := tt.Find(step.heading)
			tt.Advance(300 * time.Millisecond)
			last, found := tt.Find(step.heading)
			if !ok || !found {
				t.Fatal(step.heading)
			}
			if reduced && first != last || !reduced && (first.X-last.X)*step.direction < 2 {
				t.Error("档案进退方向错误", step.heading, first, last)
			}
		}
	}
}

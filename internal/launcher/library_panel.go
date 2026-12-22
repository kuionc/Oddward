// SPDX-License-Identifier: GPL-3.0-or-later

package launcher

import (
	"fmt"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/nerv-base/Oddward/internal/launcher/state"
)

func (s *Shell) libraryButton(kind state.EventKind, label string, disabled bool) {
	s.quietButton(fmt.Sprintf("library-%d", kind), label, disabled).Style(style.Height(downloadButtonHeight), style.Padding(0, 14)).OnClick(func() {
		s.Dispatch(state.Event{Kind: kind})
	})
}

func (s *Shell) libraryPanel() {
	if s.MigrateGame == nil && s.GameUsage == nil && s.WorldInstall == nil {
		return
	}
	l := s.Model.Library
	panel := ui.Column().Key("library").Style(style.Width(style.Fill), style.Gap(10))
	if !s.stationTheme() {
		panel.Style(style.Padding(14, 18), style.Background(style.RGBA(255, 255, 255, .04)), style.Radius(16))
	}
	panel.Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(8)).Children(func() {
			if s.stationTheme() {
				stationSection(Localize("游戏资源"), "\uE8B7", s.toneText())
				ui.Box().Style(style.Grow(1))
			} else {
				ui.Text(Localize("游戏资源")).Style(style.FontSize(gameSettingsHeadingSize), style.FontWeight(600), style.Grow(1))
			}
			if s.Model.Managed.Root != "" {
				s.libraryButton(state.LibraryScreenshots, Localize("截图目录"), s.ScreenshotFolder == nil || s.OpenFolder == nil || l.Busy)
			}
			if s.GameUsage != nil {
				s.libraryButton(state.LibraryUsage, Localize("统计占用"), !state.LibraryAvailable(s.Model, state.LibraryUsage))
			}
			if s.MigrateGame != nil {
				s.libraryButton(state.LibraryMigrate, Localize("迁移目录"), !state.LibraryAvailable(s.Model, state.LibraryMigrate))
			}
			if s.WorldInstall != nil {
				s.libraryButton(state.LibraryWorld, Localize("国际服资源"), !state.LibraryAvailable(s.Model, state.LibraryWorld))
			}
		})
		if l.Task == 0 || l.Task == state.LibraryProbe || l.Source != s.Model.Managed.Root && !l.Applying {
			return
		}
		if l.DialogOpen() {
			s.libraryDialog(l)
			return
		}
		if l.Target != "" {
			ui.Text(Localize("目标目录  ")+l.Target).Style(style.FontSize(12), style.TextColor(muted), style.Width(style.Fill)).Tooltip(l.Target)
		}
		if l.Busy {
			label := Localize("正在统计资源占用")
			switch {
			case l.Task == state.LibraryScreenshots:
				label = Localize("正在查找截图目录")
			case l.Stopping:
				label = Localize("正在取消，请等待当前操作结束")
			case l.Picking:
				label = Localize("请选择目标目录")
			case l.Task == state.LibraryMigrate:
				label = Localize("正在复制并校验游戏文件")
			case l.Task == state.LibraryWorld && l.Applying:
				label = Localize("正在准备国际服资源")
			case l.Task == state.LibraryWorld:
				label = Localize("正在核对国际服清单与本地文件")
			}
			if l.Total > 0 {
				label += "  " + installSize(l.Done) + " / " + installSize(l.Total)
			}
			ui.Row().Style(style.Width(style.Fill), style.Align(style.Center)).Children(func() {
				ui.Text(label).Style(style.Grow(1), style.TextColor(s.toneText()), style.FontSize(13))
				if !l.Picking {
					s.libraryButton(state.LibraryCancel, Localize("取消操作"), l.Stopping)
				}
			})
			return
		}
		if l.Message != "" {
			color := warning
			if l.Completed {
				color = s.toneText()
			}
			ui.Text(localizedFeedback(l.Message)).Style(style.TextColor(color), style.FontSize(13), style.Width(style.Fill))
		}
	})
}

func (s *Shell) libraryDialog(l state.LibraryState) {
	cancel := func() { s.Dispatch(state.Event{Kind: state.LibraryCancel}) }
	if l.Task == state.LibraryUsage {
		s.secondaryDialog(Localize("游戏存储占用"), ui.RoleDialog, cancel, func() {
			ui.Text(l.Source).Style(style.SingleLine(true), style.TextColor(muted)).Tooltip(l.Source)
			s.usageDetails(l.Result)
			s.quietButton("usage-close", Localize("返回"), false).Style(style.AlignSelf(style.End), style.Background(bezel)).AutoFocus().OnClick(cancel)
		})
		return
	}
	label := Localize("确认迁移")
	hint := Localize("复制并校验后切换游戏目录。原目录保留，可选回同一目标继续中断的迁移。")
	if l.Task == state.LibraryWorld {
		label = Localize("确认下载")
		hint = Localize("资源独立存放，需为缓存和安装文件同时预留空间。登录和启动请使用国际服官方启动器。")
	}
	s.secondaryDialog(Localize("游戏资源"), ui.RoleAlertDialog, cancel, func() {
		ui.Text(Localize("目标目录  ")+l.Target).Style(style.Width(style.Fill), style.SingleLine(true)).Tooltip(l.Target)
		if l.Task == state.LibraryWorld {
			s.settingLine(Localize("可复用"), installSize(l.Result.Reuse))
			s.settingLine(Localize("预计下载量"), installSize(l.Result.Download))
		}
		ui.Text(hint).Style(style.TextColor(muted), style.Width(style.Fill))
		ui.Row().Style(style.Justify(style.End), style.Width(style.Fill), style.Gap(12), style.Align(style.Center)).Children(func() {
			s.quietButton("library-back", Localize("返回"), false).Style(style.Background(bezel)).AutoFocus().OnClick(cancel)
			s.accentButton("library-confirm", label).Disabled(!state.LibraryAvailable(s.Model, l.Task)).OnClick(func() { s.Dispatch(state.Event{Kind: state.LibraryConfirm}) })
		})
	})
}

func (s *Shell) usageDetails(r state.LibraryResult) {
	colors := [5]style.Color{s.toneText(), style.RGB(138, 184, 245), warning, style.RGB(191, 156, 243), muted}
	var logical, allocated int64
	var bars []storageBarSegment
	for i, size := range r.Logical {
		logical += size
		allocated += r.Allocated[i]
		bars = append(bars, storageBarSegment{bytes: r.Allocated[i], color: colors[i]})
	}
	s.settingLine(Localize("文件大小 / 磁盘占用"), installSize(logical)+"  /  "+installSize(allocated))
	if allocated > 0 {
		storageSpectrumBar(bars, allocated)
	}
	for i, label := range []string{Localize("本体"), Localize("影片"), Localize("语音"), Localize("截图"), Localize("其他")} {
		ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(8)).Children(func() {
			ui.Box().Style(style.Width(8), style.Height(8), style.Radius(4), style.Background(colors[i]))
			ui.Text(label).Style(style.TextColor(paper), style.FontSize(12), style.Grow(1))
			mono(installSize(r.Logical[i])+"  /  "+installSize(r.Allocated[i]), 12).Style(style.TextColor(paper))
		})
	}
}

func (s *Shell) connectivityCard() {
	if s.CheckConnectivity == nil {
		return
	}
	l := s.Model.Library
	s.settingsGroupCard("connectivity", func() {
		ui.Row().Style(style.Width(style.Fill), style.Align(style.Center)).Children(func() {
			ui.Text(Localize("服务连通性")).Style(style.FontSize(16), style.FontWeight(600), style.Grow(1))
			s.libraryButton(state.LibraryProbe, Localize("检测连接"), l.Busy)
		})
		ui.Text(Localize("使用已保存的网络设置访问公开服务，检测结果仅反映当前连接情况。")).Style(style.FontSize(12), style.TextColor(muted))
		if l.Task != state.LibraryProbe {
			return
		}
		if l.Busy {
			ui.Text(Localize("正在检测…"))
			return
		}
		if !l.Completed {
			ui.Text(localizedFeedback(l.Message)).Style(style.TextColor(warning))
			return
		}
		for i, name := range []string{Localize("游戏资源"), Localize("公告"), Localize("启动器更新"), Localize("塔吉多")} {
			label := Localize("未连通")
			if l.Result.Services[i] {
				label = Localize("可连接")
			}
			s.settingLine(name, label)
		}
	})
}

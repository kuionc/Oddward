// SPDX-License-Identifier: GPL-3.0-or-later

package launcher

import (
	"fmt"
	"strconv"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/nerv-base/Oddward/internal/launcher/state"
)

func (s *Shell) openNoticePage(page state.Page) {
	s.Dispatch(state.Event{Kind: state.Dismiss})
	if s.Model.Page != page {
		s.Dispatch(state.Event{Kind: state.Navigate, Page: page})
	}
}

func (s *Shell) notificationDrawer() {
	sig := s.ensureSignals()
	ui.Row().Style(style.Width(style.Fill), style.Height(noticeHeaderHeight), style.NoShrink(true), style.Align(style.Center), style.Gap(8)).Children(func() {
		ui.Text(Localize("通知中心")).Style(style.FontSize(24), style.FontWeight(700), style.TextColor(paper), style.SingleLine(true), style.NoShrink(true))
		ui.Dynamic(func() {
			_ = sig.overlayContent.Get()
			count := s.Model.Station.UnreadCount()
			if count > 0 {
				mono(strconv.Itoa(count), 17).Style(style.TextColor(s.toneText()), style.FontWeight(700))
			}
			ui.Box().Style(style.Grow(1))
			if count > 0 {
				label := Localize("全部已读")
				markRead := func() { s.Dispatch(state.Event{Kind: state.StationRead, StationIndex: -1}) }
				// 长译名使用带提示的双勾按钮，为标题和未读数留足空间。
				if utf8.RuneCountInString(label) > 6 {
					s.iconButton("read-all", label, "read-all", 36, markRead).Style(style.Background(stationSwitch), style.TextColor(paper), style.Radius(stationButtonRadius), style.Hover(style.Background(albumBlue)))
				} else {
					s.quietIconButton("read-all", label, "read-all", false).Style(style.Height(36), style.Padding(0, 12), style.Background(stationSwitch), style.Hover(style.Background(albumBlue))).OnClick(markRead)
				}
			}
		})
		s.iconButton("notification-settings", Localize("通知设置"), "\uE713", 34, func() {
			s.openNoticePage(state.LauncherSettings)
			s.selectSettingsSection(state.SettingsNotifications)
		})
		s.iconButton("dismiss", Localize("关闭通知"), "\uE8BB", 34, func() { s.Dispatch(state.Event{Kind: state.Dismiss}) })
	})
	hairlineRule()
	ui.DynamicOn(func() bool {
		_ = sig.overlayContent.Get()
		return s.Model.Station.Notices[0].Title == ""
	}, func(empty bool) {
		if empty {
			ui.Column().Style(style.Grow(1), style.Width(style.Fill), style.Align(style.Center), style.Justify(style.Center), style.Padding(0, 0, noticeHeaderHeight, 0), style.Gap(12)).Children(func() {
				ui.Box().Style(style.Width(noticeDiscSize), style.Height(noticeDiscSize), style.Margin(0, 0, 16, 0)).Children(func() { cityDisc(0, 0, noticeDiscSize, s.tone()) })
				ui.Text(Localize("暂无新通知")).Style(style.FontSize(21), style.FontWeight(700), style.TextColor(paper))
				ui.Text(Localize("任务完成或需要处理时，会在这里提醒你。")).Style(style.FontSize(14), style.TextColor(muted))
			})
			return
		}
		ui.ScrollView().Key("notices-list").Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill)).Scrollbars(true).Children(func() {
			ui.Column().Style(style.Width(style.Fill), style.Padding(4, 0, 12)).Children(func() {
				ui.Dynamic(func() {
					_ = sig.overlayContent.Get()
					notices := s.Model.Station.Notices
					for i, n := range notices {
						if n.Title == "" {
							break
						}
						day := noticeDay(n.At, s.now)
						if day != "" && (i == 0 || day != noticeDay(notices[i-1].At, s.now)) {
							ui.Text(day).Style(style.Padding(8, 6), style.TextColor(muted), style.FontWeight(600), style.FontSize(14))
						}
						connect := i+1 < len(notices) && notices[i+1].Title != "" && day == noticeDay(notices[i+1].At, s.now)
						s.noticeRow(n, i, connect)
					}
				})
			})
		})
	})
}

func noticeDay(at, now time.Time) string {
	if at.IsZero() {
		return ""
	}
	date := at.Format(time.DateOnly)
	switch date {
	case now.Format(time.DateOnly):
		return Localize("今天")
	case now.AddDate(0, 0, -1).Format(time.DateOnly):
		return Localize("昨天")
	}
	return date
}

// 只用固定的提示说明跳转目的，避免把路径、账号或原始错误带入通知。
func (s *Shell) noticeContent(title string) (icon, detail, action string, accent style.Color) {
	switch title {
	case state.NoticeDownloadDone:
		return "\uE896", Localize("在主页查看游戏版本和下载状态。"), Localize("游戏主页"), s.toneText()
	case state.NoticeDownloadFailed:
		return "\uE896", Localize("在主页查看失败原因并重试。"), Localize("游戏主页"), stationApricot
	case state.NoticeRelink:
		return "\uE77B", Localize("重新关联后即可同步抽卡记录。"), Localize("查看抽卡档案"), stationApricot
	case state.NoticeEnergy:
		return "notice-energy", Localize("查看本性像素和今日活跃度。"), Localize("查看游戏数据"), s.toneText()
	case state.NoticeUpdate:
		return "\uE72C", Localize("在「关于」中查看版本和更新内容。"), Localize("查看更新"), s.toneText()
	case state.NoticeGameFailed:
		return "\uE7FC", Localize("请在主页查看游戏运行状态。"), Localize("游戏主页"), stationApricot
	default:
		return "\uEA8F", "", "", s.toneText()
	}
}

func (s *Shell) noticeRow(n state.StationNotice, index int, connect bool) {
	icon, detail, action, accent := s.noticeContent(n.Title)
	title := Localize(n.Title)
	if n.Read {
		accent = muted
	}
	secondary := muted
	if ui.Current().Preferences().HighContrast {
		secondary = paper
		accent = paper
	}
	row := ui.ButtonBase().Key(fmt.Sprintf("notice-%d", index)).Label(title).Tooltip(title).Style(
		style.Width(style.Fill), style.MinHeight(noticeRowHeight), style.NoShrink(true), style.Radius(stationButtonRadius),
		style.Background(style.Transparent), style.Hover(style.Background(paper.Alpha(.05))), style.Pressed(style.Background(hairline)),
		style.BorderWidth(1), style.BorderColor(style.Transparent), style.FocusVisible(style.BorderColor(s.toneText())),
		s.colorTransition(),
	)
	row.OnClick(func() {
		s.Dispatch(state.Event{Kind: state.StationRead, StationIndex: index})
		s.openNoticePage(n.Page)
		if n.Page == state.LauncherSettings {
			s.selectSettingsSection(state.SettingsAbout)
		}
	})
	row.Children(func() {
		if connect {
			ui.Box().Style(style.Position(style.Absolute), style.Left(6+noticeIconSize/2), style.Top(8+noticeIconSize), style.Bottom(-12), style.Width(1), style.Background(hairline)).PassThrough(true)
		}
		ui.Row().Style(style.Width(style.Fill), style.Align(style.Start), style.Padding(8, 6), style.Gap(14)).Children(func() {
			ui.Box().Style(style.NoShrink(true), style.Width(noticeIconSize), style.Height(noticeIconSize), style.Radius(noticeIconSize/2), style.Background(accent.Mix(albumBase, .86)), style.TextColor(accent), style.Align(style.Center), style.Justify(style.Center)).Children(func() { glyph(icon, 20) })
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(6)).Children(func() {
				ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(8)).Children(func() {
					ui.Text(title).Style(style.FontSize(17), style.FontWeight(700), style.TextColor(paper), style.MinWidth(0), style.Shrink(1))
					if !n.Read {
						ui.Box().Style(style.Width(7), style.Height(7), style.NoShrink(true), style.Radius(4), style.Background(accent)).Label(Localize("未读"))
					}
					ui.Box().Style(style.Grow(1))
					if !n.At.IsZero() {
						mono(n.At.Format("15:04"), 13).Style(style.NoShrink(true), style.TextColor(secondary))
					}
				})
				if detail != "" {
					ui.Text(detail).Style(style.Width(style.Fill), style.FontSize(14), style.TextColor(secondary))
				}
				if action != "" {
					ui.Row().Style(style.Align(style.Center), style.Gap(5), style.Padding(5, 0), style.TextColor(s.toneText())).Children(func() {
						ui.Text(action).Style(style.FontSize(14), style.FontWeight(600))
						glyph("\uE76C", 14)
					})
				}
			})
		})
	})
}

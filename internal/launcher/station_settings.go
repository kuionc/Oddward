// SPDX-License-Identifier: GPL-3.0-or-later

package launcher

import (
	"fmt"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/nerv-base/Oddward/internal/launcher/state"
)

func (s *Shell) stationOption(kind state.EventKind, index int, label string, selected, disabled bool) {
	b := s.quietButton(fmt.Sprintf("station-%d-%d", kind, index), label, disabled).Style(style.Padding(0, 10), style.Height(34))
	if selected {
		b.Style(style.TextColor(s.toneText()), style.BorderColor(s.toneText()))
	}
	b.OnClick(func() { s.Dispatch(state.Event{Kind: kind, StationIndex: index}) })
}

func (s *Shell) stationAppearance() {
	p := s.Model.Station
	s.settingsGroupCard("visibility", func() {
		s.settingRow("hide-news", "", Localize("隐藏首页公告"), Localize("收起首页的公告和活动卡片。"), p.HideNews, false, state.StationNews)
		hairlineRule()
		ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			ui.Text(Localize("收藏封面")).Style(style.Grow(1))
			for _, o := range []struct{ mode, label string }{{"", Localize("固定")}, {"start", Localize("每次启动")}, {"daily", Localize("每天轮换")}} {
				b := s.quietButton("rotation-"+o.mode, o.label, false).OnClick(func() { s.Dispatch(state.Event{Kind: state.StationRotate, Message: o.mode}) })
				if p.Rotation == o.mode {
					b.Style(style.TextColor(s.toneText()))
				}
			}
		})
		hairlineRule()
		s.settingRow("privacy", "", Localize("隐私模式"), Localize("隐藏首页账号、时长与本性像素，遮盖签到、游戏数据和抽卡页的角色身份，静默桌面通知。"), p.Privacy, false, state.StationPrivacy)
		hairlineRule()
		s.settingRow("hide-time", "", Localize("隐藏游戏时长"), Localize("仅影响首页。"), p.HideTime, p.Privacy, state.StationTime)
		hairlineRule()
		s.settingRow("hide-energy", "", Localize("隐藏本性像素"), Localize("仅影响首页。"), p.HideEnergy, p.Privacy, state.StationEnergy)
		hairlineRule()
		ui.Row().Style(style.Align(style.Center), style.Gap(7)).Children(func() {
			ui.Text(Localize("背景亮度")).Style(style.Grow(1))
			for b := 20; b <= 100; b += 20 {
				s.stationOption(state.StationBrightness, b, fmt.Sprint(b, "%"), p.Brightness == b || p.Brightness == 0 && b == 100, false)
			}
		})
	})
}

func (s *Shell) stationLimits() {
	p := s.Model.Station
	s.settingsGroupCard("game-preload", func() {
		s.settingRow("auto-pause", "", Localize("游戏运行时暂停预下载"), Localize("退出游戏后只恢复自动暂停的任务。"), p.PausePreload, false, state.StationPause)
		ui.Text(Localize("游戏中预下载上限 · 同时受全局限速约束")).Style(style.TextColor(muted), style.FontSize(12))
		ui.Row().Style(style.Gap(8)).Children(func() {
			s.stationOption(state.StationLimit, 0, Localize("不限速"), p.GameLimitKiB == 0, p.PausePreload)
			for _, v := range []int{256, 512, 1024, 2048} {
				s.stationOption(state.StationLimit, v, fmt.Sprint(v, " KiB/s"), int64(v) == p.GameLimitKiB, p.PausePreload)
			}
		})
	})
}

func (s *Shell) diagnosticControls() {
	p := s.Model.Station
	available := s.Telemetry != nil && s.Telemetry.Available()
	ui.Text(Localize("使用统计")).Style(style.FontSize(23), style.FontWeight(700))
	s.settingsGroupCard("statistics", func() {
		if available {
			ui.Text(Localize("接收地址  ")+s.TelemetryURL).Style(style.TextColor(muted), style.FontSize(12))
		} else {
			ui.Text(Localize("当前构建未配置可用的统计服务。")).Style(style.TextColor(warning))
		}
		s.settingRow("telemetry", "", Localize("参与匿名使用统计"), Localize("每天发送 UTC 日期、启动器版本和每月更换的随机安装标识。关闭后清除本机标识。服务默认保留明细 35 天。"), p.Telemetry, !available && !p.Telemetry, state.StationTelemetry)
	})
	s.settingsGroupCard("diagnostics", func() {
		ui.Text(Localize("上报问题")).Style(style.FontSize(21), style.FontWeight(700))
		ui.Text(Localize("确认提交时默认附带诊断和脱敏日志，可在预览中关闭。")).Style(style.TextColor(muted), style.FontSize(12))
		if p.ReportCode == "" {
			s.accentButton("report-menu", Localize("选择问题并预览")).Style(style.AlignSelf(style.End), style.Height(40), style.Radius(12)).Menu(func(menu *ui.Menu) {
				for i, name := range []string{Localize("下载中断"), Localize("服务维护"), Localize("资源损坏"), Localize("界面异常"), Localize("启动失败")} {
					menu.Item(name).OnClick(func() { s.Dispatch(state.Event{Kind: state.StationReport, StationIndex: i}) })
				}
			})
			return
		}
		if p.Receipt != "" {
			ui.Text(Localize("已接收 · ") + p.Receipt).Style(style.TextColor(s.toneText()))
			s.stationOption(state.StationCancel, 0, Localize("完成"), false, false)
			return
		}
		s.secondaryDialog(Localize("上报问题"), ui.RoleAlertDialog, func() { s.Dispatch(state.Event{Kind: state.StationCancel}) }, func() {
			ui.Text(Localize("错误码  ") + p.ReportCode)
			version := s.TelemetryVersion
			if version == "" {
				version = Localize("开发版")
			}
			ui.Text(Localize("版本  ") + version)
			mono("ID  "+s.station.reportID, 13).Style(style.TextColor(muted))
			invalid := s.cloudEditor()
			if !available {
				ui.Text(Localize("当前构建未配置可用的统计服务。")).Style(style.TextColor(warning))
			} else if p.Failed {
				ui.Text(Localize("提交失败，可使用相同编号重试。")).Style(style.TextColor(warning))
			}
			ui.Row().Style(style.Width(style.Fill), style.Justify(style.End), style.Gap(12), style.Align(style.Center)).Children(func() {
				label := Localize("确认提交")
				if p.Failed {
					label = Localize("重试")
				} else if p.Sending {
					label = Localize("提交中…")
				}
				s.quietButton("report-cancel", Localize("取消"), p.Sending).Style(style.Background(bezel)).AutoFocus().OnClick(func() { s.Dispatch(state.Event{Kind: state.StationCancel}) })
				s.accentButton("report-submit", label).Disabled(func() bool { return p.Sending || !available || invalid() }).OnClick(func() { s.Dispatch(state.Event{Kind: state.StationSend}) })
			})
		})
	})
}

func (s *Shell) notificationSection() {
	p := s.Model.Station
	settingsSectionHeader(Localize("通知中心"), Localize("本次运行的最近 8 条通知"))
	s.settingsGroupCard("notices-list", func() {
		if p.Notices[0].Title == "" {
			ui.Text(Localize("暂无新通知")).Style(style.TextColor(muted))
			return
		}
		for i, n := range p.Notices {
			if n.Title == "" {
				break
			}
			label := Localize(n.Title)
			if !n.Read {
				label = "●  " + label
			}
			s.quietButton(fmt.Sprintf("notice-%d", i), label, false).OnClick(func() {
				s.Dispatch(state.Event{Kind: state.StationRead, StationIndex: i})
				if n.Page == state.LauncherSettings {
					s.selectSettingsSection(state.SettingsAbout)
				} else {
					s.Dispatch(state.Event{Kind: state.Navigate, Page: n.Page})
				}
			})
		}
		s.stationOption(state.StationRead, -1, Localize("全部已读"), false, !p.Unread())
	})
	if c := s.Model.CheckIn; c.Linked && !c.NeedsRelink && c.AccountID != "" && c.RoleID != "" {
		s.settingsGroupCard("energy-threshold", func() {
			ui.Text(Localize("本性像素提醒 · 当前账号")).Style(style.FontSize(16), style.FontWeight(600))
			ui.Text(Localize("只在同步读数从阈值以下升至阈值时提醒。")).Style(style.TextColor(muted), style.FontSize(12))
			ui.Row().Style(style.Gap(8)).Children(func() {
				for _, value := range []int{0, 80, 90, 100} {
					label := fmt.Sprintf("%d%%", value)
					if value == 0 {
						label = Localize("关闭")
					}
					s.stationOption(state.StationThreshold, value, label, s.Model.EnergyThreshold() == value, false)
				}
			})
		})
	}
	s.settingsGroupCard("notification-prefs", func() {
		s.settingRow("notify", "", Localize("桌面通知"), Localize("资源任务、更新、启动及关联状态变化时提醒。隐私模式下静默。"), p.Notifications, false, state.StationNotify)
		hairlineRule()
		s.settingRow("game-quiet", "", Localize("游戏中静默"), Localize("游戏运行时只在通知中心记录。"), p.GameQuiet, !p.Notifications, state.StationQuiet)
		hairlineRule()
		s.settingRow("night-quiet", "", Localize("夜间免打扰"), Localize("本地时间 22:00 到次日 08:00 静默。"), p.NightQuiet, !p.Notifications, state.StationNight)
	})
}

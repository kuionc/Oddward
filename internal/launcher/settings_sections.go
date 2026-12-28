// SPDX-License-Identifier: GPL-3.0-or-later

package launcher

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/nerv-base/Oddward/internal/launcher/state"
)

type settingsTab struct {
	label, icon string
	section     state.LauncherSettingsSection
}

// settingsTabs returns the navigation order shared by every platform, with
// platform-specific sections inserted by build-tagged helpers.
func (s *Shell) settingsTabs() []settingsTab {
	tabs := []settingsTab{
		{Localize("常规"), "\uE713", state.SettingsGeneral},
		{Localize("外观"), "\uE790", state.SettingsAppearance},
		{Localize("下载与网络"), "\uE774", state.SettingsNetwork},
	}
	tabs = append(tabs, s.platformSettingsTabs()...)
	tabs = append(tabs,
		settingsTab{Localize("文件"), "\uE8B7", state.SettingsFiles},
		settingsTab{Localize("通知"), "\uEA8F", state.SettingsNotifications},
		settingsTab{Localize("关于"), "\uE946", state.SettingsAbout},
	)
	return tabs
}

// generalSection holds choices about running Oddward itself.
func (s *Shell) generalSection() {
	if s.stationTheme() {
		ui.Text(Localize("启动与退出")).Style(style.FontSize(23), style.FontWeight(700))
	} else {
		settingsSectionHeader(Localize("常规"), Localize("窗口关闭行为与启动器更新体验"))
	}
	s.settingsGroupCard("general-card", func() {
		s.languagePicker()
		if s.stationTheme() {
			hairlineRule()
			s.windowBehaviour()
		}
		hairlineRule()
		s.settingRow("close-to-tray", "\uE753", Localize("关闭窗口时最小化到托盘"),
			Localize("关闭后 Oddward 继续在后台运行；从托盘图标重新打开，或在托盘菜单里退出。"), s.Model.CloseToTray, false, state.ToggleCloseToTray)
		hairlineRule()
		s.settingRow("check-updates", "\uE72C", Localize("启动时检查 Oddward 更新"),
			Localize("发现有新版本时在标题栏提示；关闭后可以在关于页手动检查。"), s.Model.CheckUpdates, false, state.ToggleCheckUpdates)
		hairlineRule()
		s.settingRow("show-update-notes", "\uE8A5", Localize("更新后显示更新内容"),
			Localize("升级到新版本后首次启动时展示本次更新说明。"), s.Model.Update.ShowNotesAfterUpdate, false, state.ToggleShowUpdateNotes)
	})
	s.tajiduoSessionCard()
	if !s.stationTheme() {
		s.settingsGroupCard("window-behaviour", s.windowBehaviour)
	}
	ui.Row().Style(style.Padding(0, 4), style.Align(style.Center), style.Gap(8)).Children(func() {
		mono("ESC", 10).Style(style.Padding(2, 6), style.Radius(5), style.Background(style.RGBA(255, 255, 255, .07)), style.TextColor(muted))
		ui.Text(Localize("返回上一页 · 托盘菜单可随时退出启动器")).Style(style.FontSize(12), style.TextColor(muted))
	})
}

func (s *Shell) windowBehaviour() {
	p := s.Model.Station
	s.settingRow("hide-on-play", "", Localize("游戏启动后收起窗口"), Localize("确认游戏进程运行后收起到托盘。"), p.HideOnLaunch, false, state.StationHide)
	hairlineRule()
	s.settingRow("restore-after-play", "", Localize("游戏退出后恢复窗口"), Localize("仅恢复本次自动收起的窗口。"), p.RestoreOnExit, !p.HideOnLaunch, state.StationRestore)
}

func (s *Shell) tajiduoAccountLabel(accountID string) string {
	if accountID == "" || s.Model.Station.Privacy {
		return ""
	}
	for i := 0; i < int(s.Model.HomeAccounts.Count); i++ {
		if a := s.Model.HomeAccounts.Accounts[i]; a.ID == accountID {
			return a.Label
		}
	}
	return ""
}

// tajiduoSessionCard exposes opt-in per-account Tajiduo session recovery and
// low-frequency background keepalive controls under General settings.
func (s *Shell) tajiduoSessionCard() {
	c := ui.Current()
	prefs := c.Preferences()
	opaque := prefs.HighContrast || prefs.ReduceTransparency
	l := s.Model.Wish.Link
	toneText := s.toneText()
	warnColor := s.wishWarningColor()

	configurable := !s.Model.HomeAccounts.Saving && l.CanConfigureSession()
	accountPrefix := ""
	if label := s.tajiduoAccountLabel(l.AccountID); label != "" {
		accountPrefix = Localize("当前账号 ") + label + " · "
	}

	badgeText := Localize("未保存账号")
	badgeColor := muted
	summary := Localize("尚未保存游戏账号；登录游戏并在「抽卡分析」关联塔吉多后可配置以下选项。")
	switch {
	case s.Model.HomeAccounts.Saving:
		badgeText = Localize("切换中")
		summary = Localize("正在切换当前游戏账号，请稍候…")
	case l.AccountID == "":
	case l.Phase == state.WishLinked:
		badgeText = Localize("已关联")
		badgeColor = toneText
		summary = accountPrefix + Localize("按当前账号单独保存，解除关联时会自动清空。")
	case l.Phase == state.WishNeedsRelink && l.RoleID != "":
		badgeText = Localize("关联已失效")
		badgeColor = warnColor
		summary = accountPrefix + Localize("续期凭据已失效；开启自动恢复可在下次使用时尝试恢复，或前往「抽卡分析」重新关联。")
	case l.Phase == state.WishNeedsRelink:
		badgeText = Localize("关联已损坏")
		badgeColor = warnColor
		summary = accountPrefix + Localize("本地塔吉多关联数据已损坏，请前往「抽卡分析」重新关联。")
	default:
		badgeText = Localize("未关联")
		summary = accountPrefix + Localize("当前账号尚未关联塔吉多；在「抽卡分析」完成关联后可开启以下选项。")
	}

	pillFill := badgeColor.Alpha(.15)
	pillBorder := badgeColor.Alpha(.42)
	if opaque {
		pillFill = s.theme.Surface
		pillBorder = badgeColor
	}

	s.settingsGroupCard("tajiduo-session-card", func() {
		ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(12)).Children(func() {
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(4)).Children(func() {
				ui.Text(Localize("塔吉多会话")).Style(style.FontSize(15), style.FontWeight(700), style.TextColor(paper))
				ui.Text(summary).Style(style.FontSize(12), style.TextColor(muted), style.LineHeight(1.5))
			})
			ui.Row().Style(
				style.Height(24), style.Padding(0, 10), style.Radius(12), style.Align(style.Center), style.Gap(6),
				style.Background(pillFill), style.BorderWidth(1), style.BorderColor(pillBorder),
			).Children(func() {
				ui.Box().Style(style.Width(6), style.Height(6), style.Radius(3), style.Background(badgeColor))
				ui.Text(badgeText).Style(style.FontSize(11.5), style.FontWeight(600), style.TextColor(badgeColor), style.SingleLine(true))
			})
		})
		hairlineRule()
		s.settingRow("tajiduo-auto-recover", "\uE72C", Localize("登录失效时自动恢复"),
			Localize("仅在续期凭据失效时尝试用当前已保存的游戏账号恢复，不发短信、不自动改绑角色；可能挤下手机端塔吉多登录，遇人机验证、账号或角色不一致即停止。"),
			l.AutoRecover, !configurable, state.WishLinkAutoRecoverToggle)
		if l.AutoRecoverError {
			ui.Text(Localize("无法保存「登录失效时自动恢复」，已恢复原状态。")).Style(style.FontSize(12), style.TextColor(warnColor), style.LineHeight(1.5))
		}
		hairlineRule()
		s.settingRow("tajiduo-keepalive", "\uE895", Localize("后台低频保持塔吉多登录"),
			Localize("仅在 Oddward 运行或最小化到托盘时每 12 小时低频续期会话，不注册系统计划任务，不触发抽卡同步或自动签到；不保证永久在线，遇失效或人机验证自动停止。"),
			l.Keepalive, !configurable, state.WishLinkKeepaliveToggle)
		if l.KeepaliveError {
			ui.Text(Localize("无法保存「后台低频保持塔吉多登录」，已恢复原状态。")).Style(style.FontSize(12), style.TextColor(warnColor), style.LineHeight(1.5))
		}
	})
}

// appearanceSection groups every visual preference, anchored by a live miniature
// Oddward viewport that reflects the active poster, art-derived tone and motion state.
func (s *Shell) appearanceSection() {
	toneText := s.toneText()

	settingsSectionHeader(Localize("外观"), Localize("主视觉、封面与动效偏好"))

	if s.Model.CustomBackground {
		hairlineRule()
		ui.Row().Key("custom-bg-card").Style(style.Width(style.Fill), style.Gap(14), style.Align(style.Center)).Children(func() {
			ui.Box().Style(style.Width(20), style.Height(20), style.NoShrink(true), style.Justify(style.Center), style.Align(style.Center), style.TextColor(toneText)).PassThrough(true).Children(func() {
				glyph("\uEB9F", 15)
			})
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(3)).Children(func() {
				ui.Text(Localize("已启用自定义静态背景")).Style(style.FontSize(14.5), style.FontWeight(600), style.TextColor(paper), style.SingleLine(true))
				ui.Text(Localize("当前使用海特洛相册中的照片作为启动器静态背景，强调色已自动适配。")).Style(style.FontSize(12), style.TextColor(muted), style.LineHeight(1.5))
			})
			s.quietButton("restore-official-bg", Localize("恢复官方背景"), s.Model.Gallery.Busy).Style(style.Height(34), style.Radius(stationButtonRadius), style.Padding(0, 14)).OnClick(func() {
				s.Dispatch(state.Event{Kind: state.GalleryClearCustomBackground})
			})
		})
	}
	s.settingsGroupCard("appearance-card", func() {
		s.settingRow("motion-setting", "\uE714", Localize("动态背景"), Localize("关闭后显示静态背景。"), s.Model.Motion, s.Model.Media == state.MediaUnavailable, state.ToggleMotion)
		hairlineRule()
		s.settingRow("reduced-motion", "\uE945", Localize("减少动态效果"), Localize("暂停背景播放和界面动画。"), s.Model.ReducedMotion, false, state.ToggleReducedMotion)
		hairlineRule()
		s.settingRow("accent-follow", "\uE790", Localize("强调色跟随版本主视觉"), Localize("关闭后可选择海特洛电台或经典黄色。"), s.Model.AccentFollow, false, state.ToggleAccentFollow)
		hairlineRule()
		s.settingRow("classic", "", Localize("经典黄色"), Localize("使用原版黄色和版本背景。关闭后显示电台封面。"), s.Model.Station.Classic, s.Model.AccentFollow, state.StationClassic)

	})

	ui.Text(Localize("可在「海特洛相册」中将任意照片设为自定义静态背景；也可通过启动参数 -background / -background-still 或 ODDWARD_BACKGROUND 环境变量覆盖，启动参数优先级最高。")).
		Style(style.FontSize(12), style.TextColor(muted), style.LineHeight(1.6), style.Padding(0, 4))
	s.stationAppearance()
	if s.Model.MediaPreview {
		ui.Text(Localize("MOCK · 媒体状态预览")).Style(style.FontSize(12), style.TextColor(muted), style.Padding(0, 4))
	}
}

// filesSection exposes launcher storage usage, safe cache cleanup, and the
// folders Oddward writes to — using clean single-plane hairline sheets with
// zero nested boxes.
func (s *Shell) filesSection() {
	settingsSectionHeader(Localize("文件"), Localize("本地数据占用、安全缓存清理与目录位置"))
	s.storageOverviewCard()

	folderRow := func(key, icon, title, detail, path string) {
		displayPath := path
		if displayPath == "" {
			displayPath = Localize("尚未配置路径")
		}
		ui.Row().Key(key).Style(style.Width(style.Fill), style.Gap(14), style.Align(style.Center)).Children(func() {
			ui.Box().Style(style.Width(20), style.Height(20), style.NoShrink(true), style.Justify(style.Center), style.Align(style.Center), style.TextColor(muted.Alpha(.88))).PassThrough(true).Children(func() {
				glyph(icon, 15.5)
			})
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(4)).Children(func() {
				ui.Text(title).Style(style.FontSize(14.5), style.FontWeight(600), style.TextColor(paper))
				ui.Text(detail).Style(style.FontSize(12), style.TextColor(muted), style.LineHeight(1.45))
				ui.Text(displayPath).Style(style.Font(monoFont), style.FontSize(11.5), style.TextColor(paper.Alpha(.68)), style.SingleLine(true)).Tooltip(path)
			})
			button := s.quietButton(key+"-open", Localize("打开文件夹"), s.OpenFolder == nil || path == "").
				Label(Localize("打开")+title+Localize("文件夹")).
				Style(style.Height(34), style.Radius(stationButtonRadius), style.Padding(0, 14))
			button.OnClick(func() {
				if s.OpenFolder != nil && path != "" {
					s.OpenFolder(path)
				}
			})
		})
	}
	game := s.Model.Managed.Root
	detail := Localize("已定位的游戏安装目录。")
	if game == "" {
		detail = Localize("还没有定位游戏；先在主页选择安装或定位。")
	}
	showLocal := s.LocalDataDir != "" && !strings.EqualFold(s.LocalDataDir, s.DataDir)
	s.settingsGroupCard("files-card", func() {
		folderRow("data-folder", "\uE8B7", Localize("设置与账号"), Localize("启动器配置、已保存账号与抽卡档案。"), s.DataDir)
		if showLocal {
			hairlineRule()
			folderRow("local-data-folder", "\uE8B7", Localize("本地数据与缓存"), Localize("本地数据库、媒体与图标缓存目录。"), s.LocalDataDir)
		}
		if s.LogsDir != "" {
			hairlineRule()
			folderRow("logs-folder", "\uE7C3", Localize("运行日志"), Localize("启动器本地诊断日志（自动轮转并脱敏常见凭据与链接参数）。"), s.LogsDir)
		}
		hairlineRule()
		folderRow("game-folder", "\uE7FC", Localize("游戏安装"), detail, game)
	})
}

type storageBarSegment struct {
	bytes int64
	color style.Color
}

// storageOverviewCard shows real measured launcher disk usage with a
// proportional multi-segment spectrum bar and per-category safe cache cleanup.
func (s *Shell) storageOverviewCard() {
	st := s.Model.Storage
	usage := st.Usage
	toneText := s.toneText()
	busy := st.Phase == state.StorageScanning || st.Phase == state.StorageClearing
	hasBackend := s.StorageBackend != nil
	totalBytes := usage.TotalBytes()
	totalCache := usage.TotalCacheBytes()
	coreColor := paper.Alpha(.48)
	mediaColor := toneText
	galleryColor := style.Hex("#B98EFF")
	iconsColor := style.Hex("#5AC8FA")
	newsColor := wishPityGreen
	logsColor := style.Hex("#FF9F6E")

	type cacheItem struct {
		kind   state.StorageCacheKind
		key    string
		title  string
		detail string
		color  style.Color
	}
	items := []cacheItem{
		{state.StorageCacheMedia, "media", Localize("背景媒体缓存"), Localize("官方动态背景视频与静态海报，不影响自定义静态背景。"), mediaColor},
		{state.StorageCacheGallery, "gallery", Localize("相册缩略图缓存"), Localize("海特洛相册解码缩略图，不影响原图与归档副本。"), galleryColor},
		{state.StorageCacheIcons, "icons", Localize("角色与物品图标缓存"), Localize("抽卡分析与游戏数据页缓存的头像、图标与缩略图。"), iconsColor},
		{state.StorageCacheNews, "news", Localize("公告与更新缓存"), Localize("官方公告封面、正文与更新说明封面缓存。"), newsColor},
		{state.StorageCacheLogs, "logs", Localize("运行日志"), Localize("启动器本地诊断日志（自动轮转并脱敏常见凭据与链接参数）。"), logsColor},
	}

	if st.Confirming {
		cancel := func() { s.Dispatch(state.Event{Kind: state.StorageCancelClear}) }
		s.secondaryDialog(Localize("确认清理"), ui.RoleAlertDialog, cancel, func() {
			name := Localize("清理全部缓存")
			if st.PendingKind.Valid() {
				name = items[st.PendingKind].title
			}
			s.settingLine(name, formatGalleryBytes(usage.ClearableBytes(st.PendingKind)))
			ui.Text(Localize("所选缓存或日志将被删除。账号、设置和游戏文件会保留。")).Style(style.TextColor(muted), style.Width(style.Fill))
			s.confirmActions(Localize("确认清理缓存"), cancel, func() { s.Dispatch(state.Event{Kind: state.StorageConfirmClear}) })
		})
	}

	sectionCard("storage-card").Style(style.Padding(20, 24), style.Gap(14)).Label(Localize("存储占用与缓存")).Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(12)).Children(func() {
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(3)).Children(func() {
				ui.Text(Localize("存储占用与缓存")).Style(style.FontSize(12), style.FontWeight(600), style.TextColor(muted), style.SingleLine(true))
				totalText := "—"
				if st.Loaded {
					totalText = formatGalleryBytes(totalBytes)
				} else if st.Phase == state.StorageScanning {
					totalText = Localize("正在统计…")
				}
				mono(totalText, 24).Style(style.FontWeight(700), style.TextColor(paper))
				sub := Localize("仅统计 Oddward 启动器目录，不包含游戏本体与相册归档照片。")
				if st.Loaded {
					sub = fmt.Sprintf(Localize("核心数据 %s · 可清理缓存 %s"), formatGalleryBytes(usage.CoreBytes+usage.OtherBytes), formatGalleryBytes(totalCache))
				} else if !hasBackend && !st.Loaded {
					sub = Localize("当前模式不读取本地磁盘占用。")
				}
				ui.Text(sub).Style(style.FontSize(12), style.TextColor(muted), style.SingleLine(true), style.Shrink(1)).Tooltip(sub)
			})
			ui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
				s.quietButton("storage-rescan", Localize("刷新"), busy || !hasBackend).
					Style(style.Height(32), style.Radius(stationButtonRadius), style.Padding(0, 14)).
					OnClick(func() {
						s.Dispatch(state.Event{Kind: state.StorageScanRequested})
					})
				clearDisabled := busy || !hasBackend || !st.Loaded || totalCache <= 0
				if !clearDisabled {
					s.accentButton("storage-clear-all", Localize("清理全部缓存")).
						Style(style.Height(32), style.Radius(stationButtonRadius), style.Padding(0, 15)).
						OnClick(func() {
							s.Dispatch(state.Event{Kind: state.StoragePreviewClear, Storage: state.StoragePayload{Kind: state.StorageCacheAll}})
						})
				} else {
					s.quietButton("storage-clear-all", Localize("清理全部缓存"), true).
						Style(style.Height(32), style.Radius(stationButtonRadius), style.Padding(0, 15))
				}
			})
		})

		segments := []storageBarSegment{
			{bytes: usage.CoreBytes + usage.OtherBytes, color: coreColor},
			{bytes: usage.CacheBytes[state.StorageCacheMedia], color: mediaColor},
			{bytes: usage.CacheBytes[state.StorageCacheGallery], color: galleryColor},
			{bytes: usage.CacheBytes[state.StorageCacheIcons], color: iconsColor},
			{bytes: usage.CacheBytes[state.StorageCacheNews], color: newsColor},
			{bytes: usage.CacheBytes[state.StorageCacheLogs], color: logsColor},
		}
		storageSpectrumBar(segments, totalBytes)

		switch {
		case st.Phase == state.StorageScanning:
			ui.Text(Localize("正在统计启动器数据与缓存占用…")).Style(style.FontSize(12), style.TextColor(muted))
		case st.Phase == state.StorageClearing:
			ui.Text(Localize("正在安全清理缓存，不影响账号、设置、抽卡与游戏文件…")).Style(style.FontSize(12), style.TextColor(toneText))
		case st.Error != "":
			ui.Text(Localize("操作未完成 · ")+Localize(st.Error)).Style(style.FontSize(12), style.TextColor(s.wishWarningColor()), style.LineHeight(1.5))
		case st.ClearedOnce:
			msg := fmt.Sprintf(Localize("已释放 %s 缓存空间，账号、设置、抽卡档案与自定义背景均已保留。"), formatGalleryBytes(st.LastCleared))
			if st.LastCleared == 0 {
				msg = Localize("缓存目录已经为空，没有可释放的文件。")
			}
			ui.Text(msg).Style(style.FontSize(12), style.TextColor(wishPityGreen), style.LineHeight(1.5))
		}

		hairlineRule()

		ui.Column().Style(style.Width(style.Fill), style.Gap(11)).Children(func() {
			for i, item := range items {
				if i > 0 {
					hairlineRule()
				}
				item := item
				b := usage.CacheBytes[item.kind]
				files := usage.CacheFiles[item.kind]
				sizeText := "—"
				if st.Loaded {
					sizeText = formatGalleryBytes(b)
				}
				clearingThis := st.Phase == state.StorageClearing && (st.ClearingKind == item.kind || st.ClearingKind == state.StorageCacheAll)
				btnLabel := Localize("清理")
				if clearingThis {
					btnLabel = Localize("清理中…")
				}
				ui.Row().Key("storage-row-"+item.key).Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(12)).Children(func() {
					ui.Box().Style(style.Width(7), style.Height(7), style.Radius(3.5), style.NoShrink(true), style.Background(item.color)).PassThrough(true)
					ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
						ui.Text(item.title).Style(style.FontSize(13.5), style.FontWeight(600), style.TextColor(paper), style.SingleLine(true))
						ui.Text(item.detail).Style(style.FontSize(11.5), style.TextColor(muted), style.SingleLine(true), style.Shrink(1)).Tooltip(item.detail)
					})
					ui.Column().Style(style.Align(style.End), style.NoShrink(true), style.Gap(1)).Children(func() {
						mono(sizeText, 13).Style(style.FontWeight(600), style.TextColor(paper.Alpha(.92)))
						if st.Loaded && files > 0 {
							mono(fmt.Sprintf(Localize("%d 项"), files), 10.5).Style(style.TextColor(muted))
						}
					})
					s.quietButton("storage-clear-"+item.key, btnLabel, busy || !hasBackend || !st.Loaded || b <= 0).
						Label(Localize("清理")+item.title).
						Style(style.Height(30), style.Radius(stationButtonRadius), style.Padding(0, 13)).
						OnClick(func() {
							s.Dispatch(state.Event{Kind: state.StoragePreviewClear, Storage: state.StoragePayload{Kind: item.kind}})
						})
				})
			}

			hairlineRule()

			protectedBytes := usage.CoreBytes + usage.OtherBytes
			coreSize := "—"
			if st.Loaded {
				coreSize = formatGalleryBytes(protectedBytes)
			}
			coreDetail := Localize("数据库、已保存账号、抽卡与签到档案、自定义静态背景，清理缓存绝不触碰。")
			if st.Loaded && usage.OtherBytes > 0 {
				coreDetail = fmt.Sprintf(Localize("数据库、账号、抽卡与签到档案、自定义背景 %s · 其他启动器文件 %s。"), formatGalleryBytes(usage.CoreBytes), formatGalleryBytes(usage.OtherBytes))
			}
			ui.Row().Key("storage-row-core").Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(12)).Children(func() {
				ui.Box().Style(style.Width(7), style.Height(7), style.Radius(3.5), style.NoShrink(true), style.Background(coreColor)).PassThrough(true)
				ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
					ui.Text(Localize("核心数据（受保护）")).Style(style.FontSize(13.5), style.FontWeight(600), style.TextColor(paper.Alpha(.88)), style.SingleLine(true))
					ui.Text(coreDetail).Style(style.FontSize(11.5), style.TextColor(muted), style.SingleLine(true), style.Shrink(1)).Tooltip(coreDetail)
				})
				mono(coreSize, 13).Style(style.FontWeight(600), style.TextColor(muted))
			})
		})
	})
}

// storageSpectrumBar paints a slim, proportional multi-segment bar showing how
// Oddward's measured bytes are distributed across core data and cache groups.
func storageSpectrumBar(segments []storageBarSegment, total int64) {
	ui.Box().Style(style.Width(style.Fill), style.Height(5), style.Radius(2.5), style.Background(style.RGBA(255, 255, 255, .09))).PassThrough(true).Draw(func(pt *ui.Painter, box ui.Rect) {
		if total <= 0 || box.W <= 0 {
			return
		}
		var active []storageBarSegment
		for _, seg := range segments {
			if seg.bytes > 0 {
				active = append(active, seg)
			}
		}
		if len(active) == 0 {
			return
		}
		gap := float32(2)
		usableW := box.W - gap*float32(len(active)-1)
		if usableW <= 0 {
			usableW = box.W
			gap = 0
		}
		x := box.X
		for i, seg := range active {
			w := usableW * float32(seg.bytes) / float32(total)
			if w < 3 {
				w = 3
			}
			if i == len(active)-1 || x+w > box.X+box.W {
				w = box.X + box.W - x
			}
			if w <= 0 {
				break
			}
			pt.Fill(ui.Rect{X: x, Y: box.Y, W: w, H: box.H}, seg.color, box.H/2)
			x += w + gap
		}
	})
}

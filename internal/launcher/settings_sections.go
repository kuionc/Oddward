// SPDX-License-Identifier: GPL-3.0-or-later

package launcher

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/nerv-base/Oddward/internal/launcher/state"
)

// generalSection holds choices about running Oddward itself.
func (s *Shell) generalSection() {
	settingsSectionHeader("常规", "窗口关闭行为与启动器更新体验")
	s.settingsGroupCard("general-card", func() {
		s.settingRow("close-to-tray", "\uE753", "关闭窗口时最小化到托盘",
			"关闭后 Oddward 继续在后台运行；从托盘图标重新打开，或在托盘菜单里退出。", s.Model.CloseToTray, false, state.ToggleCloseToTray)
		hairlineRule()
		s.settingRow("check-updates", "\uE72C", "启动时检查 Oddward 更新",
			"发现有新版本时在标题栏提示；关闭后可以在关于页手动检查。", s.Model.CheckUpdates, false, state.ToggleCheckUpdates)
		hairlineRule()
		s.settingRow("show-update-notes", "\uE8A5", "更新后显示更新内容",
			"升级到新版本后首次启动时展示本次更新说明。", s.Model.Update.ShowNotesAfterUpdate, false, state.ToggleShowUpdateNotes)
	})
	s.tajiduoSessionCard()
	ui.Row().Style(style.Padding(0, 4), style.Align(style.Center), style.Gap(8)).Children(func() {
		mono("ESC", 10).Style(style.Padding(2, 6), style.Radius(5), style.Background(style.RGBA(255, 255, 255, .07)), style.TextColor(muted))
		ui.Text("返回上一页 · 托盘菜单可随时退出启动器").Style(style.FontSize(12), style.TextColor(muted))
	})
}

func (s *Shell) tajiduoAccountLabel(accountID string) string {
	if accountID == "" {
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
		accountPrefix = "当前账号 " + label + " · "
	}

	badgeText := "未保存账号"
	badgeColor := muted
	summary := "尚未保存游戏账号；登录游戏并在「抽卡分析」关联塔吉多后可配置以下选项。"
	switch {
	case s.Model.HomeAccounts.Saving:
		badgeText = "切换中"
		summary = "正在切换当前游戏账号，请稍候…"
	case l.AccountID == "":
	case l.Phase == state.WishLinked:
		badgeText = "已关联"
		badgeColor = toneText
		summary = accountPrefix + "按当前账号单独保存，解除关联时会自动清空。"
	case l.Phase == state.WishNeedsRelink && l.RoleID != "":
		badgeText = "关联已失效"
		badgeColor = warnColor
		summary = accountPrefix + "续期凭据已失效；开启自动恢复可在下次使用时尝试恢复，或前往「抽卡分析」重新关联。"
	case l.Phase == state.WishNeedsRelink:
		badgeText = "关联已损坏"
		badgeColor = warnColor
		summary = accountPrefix + "本地塔吉多关联数据已损坏，请前往「抽卡分析」重新关联。"
	default:
		badgeText = "未关联"
		summary = accountPrefix + "当前账号尚未关联塔吉多；在「抽卡分析」完成关联后可开启以下选项。"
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
				ui.Text("塔吉多会话").Style(style.FontSize(15), style.FontWeight(700), style.TextColor(paper))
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
		s.settingRow("tajiduo-auto-recover", "\uE72C", "登录失效时自动恢复",
			"仅在续期凭据失效时尝试用当前已保存的游戏账号恢复，不发短信、不自动改绑角色；可能挤下手机端塔吉多登录，遇人机验证、账号或角色不一致即停止。",
			l.AutoRecover, !configurable, state.WishLinkAutoRecoverToggle)
		if l.AutoRecoverError {
			ui.Text("无法保存「登录失效时自动恢复」，已恢复原状态。").Style(style.FontSize(12), style.TextColor(warnColor), style.LineHeight(1.5))
		}
		hairlineRule()
		s.settingRow("tajiduo-keepalive", "\uE895", "后台低频保持塔吉多登录",
			"仅在 Oddward 运行或最小化到托盘时每 12 小时低频续期会话，不注册系统计划任务，不触发抽卡同步或自动签到；不保证永久在线，遇失效或人机验证自动停止。",
			l.Keepalive, !configurable, state.WishLinkKeepaliveToggle)
		if l.KeepaliveError {
			ui.Text("无法保存「后台低频保持塔吉多登录」，已恢复原状态。").Style(style.FontSize(12), style.TextColor(warnColor), style.LineHeight(1.5))
		}
	})
}

// appearanceSection groups every visual preference, anchored by a live miniature
// Oddward viewport that reflects the active poster, art-derived tone and motion state.
func (s *Shell) appearanceSection() {
	tone := s.tone()
	toneText := s.toneText()
	companion := s.toneCompanion()

	settingsSectionHeader("外观", "实时预览主视觉氛围、强调色与动效偏好")

	// Live miniature launcher stage preview: reflects actual poster & live tone.
	s.auraCard("appearance-preview-card", tone).Style(style.Padding(18, 20), style.Gap(0)).Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(20)).Children(func() {
			s.appearanceMiniStage(tone, toneText)
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(10)).Children(func() {
				ui.Column().Style(style.Gap(3)).Children(func() {
					ui.Text("主视觉光学主题").Style(style.FontSize(15.5), style.FontWeight(700), style.TextColor(paper), style.SingleLine(true))
					mode := "跟随版本主视觉取色"
					if !s.Model.AccentFollow || s.Accent.A == 0 {
						mode = "Oddward 默认信号金"
					}
					motionLabel := "完整动效"
					if !s.motion() {
						motionLabel = "已减少动态效果"
					}
					ui.Text(mode+" · "+motionLabel).Style(style.FontSize(12), style.TextColor(muted), style.SingleLine(true))
				})
				hairlineRule()
				ui.Row().Style(style.Align(style.Center), style.Gap(12)).PassThrough(true).Children(func() {
					swatch := func(c style.Color, label string) {
						ui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
							ui.Box().Style(style.Width(13), style.Height(13), style.Radius(6.5), style.Background(c), style.BorderWidth(1), style.BorderColor(pureWhite.Alpha(.34)))
							mono(label, 11).Style(style.TextColor(muted))
						})
					}
					swatch(tone, fmt.Sprintf("#%02X%02X%02X", tone.R, tone.G, tone.B))
					swatch(toneText, "可读色")
					swatch(companion, "伴色")
				})
			})
		})
	})

	s.settingsGroupCard("appearance-card", func() {
		s.settingRow("motion-setting", "\uE714", "动态背景", "关闭后显示静态背景。", s.Model.Motion, s.Model.Media == state.MediaUnavailable, state.ToggleMotion)
		hairlineRule()
		s.settingRow("reduced-motion", "\uE945", "减少动态效果", "暂停背景播放和界面动画。", s.Model.ReducedMotion, false, state.ToggleReducedMotion)
		hairlineRule()
		s.settingRow("accent-follow", "\uE790", "强调色跟随版本主视觉", "关闭后使用 Oddward 的默认黄色。", s.Model.AccentFollow, false, state.ToggleAccentFollow)
		if s.Model.CustomBackground {
			hairlineRule()
			ui.Row().Key("custom-bg-card").Style(style.Width(style.Fill), style.Gap(14), style.Align(style.Center)).Children(func() {
				ui.Box().Style(style.Width(20), style.Height(20), style.NoShrink(true), style.Justify(style.Center), style.Align(style.Center), style.TextColor(toneText)).PassThrough(true).Children(func() {
					glyph("\uEB9F", 15)
				})
				ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(3)).Children(func() {
					ui.Text("已启用自定义静态背景").Style(style.FontSize(14.5), style.FontWeight(600), style.TextColor(paper), style.SingleLine(true))
					ui.Text("当前使用海特洛相册中的照片作为启动器静态背景，强调色已自动适配。").Style(style.FontSize(12), style.TextColor(muted), style.LineHeight(1.5))
				})
				s.quietButton("restore-official-bg", "恢复官方背景", s.Model.Gallery.Busy).Style(style.Height(34), style.Radius(17), style.Padding(0, 14)).OnClick(func() {
					s.Dispatch(state.Event{Kind: state.GalleryClearCustomBackground})
				})
			})
		}
	})

	ui.Text("可在「海特洛相册」中将任意照片设为自定义静态背景；也可通过启动参数 -background / -background-still 或 ODDWARD_BACKGROUND 环境变量覆盖，启动参数优先级最高。").
		Style(style.FontSize(12), style.TextColor(muted), style.LineHeight(1.6), style.Padding(0, 4))
	if s.Model.MediaPreview {
		ui.Text("MOCK · 媒体状态预览").Style(style.FontSize(12), style.TextColor(muted), style.Padding(0, 4))
	}
}

// appearanceMiniStage renders a crisp 16:9 miniature of the Oddward window
// using the actual live poster and derived accent color so changes feel tactile.
func (s *Shell) appearanceMiniStage(tone, toneText style.Color) {
	ui.Box().Style(
		style.Width(208), style.Height(117), style.NoShrink(true),
		style.Radius(12), style.Overflow(style.Clip),
		style.BorderWidth(1), style.BorderColor(pureWhite.Alpha(.14)),
		ui.GradientFill(ui.LinearGradient{From: style.Hex("#1B202C"), To: style.Hex("#0B0D13"), Angle: 145}),
	).PassThrough(true).Children(func() {
		if s.Poster != nil {
			ui.Image(s.Poster).Fit(ui.Cover).Style(style.Position(style.Absolute), style.Left(0), style.Right(0), style.Top(0), style.Bottom(0)).PassThrough(true)
			ui.Box().Style(style.Position(style.Absolute), style.Left(0), style.Right(0), style.Bottom(0), style.Height(56), ui.GradientFill(ui.LinearGradient{
				Angle: 180,
				Stops: []ui.GradientStop{
					{Color: style.Transparent, At: 0},
					{Color: style.RGBA(6, 8, 13, .62), At: 1},
				},
			})).PassThrough(true)
		} else {
			ui.Box().Style(style.Position(style.Absolute), style.Right(-40), style.Top(-48), style.Width(150), style.Height(150), ui.GradientFill(ui.RadialGradient{
				Radius: 75,
				Stops: []ui.GradientStop{
					{Color: tone.Alpha(.28), At: 0},
					{Color: style.Transparent, At: 1},
				},
			})).PassThrough(true)
			ui.Box().Style(style.Position(style.Absolute), style.Right(-20), style.Top(-28), style.Width(112), style.Height(112), style.Radius(56), style.BorderWidth(1), style.BorderColor(tone.Alpha(.18))).PassThrough(true)
		}

		// Mini top sky-bar silhouette.
		ui.Row().Style(style.Position(style.Absolute), style.Left(0), style.Right(0), style.Top(7), style.Justify(style.Center)).PassThrough(true).Children(func() {
			ui.Row().Style(style.Width(68), style.Height(11), style.Radius(5.5), style.Padding(0, 6), style.Align(style.Center), style.Gap(5), style.Background(style.RGBA(12, 16, 28, .66)), style.BorderWidth(1), style.BorderColor(pureWhite.Alpha(.14))).Children(func() {
				ui.Box().Style(style.Width(12), style.Height(2), style.Radius(1), style.Background(toneText))
				ui.Box().Style(style.Width(8), style.Height(2), style.Radius(1), style.Background(pureWhite.Alpha(.26)))
				ui.Box().Style(style.Width(8), style.Height(2), style.Radius(1), style.Background(pureWhite.Alpha(.26)))
			})
		})

		// Mini bottom-left broadcast card silhouette.
		ui.Row().Style(style.Position(style.Absolute), style.Left(10), style.Bottom(10), style.Width(76), style.Height(24), style.Radius(6), style.Padding(4, 6), style.Align(style.Center), style.Gap(5), style.Background(style.RGBA(12, 16, 28, .68)), style.BorderWidth(1), style.BorderColor(pureWhite.Alpha(.12))).PassThrough(true).Children(func() {
			ui.Box().Style(style.Width(2), style.Height(12), style.Radius(1), style.Background(toneText))
			ui.Column().Style(style.Grow(1), style.Gap(3)).Children(func() {
				ui.Box().Style(style.Width(38), style.Height(2.5), style.Radius(1.25), style.Background(pureWhite.Alpha(.60)))
				ui.Box().Style(style.Width(26), style.Height(2), style.Radius(1), style.Background(pureWhite.Alpha(.26)))
			})
		})

		// Mini bottom-right live launch pill wearing s.tone().
		ui.Row().Style(style.Position(style.Absolute), style.Right(10), style.Bottom(10), style.Gap(4), style.Align(style.Center)).PassThrough(true).Children(func() {
			ui.Row().Style(style.Width(50), style.Height(16), style.Radius(8), style.Padding(0, 5), style.Align(style.Center), style.Gap(4), style.Background(tone), style.Shadow(style.BoxShadow{X: 0, Y: 3, Blur: 10, Spread: 0, Color: tone.Alpha(.42)})).Children(func() {
				ui.Box().Style(style.Width(8), style.Height(8), style.Radius(4), style.Background(s.onTone().Alpha(.82)))
				ui.Box().Style(style.Width(20), style.Height(2.5), style.Radius(1.25), style.Background(s.onTone().Alpha(.88)))
			})
			ui.Box().Style(style.Width(16), style.Height(16), style.Radius(8), style.Background(style.RGBA(12, 16, 28, .68)), style.BorderWidth(1), style.BorderColor(pureWhite.Alpha(.14)))
		})
	})
}

// filesSection exposes launcher storage usage, safe cache cleanup, and the
// folders Oddward writes to — using clean single-plane hairline sheets with
// zero nested boxes.
func (s *Shell) filesSection() {
	settingsSectionHeader("文件", "本地数据占用、安全缓存清理与目录位置")
	s.storageOverviewCard()

	folderRow := func(key, icon, title, detail, path string) {
		displayPath := path
		if displayPath == "" {
			displayPath = "尚未配置路径"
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
			button := s.quietButton(key+"-open", "打开文件夹", s.OpenFolder == nil || path == "").
				Label("打开"+title+"文件夹").
				Style(style.Height(34), style.Radius(17), style.Padding(0, 14))
			button.OnClick(func() {
				if s.OpenFolder != nil && path != "" {
					s.OpenFolder(path)
				}
			})
		})
	}
	game := s.Model.Managed.Root
	detail := "已定位的游戏安装目录。"
	if game == "" {
		detail = "还没有定位游戏；先在主页选择安装或定位。"
	}
	showLocal := s.LocalDataDir != "" && !strings.EqualFold(s.LocalDataDir, s.DataDir)
	s.settingsGroupCard("files-card", func() {
		folderRow("data-folder", "\uE8B7", "设置与账号", "启动器配置、已保存账号与抽卡档案。", s.DataDir)
		if showLocal {
			hairlineRule()
			folderRow("local-data-folder", "\uE8B7", "本地数据与缓存", "本地数据库、媒体与图标缓存目录。", s.LocalDataDir)
		}
		if s.LogsDir != "" {
			hairlineRule()
			folderRow("logs-folder", "\uE7C3", "运行日志", "启动器本地诊断日志（自动轮转并脱敏常见凭据与链接参数）。", s.LogsDir)
		}
		hairlineRule()
		folderRow("game-folder", "\uE7FC", "游戏安装", detail, game)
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
	tone := s.tone()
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
		{state.StorageCacheMedia, "media", "背景媒体缓存", "官方动态背景视频与静态海报，不影响自定义静态背景。", mediaColor},
		{state.StorageCacheGallery, "gallery", "相册缩略图缓存", "海特洛相册解码缩略图，不影响原图与归档副本。", galleryColor},
		{state.StorageCacheIcons, "icons", "角色与物品图标缓存", "抽卡分析与游戏数据页缓存的头像、图标与缩略图。", iconsColor},
		{state.StorageCacheNews, "news", "公告与更新缓存", "官方公告封面、正文与更新说明封面缓存。", newsColor},
		{state.StorageCacheLogs, "logs", "运行日志", "启动器本地诊断日志（自动轮转并脱敏常见凭据与链接参数）。", logsColor},
	}

	s.auraCard("storage-card", tone).Style(style.Padding(20, 24), style.Gap(14)).Label("存储占用与缓存").Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(12)).Children(func() {
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(3)).Children(func() {
				ui.Text("存储占用与缓存").Style(style.FontSize(12), style.FontWeight(600), style.TextColor(muted), style.SingleLine(true))
				totalText := "—"
				if st.Loaded {
					totalText = formatGalleryBytes(totalBytes)
				} else if st.Phase == state.StorageScanning {
					totalText = "正在统计…"
				}
				mono(totalText, 24).Style(style.FontWeight(700), style.TextColor(paper))
				sub := "仅统计 Oddward 启动器目录，不包含游戏本体与相册归档照片。"
				if st.Loaded {
					sub = fmt.Sprintf("核心数据 %s · 可清理缓存 %s", formatGalleryBytes(usage.CoreBytes+usage.OtherBytes), formatGalleryBytes(totalCache))
				} else if !hasBackend && !st.Loaded {
					sub = "当前模式不读取本地磁盘占用。"
				}
				ui.Text(sub).Style(style.FontSize(12), style.TextColor(muted), style.SingleLine(true), style.Shrink(1)).Tooltip(sub)
			})
			ui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
				s.quietButton("storage-rescan", "刷新", busy || !hasBackend).
					Style(style.Height(32), style.Radius(16), style.Padding(0, 14)).
					OnClick(func() {
						s.Dispatch(state.Event{Kind: state.StorageScanRequested})
					})
				clearDisabled := busy || !hasBackend || !st.Loaded || totalCache <= 0
				if !clearDisabled {
					s.accentButton("storage-clear-all", "清理全部缓存").
						Style(style.Height(32), style.Radius(16), style.Padding(0, 15)).
						OnClick(func() {
							s.Dispatch(state.Event{Kind: state.StorageClearRequested, Storage: state.StoragePayload{Kind: state.StorageCacheAll}})
						})
				} else {
					s.quietButton("storage-clear-all", "清理全部缓存", true).
						Style(style.Height(32), style.Radius(16), style.Padding(0, 15))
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
			ui.Text("正在统计启动器数据与缓存占用…").Style(style.FontSize(12), style.TextColor(muted))
		case st.Phase == state.StorageClearing:
			ui.Text("正在安全清理缓存，不影响账号、设置、抽卡与游戏文件…").Style(style.FontSize(12), style.TextColor(toneText))
		case st.Error != "":
			ui.Text("操作未完成 · "+st.Error).Style(style.FontSize(12), style.TextColor(s.wishWarningColor()), style.LineHeight(1.5))
		case st.ClearedOnce:
			msg := fmt.Sprintf("已释放 %s 缓存空间，账号、设置、抽卡档案与自定义背景均已保留。", formatGalleryBytes(st.LastCleared))
			if st.LastCleared == 0 {
				msg = "缓存目录已经为空，没有可释放的文件。"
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
				btnLabel := "清理"
				if clearingThis {
					btnLabel = "清理中…"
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
							mono(fmt.Sprintf("%d 项", files), 10.5).Style(style.TextColor(muted))
						}
					})
					s.quietButton("storage-clear-"+item.key, btnLabel, busy || !hasBackend || !st.Loaded || b <= 0).
						Label("清理"+item.title).
						Style(style.Height(30), style.Radius(15), style.Padding(0, 13)).
						OnClick(func() {
							s.Dispatch(state.Event{Kind: state.StorageClearRequested, Storage: state.StoragePayload{Kind: item.kind}})
						})
				})
			}

			hairlineRule()

			protectedBytes := usage.CoreBytes + usage.OtherBytes
			coreSize := "—"
			if st.Loaded {
				coreSize = formatGalleryBytes(protectedBytes)
			}
			coreDetail := "数据库、已保存账号、抽卡与签到档案、自定义静态背景，清理缓存绝不触碰。"
			if st.Loaded && usage.OtherBytes > 0 {
				coreDetail = fmt.Sprintf("数据库、账号、抽卡与签到档案、自定义背景 %s · 其他启动器文件 %s。", formatGalleryBytes(usage.CoreBytes), formatGalleryBytes(usage.OtherBytes))
			}
			ui.Row().Key("storage-row-core").Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(12)).Children(func() {
				ui.Box().Style(style.Width(7), style.Height(7), style.Radius(3.5), style.NoShrink(true), style.Background(coreColor)).PassThrough(true)
				ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
					ui.Text("核心数据（受保护）").Style(style.FontSize(13.5), style.FontWeight(600), style.TextColor(paper.Alpha(.88)), style.SingleLine(true))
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

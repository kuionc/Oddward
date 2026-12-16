// SPDX-License-Identifier: GPL-3.0-or-later

package launcher

import (
	"fmt"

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
	ui.Row().Style(style.Padding(0, 4), style.Align(style.Center), style.Gap(8)).Children(func() {
		mono("ESC", 10).Style(style.Padding(2, 6), style.Radius(5), style.Background(style.RGBA(255, 255, 255, .07)), style.TextColor(muted))
		ui.Text("返回上一页 · 托盘菜单可随时退出启动器").Style(style.FontSize(12), style.TextColor(muted))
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

// filesSection exposes the folders Oddward writes to — using clean single-plane
// hairline sheets with zero nested boxes.
func (s *Shell) filesSection() {
	settingsSectionHeader("文件", "本地数据与游戏目录位置")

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
	s.settingsGroupCard("files-card", func() {
		folderRow("data-folder", "\uE8B7", "设置与账号", "启动器配置、已保存账号与抽卡档案。", s.DataDir)
		hairlineRule()
		folderRow("game-folder", "\uE7FC", "游戏安装", detail, game)
	})
}

// SPDX-License-Identifier: GPL-3.0-or-later

package launcher

import (
	"fmt"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/nerv-base/Oddward/internal/launcher/state"
)

func (s *Shell) voicePackCard() {
	root := s.Model.Managed.Root
	if root == "" {
		return
	}
	c := ui.Current()
	prefs := c.Preferences()
	opaque := prefs.HighContrast || prefs.ReduceTransparency
	vp := s.Model.VoicePack
	p := state.PresentVoicePack(s.Model)
	tone := s.tone()
	toneText := s.toneText()

	cardFill := voicePackCardFill
	cardBorder := voicePackCardBorder
	if opaque {
		cardFill = s.theme.Surface
		cardBorder = muted
	}

	card := ui.Column().Key("voicepack-card").Role(ui.RoleGroup).Label(Localize("语音包管理")).Style(
		style.Width(style.Fill),
		style.Padding(voicePackCardPadY, voicePackCardPadX),
		style.Radius(voicePackCardRadius),
		style.Background(cardFill),
		style.BorderWidth(1),
		style.BorderColor(cardBorder),
		style.Gap(voicePackCardGap),
	)
	if s.stationTheme() {
		card.Style(style.Padding(10, 0), style.Background(style.Transparent), style.BorderWidth(0))
	}
	card.Children(func() {
		if s.stationTheme() {
			hairlineRule()
		}
		ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(downloadGap)).Children(func() {
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
				if s.stationTheme() {
					stationSection(Localize("语音包"), "\uE8A5", toneText)
				} else {
					ui.Text(Localize("语音包")).Style(style.FontSize(gameSettingsHeadingSize), style.FontWeight(600), style.TextColor(paper))
				}
				sub := Localize("读取中…")
				switch {
				case vp.Loading:
					sub = Localize("正在核对本地语音文件与游戏设置…")
				case vp.Loaded && p.CurrentCulture != "":
					sub = Localize("当前游戏语音设置：") + p.CurrentCulture
				case vp.Loaded:
					sub = Localize("未能读取当前语音设置")
				case s.VoicePackBackend == nil:
					sub = Localize("当前模式不读取本地语音包状态。")
				}
				ui.Text(sub).Style(style.FontSize(downloadCaptionSize), style.TextColor(muted), style.SingleLine(true))
			})
			if !vp.DetailsOpen {
				s.quietIconButton("voicepack-details", Localize("管理语音包"), "\uE76C", false).Style(style.MinWidth(stationActionWidth)).OnClick(func() { s.Dispatch(state.Event{Kind: state.VoicePackToggleDetails}) })
				return
			}
			s.quietButton("voicepack-refresh", Localize("刷新"), s.VoicePackBackend == nil || vp.Loading || vp.Busy).
				Label(Localize("刷新语音包状态")).
				Style(style.NoShrink(true), style.Height(voicePackButtonHeight), style.Radius(voicePackButtonRadius), style.Padding(0, voicePackButtonPadX)).
				OnClick(func() {
					s.Dispatch(state.Event{Kind: state.VoicePackLoad, Path: root})
				})
		})

		if p.BlockedReason != "" {
			ui.Text(localizedFeedback(p.BlockedReason)).Style(style.FontSize(downloadCaptionSize), style.TextColor(warning), style.LineHeight(1.5))
		} else if p.SettingsNotice != "" {
			ui.Text(localizedFeedback(p.SettingsNotice)+Localize("（可先下载语音文件，切换请在游戏内完成。）")).Style(style.FontSize(downloadCaptionSize), style.TextColor(warning), style.LineHeight(1.5))
		}
		if vp.Error != "" {
			ui.Text(localizedFeedback(vp.Error)).Style(style.FontSize(downloadCaptionSize), style.TextColor(warning), style.LineHeight(1.5))
		} else if vp.Notice != "" {
			ui.Text(Localize(vp.Notice)).Style(style.FontSize(downloadCaptionSize), style.TextColor(toneText), style.LineHeight(1.5))
		}

		if !vp.DetailsOpen {
			return
		}
		hairlineRule()

		for i, item := range p.Items {
			if i > 0 {
				hairlineRule()
			}
			s.voicePackRow(item, vp, tone, toneText, opaque)
		}

		hairlineRule()
		ui.Text(Localize("语音文件仅在游戏关闭后提交与切换；暂不提供删除语音包功能，如需清理请使用游戏内资源管理。")).
			Style(style.FontSize(voicePackFootSize), style.TextColor(muted), style.LineHeight(1.5))
	})
}

func (s *Shell) voicePackRow(item state.VoicePackItemView, vp state.VoicePackState, tone, toneText style.Color, opaque bool) {
	item.Name = Localize(item.Name)
	badgeColor := muted
	switch item.Status {
	case state.VoiceStatusActive:
		badgeColor = toneText
	case state.VoiceStatusInstalled:
		badgeColor = paper.Alpha(.88)
	case state.VoiceStatusDownloading, state.VoiceStatusVerifying, state.VoiceStatusCommitting, state.VoiceStatusSwitching:
		badgeColor = toneText
	case state.VoiceStatusFailed, state.VoiceStatusNeedsUpdate, state.VoiceStatusUnavailable:
		badgeColor = warning
	}
	pillFill := badgeColor.Alpha(.14)
	pillBorder := badgeColor.Alpha(.38)
	if opaque {
		pillFill = s.theme.Surface
		pillBorder = badgeColor
	}

	isCurrentTask := vp.ActiveLang == item.Language && (vp.Busy || vp.Phase == state.VoicePhasePaused)

	ui.Column().Key("voicepack-row-"+item.Language).Style(style.Width(style.Fill), style.Gap(voicePackRowInnerGap)).Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(downloadGap)).Children(func() {
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(3)).Children(func() {
				ui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
					ui.Text(item.Name).Style(style.FontSize(downloadBodySize), style.FontWeight(600), style.TextColor(paper), style.SingleLine(true))
					ui.Row().Style(
						style.Height(voicePackBadgeHeight),
						style.Padding(0, voicePackBadgePadX),
						style.Radius(voicePackBadgeHeight/2),
						style.Align(style.Center),
						style.Background(pillFill),
						style.BorderWidth(1),
						style.BorderColor(pillBorder),
					).Children(func() {
						ui.Text(Localize(item.StatusText)).Style(style.FontSize(voicePackBadgeFontSize), style.FontWeight(600), style.TextColor(badgeColor), style.SingleLine(true))
					})
				})
				meta := voicePackMetaText(item, vp, isCurrentTask)
				if meta != "" {
					ui.Text(meta).Style(style.FontSize(downloadCaptionSize), style.TextColor(muted), style.SingleLine(true))
				}
				if item.Status == state.VoiceStatusNeedsUpdate && item.CorruptFiles > 0 && item.Note == "" {
					item.Note = fmt.Sprintf(Localize("缺失 %d 个，需更新或修复 %d 个。"), item.MissingFiles, item.CorruptFiles)
				}
				if item.Note != "" {
					ui.Text(localizedFeedback(item.Note)).Style(style.FontSize(voicePackFootSize), style.TextColor(muted), style.LineHeight(1.4))
				}
			})

			ui.Row().Style(style.Align(style.Center), style.Gap(voicePackActionGap), style.NoShrink(true)).Children(func() {
				if item.CanSwitch {
					s.quietButton("voicepack-switch-"+item.Language, Localize("切换"), false).
						Label(fmt.Sprintf(Localize("切换到%s语音"), item.Name)).
						Style(style.Height(voicePackButtonHeight), style.Radius(voicePackButtonRadius), style.Padding(0, voicePackButtonPadX), style.BorderColor(toneText.Alpha(.55)), style.TextColor(toneText)).
						OnClick(func() {
							s.Dispatch(state.Event{
								Kind:      state.VoicePackSwitchRequest,
								VoicePack: state.VoicePackPayload{Language: item.Language},
							})
						})
				}
				if item.CanDownload {
					label := Localize(item.DownloadLabel)
					if label == "" {
						label = Localize("下载")
					}
					s.quietButton("voicepack-dl-"+item.Language, label, false).
						Label(fmt.Sprintf(Localize("%s%s语音包"), label, item.Name)).
						Style(style.Height(voicePackButtonHeight), style.Radius(voicePackButtonRadius), style.Padding(0, voicePackButtonPadX)).
						OnClick(func() {
							s.Dispatch(state.Event{
								Kind:      state.VoicePackDownloadRequest,
								VoicePack: state.VoicePackPayload{Language: item.Language, SwitchAfter: false},
							})
						})
				}
				if item.CanDownloadAndSwitch {
					s.quietButton("voicepack-dl-switch-"+item.Language, Localize("下载并切换"), false).
						Label(fmt.Sprintf(Localize("下载并切换到%s语音"), item.Name)).
						Style(style.Height(voicePackButtonHeight), style.Radius(voicePackButtonRadius), style.Padding(0, voicePackButtonPadX), style.BorderColor(toneText.Alpha(.55)), style.TextColor(toneText)).
						OnClick(func() {
							s.Dispatch(state.Event{
								Kind:      state.VoicePackDownloadRequest,
								VoicePack: state.VoicePackPayload{Language: item.Language, SwitchAfter: true},
							})
						})
				}
				if item.CanPause {
					s.quietButton("voicepack-pause-"+item.Language, Localize("暂停"), false).
						Label(fmt.Sprintf(Localize("暂停下载%s语音包"), item.Name)).
						Style(style.Height(voicePackButtonHeight), style.Radius(voicePackButtonRadius), style.Padding(0, voicePackButtonPadX)).
						OnClick(func() {
							s.Dispatch(state.Event{Kind: state.VoicePackPause})
						})
				}
				if item.CanResume {
					s.quietButton("voicepack-resume-"+item.Language, Localize("继续"), false).
						Label(fmt.Sprintf(Localize("继续下载%s语音包"), item.Name)).
						Style(style.Height(voicePackButtonHeight), style.Radius(voicePackButtonRadius), style.Padding(0, voicePackButtonPadX)).
						OnClick(func() {
							s.Dispatch(state.Event{
								Kind:      state.VoicePackDownloadRequest,
								VoicePack: state.VoicePackPayload{Language: item.Language, SwitchAfter: vp.SwitchAfter},
							})
						})
				}
				if item.CanCancel {
					s.quietButton("voicepack-cancel-"+item.Language, Localize("取消"), false).
						Label(fmt.Sprintf(Localize("取消%s语音包任务"), item.Name)).
						Style(style.Height(voicePackButtonHeight), style.Radius(voicePackButtonRadius), style.Padding(0, voicePackButtonPadX), style.TextColor(warning)).
						OnClick(func() {
							s.Dispatch(state.Event{Kind: state.VoicePackCancel})
						})
				}
			})
		})

		if isCurrentTask && vp.Total > 0 {
			progressTrack(float32(vp.Downloaded)/float32(vp.Total), voicePackProgressHeight, tone)
		}
	})
}

func voicePackMetaText(item state.VoicePackItemView, vp state.VoicePackState, isCurrentTask bool) string {
	if isCurrentTask && (vp.Phase == state.VoicePhaseDownloading || vp.Phase == state.VoicePhasePaused) {
		if vp.Total <= 0 {
			return Localize("正在准备下载…")
		}
		text := fmt.Sprintf(Localize("已下载 %s / %s"), formatVoiceBytes(vp.Downloaded), formatVoiceBytes(vp.Total))
		if vp.Phase == state.VoicePhaseDownloading && vp.Rate > 0 {
			text += " · " + formatVoiceBytes(vp.Rate) + "/s"
		}
		if vp.Phase == state.VoicePhaseDownloading && vp.ETASecs > 0 {
			text += fmt.Sprintf(Localize(" · 剩余 %ds"), vp.ETASecs)
		}
		return text
	}
	if item.TotalBytes <= 0 {
		return ""
	}
	if item.DownloadBytes > 0 && item.InstalledBytes > 0 {
		return fmt.Sprintf(Localize("已安装 %s · 需下载 %s（共 %s）"), formatVoiceBytes(item.InstalledBytes), formatVoiceBytes(item.DownloadBytes), formatVoiceBytes(item.TotalBytes))
	}
	if item.DownloadBytes > 0 {
		return fmt.Sprintf(Localize("需下载 %s"), formatVoiceBytes(item.DownloadBytes))
	}
	return fmt.Sprintf(Localize("已安装 %s"), formatVoiceBytes(item.TotalBytes))
}

func formatVoiceBytes(b int64) string {
	if b <= 0 {
		return "0 B"
	}
	const (
		kib = 1 << 10
		mib = 1 << 20
		gib = 1 << 30
	)
	switch {
	case b >= gib:
		return fmt.Sprintf("%.2f GiB", float64(b)/float64(gib))
	case b >= mib:
		return fmt.Sprintf("%.1f MiB", float64(b)/float64(mib))
	case b >= kib:
		return fmt.Sprintf("%.1f KiB", float64(b)/float64(kib))
	default:
		return fmt.Sprintf("%d B", b)
	}
}

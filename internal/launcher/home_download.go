// SPDX-License-Identifier: GPL-3.0-or-later

package launcher

import (
	"fmt"
	"math"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/nerv-base/Oddward/internal/launcher/state"
)

func (s *Shell) canPeekTransfer(primary state.Presentation) bool {
	m := s.Model
	return m.Overlay == state.NoOverlay && !primary.LocateExisting &&
		(primary.Task || m.Download.Phase != state.DownloadIdle && m.Download.Phase != state.DownloadDone || m.Download.Preload != state.PreloadStateUnavailable)
}

func (s *Shell) updateTransferPeek() {
	sig := s.ensureSignals()
	primary := state.Present(s.Model)
	canPeek := s.canPeekTransfer(primary)
	bounds := sig.dockEl.Bounds()
	onActions := sig.dockPtrInside && bounds.H > 0 && sig.dockPtrY >= bounds.H-s.dockHeight()
	if !canPeek || s.Model.HomeAccounts.Open || !sig.dockPtrInside {
		s.transferPeek = false
	} else if onActions {
		s.transferPeek = true
	}
	syncBoolSignal(sig.transferPeek, s.transferPeek)
}

// 保持右下角操作区挂载，避免计时和进度刷新关闭任务详情与体力便签。
func (s *Shell) dockHeight() float32 {
	if s.radioHome() {
		return stationLaunchHeight
	}
	return homeDockHeight
}

func (s *Shell) showAccountMenu() bool {
	m := s.Model
	return !m.Station.Privacy && (m.HomeAccounts.Count > 0 || s.stationTheme()) && !state.Present(m).LocateExisting
}

func (s *Shell) homeNormalDockMount() {
	sig := s.ensureSignals()

	ui.Shortcut(0, ui.KeyEscape, func() {
		if s.Model.HomeAccounts.Open && s.Model.Overlay == state.NoOverlay {
			s.Dispatch(state.Event{Kind: state.HomeAccountsClose})
		}
	})

	ui.Dynamic(func() {
		_ = sig.homeDock.Get()
		p := state.Present(s.Model)
		s.locateShown = s.Model.Page == state.Home && p.LocateExisting
		syncBoolSignal(sig.locateShown, s.locateShown)
		s.managedActionNote(p)
	})

	dock := ui.Column().Key("home-dock").
		Style(style.Position(style.Absolute), style.Right(dockRight), style.Bottom(func() style.Length {
			_ = sig.homeDock.Get()
			if s.radioHome() {
				return style.Px(stationDockBottom)
			}
			return style.Px(homeBottom)
		}), style.Align(style.End)).
		Ref(&sig.dockEl).
		OnPointerMove(func(_, py float32) {
			sig.dockPtrInside = true
			sig.dockPtrY = py
			s.updateTransferPeek()
		}).
		OnHover(func(in bool) {
			sig.dockPtrInside = in
			if !in {
				s.transferPeek = false
				syncBoolSignal(sig.transferPeek, false)
			}
		})

	dock.Children(func() {
		ui.Dynamic(func() {
			_ = sig.homeDock.Get()
			p := state.PresentPreload(s.Model)
			if s.radioHome() && p.Visible && !s.Model.HomeAccounts.Open {
				ui.Row().Style(style.Width(stationLaunchWidth+stationLaunchHeight+homeDockCompanionGap), style.Padding(14, 16), style.Align(style.Center), style.Gap(14), style.Radius(18), style.Background(albumBase), style.BorderWidth(1), style.BorderColor(hairline)).Children(func() {
					ui.Box().Style(style.Width(42), style.Height(42), style.Align(style.Center), style.Justify(style.Center), style.Background(s.tone().Mix(bezel, .87)), style.TextColor(s.toneText()), style.Radius(21)).Children(func() { glyph("\uE896", 20) })
					ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(3)).Children(func() {
						title := Localize("预下载")
						v := s.Model.Download.PreloadVersion
						if p.Label == "预下载" {
							title = Localize("预下载已开放")
							v = state.PresentDownload(s.Model).PreloadOfferVersion
						}
						ui.Text(title).Style(style.FontSize(16), style.FontWeight(700), style.SingleLine(true)).Tooltip(title)
						if v != "" {
							mono(v, 14).Style(style.TextColor(s.toneText()))
						}
					})
					s.homePreloadChip(p)
				})
				ui.Box().Style(style.Height(12))
			}
		})
		// Upper slot: 0=none, 1=transfer peek summary, 2=telemetry & account ribbon.
		ui.DynamicOn(func() uint8 {
			_ = sig.homeDock.Get()
			peeking := sig.transferPeek.Get()
			primary := state.Present(s.Model)
			canPeek := s.canPeekTransfer(primary)
			if canPeek && peeking && !s.Model.HomeAccounts.Open {
				return 1
			}
			_, hasStamina := s.homeStaminaAvailable()
			hasPlayTime := s.homePlayTimeAvailable()
			hasAccounts := s.showAccountMenu()
			if hasAccounts || hasStamina || hasPlayTime {
				return 2
			}
			return 0
		}, func(mode uint8) {
			switch mode {
			case 1:
				peekWrap := ui.Column().Key("home-transfer-wrap").Style(s.popupTransitionAttrs()...)
				peekWrap.Children(func() {
					ui.Dynamic(func() {
						_ = sig.homeDock.Get()
						s.homeTransferSummary(state.PresentDownload(s.Model))
						ui.Box().Style(style.Height(homeDownloadGap + 2))
					})
				})
			case 2:
				ui.Show(func() bool {
					_ = sig.homeDock.Get()
					m := s.Model
					return s.showAccountMenu() && m.HomeAccounts.Open
				}, func() {
					accWrap := ui.Column().Key("home-accounts-wrap").Style(s.popupTransitionAttrs()...)
					accWrap.Children(func() {
						ui.Dynamic(func() {
							_ = sig.homeDock.Get()
							s.homeAccountsPopup()
							ui.Box().Style(style.Height(homeDownloadGap))
						})
					})
				})
				// Unified Hethereau Telemetry & Account Ribbon directly above Launch Core.
				ui.Row().Key("home-command-telemetry").Style(style.Align(style.Center), style.Justify(style.End), style.Gap(8)).Children(func() {
					ui.DynamicOn(func() bool {
						_ = sig.homeDock.Get()
						ok := s.homePlayTimeAvailable()
						if !ok && s.playtimeOpen {
							s.playtimeOpen = false
						}
						return ok
					}, func(hasPlayTime bool) {
						if hasPlayTime {
							s.homePlayTimePillMount()
						}
					})
					ui.DynamicOn(func() bool {
						_ = sig.homeDock.Get()
						_, ok := s.homeStaminaAvailable()
						if !ok && s.staminaOpen {
							s.staminaOpen = false
						}
						return ok
					}, func(hasStamina bool) {
						if hasStamina {
							s.homeStaminaPillMount()
						}
					})
					ui.Dynamic(func() {
						_ = sig.homeDock.Get()
						m := s.Model
						if s.showAccountMenu() {
							current := m.HomeAccounts.Accounts[0]
							for i := 0; i < int(m.HomeAccounts.Count); i++ {
								if m.HomeAccounts.Accounts[i].ID == m.HomeAccounts.Current {
									current = m.HomeAccounts.Accounts[i]
								}
							}
							s.homeAccountRow(current)
						}
					})
				})
				ui.Box().Style(style.Height(homeDownloadGap + 4))
			}
		})

		ui.Dynamic(func() {
			_ = sig.homeDock.Get()
			primary := state.Present(s.Model)
			p := state.PresentDownload(s.Model)
			preload := state.PresentPreload(s.Model)
			height := s.dockHeight()
			ui.Row().Key("home-dock-actions").Style(style.Height(height), style.Align(style.Center), style.Gap(homePreloadChipGap)).Children(func() {
				if preload.Visible && !s.radioHome() {
					s.homePreloadChip(preload)
				}
				ui.Row().Key("home-dock-row").Style(style.Height(height), style.Align(style.Center), style.Gap(homeDockCompanionGap)).Children(func() {
					s.homeDockPrimary(primary, p)
					s.homeDockIcon("home-dock-game-settings", Localize("游戏设置"), "\uE713", func() {
						s.Dispatch(state.Event{Kind: state.OpenOverlay, Overlay: state.GameSettings})
					})
				})
			})
		})
	})

	ui.Dynamic(func() {
		_ = sig.homeDock.Get()
		s.footer()
	})
}

// homePreloadChip is the only preload surface on the home page. It carries its
// own percentage so a running preload never moves into the launch capsule.
func (s *Shell) homePreloadChip(p state.PreloadPresentation) {
	toneText := s.toneText()
	b := ui.ButtonBase().Key("home-preload").Label(Localize(p.Label)).Tooltip(versionDetail(p.Detail, p.DetailVersion)).
		Style(
			style.Width(homePreloadChipWidth), style.Height(homeDockHeight), style.Padding(0, 14), style.Gap(6),
			style.Align(style.Center), style.Justify(style.Center), style.Radius(homeDockHeight/2), style.TextColor(paper),
			style.Shadow(style.BoxShadow{X: 0, Y: 12, Blur: 30, Spread: -2, Color: style.RGBA(0, 0, 0, .30)}),
			style.FocusVisible(style.Of(style.BorderWidth(1), style.BorderColor(toneText))),
		).DimDisabled(true).Disabled(!p.Enabled).
		Style(style.Background(albumBase))

	if s.radioHome() {
		b.Style(style.Width(144), style.Height(38), style.Radius(10), style.Background(s.tone().Mix(bezel, .82)), style.TextColor(toneText))
	}
	b.Children(func() {
		if !s.radioHome() {
			glyph("\uE896", 14)
		}
		label := Localize(p.Label)
		if s.radioHome() && p.Label == "预下载" {
			label = Localize("开始预下载")
		}
		ui.Text(label).Style(style.FontSize(downloadCaptionSize), style.FontWeight(600), style.SingleLine(true)).PassThrough(true)
		if p.ShowBar {
			mono(fmt.Sprintf("%d%%", min(max(p.Percent, 0), 100)), 12).Style(style.FontWeight(600), style.TextColor(toneText))
		}
	})
	if p.Enabled && p.Action != 0 {
		b.OnClick(func() { s.Dispatch(state.Event{Kind: p.Action}) })
	}
}

func (s *Shell) homeDockIcon(key, label, icon string, act func()) ui.Element {
	toneText := s.toneText()
	b := ui.ButtonBase().Key(key).Label(label).Tooltip(label).
		Style(
			style.Width(homeDockHeight), style.Height(homeDockHeight),
			style.Align(style.Center), style.Justify(style.Center), style.Radius(homeDockHeight/2), style.TextColor(paper),
			style.Shadow(style.BoxShadow{X: 0, Y: 12, Blur: 30, Spread: -2, Color: style.RGBA(0, 0, 0, .32)}),
			style.FocusVisible(style.Of(style.BorderWidth(1), style.BorderColor(toneText))),
			style.Pressed(style.Opacity(.84)),
		).
		Style(style.Background(albumBase))
	if s.radioHome() {
		b.Style(style.Width(stationLaunchHeight), style.Height(stationLaunchHeight), style.Radius(stationLaunchHeight/2), style.Background(albumBase), style.BorderWidth(1), style.BorderColor(hairline))
	}
	b.Style(style.Hover(style.Background(albumBase.Mix(paper, .09))), s.colorTransition())
	s.buttonGlyph(b, icon, gameSettingsIconSize)
	return b.OnClick(act)
}

func (s *Shell) homeDockPrimary(p state.Presentation, d state.DownloadPresentation) {
	c := ui.Current()
	tone := s.tone()
	fg := s.onTone()
	toneText := s.toneText()

	prominent := p.Enabled && !p.Task

	attrs := []style.Attr{
		style.Width(homeDockPrimaryWidth), style.Height(homeDockHeight), style.Padding(0, 12), style.Gap(10),
		style.Align(style.Center), style.Justify(style.Center), style.Radius(homeDockHeight / 2), style.Overflow(style.Clip),
	}
	if s.radioHome() {
		attrs = append(attrs, style.Width(stationLaunchWidth), style.Height(stationLaunchHeight), style.Padding(0, 24, 0, 7), style.Radius(stationLaunchHeight/2))
	}
	if prominent {
		hoverShadow := style.Shadow(style.BoxShadow{X: 0, Y: 16, Blur: 40, Spread: -2, Color: tone.Alpha(.52)})
		attrs = append(attrs,
			style.TextColor(fg),
			style.Shadow(style.BoxShadow{X: 0, Y: 14, Blur: 33, Spread: -2, Color: tone.Alpha(.15)}),
			style.Hover(hoverShadow),
			style.FocusVisible(style.Of(hoverShadow, style.BorderWidth(1.5), style.BorderColor(fg))),
		)
		if s.motion() {
			transition := &ui.Transition{Shadow: true, Animation: ui.Animation{Duration: 180 * time.Millisecond}}
			if s.radioHome() {
				transition.Pose = true
				transition.Animation = ui.Animation{Duration: 120 * time.Millisecond, Ease: pageEaseOut}
				attrs = append(attrs, style.Pressed(style.Scale(launchPressScale)))
			}
			attrs = append(attrs, ui.Animate(transition))
		}
	} else {
		attrs = append(attrs,
			style.TextColor(paper),
			style.Shadow(style.BoxShadow{X: 0, Y: 12, Blur: 32, Spread: -2, Color: style.RGBA(0, 0, 0, .34)}),
			style.FocusVisible(style.Of(style.BorderWidth(1), style.BorderColor(toneText))),
		)
	}
	hovered := ui.NewSignal(false)
	b := ui.ButtonBase().Key("home-dock-primary").Label(Localize(p.Primary)).Style(attrs...).DimDisabled(false).Disabled(!p.Enabled).
		OnHover(func(in bool) { hovered.Set(in) })
	if p.Detail != "" {
		b.Tooltip(versionDetail(p.Detail, p.DetailVersion))
	}
	if prominent {
		b.Draw(func(pt *ui.Painter, r ui.Rect) {
			fill := tone
			switch {
			case pt.Pressed():
				fill = tone.Mix(ink, .14)
			case pt.Hovered():
				fill = tone.Mix(pureWhite, .14)
			}

			pt.Fill(r, fill, r.H/2)
		})
	} else {
		b.Style(style.Background(albumBase))
	}

	progress := (p.Task || s.Model.Download.Phase == state.DownloadRebuilding || s.Model.Download.Phase == state.DownloadCommitting) && d.ShowProgress
	eta := ""
	if progress {
		fraction := min(max(float64(d.Downloaded)/float64(d.Total), 0), 1)
		pct := fmt.Sprintf("%.0f%%", fraction*100)
		description := Localize(p.Status) + " · " + pct
		if d.ShowETA {
			eta = formatDuration(d.ETA)
			description += Localize(" · 预计剩余 ") + eta
		}
		b.Description(description)
		action := ""
		switch p.Primary {
		case "暂停下载":
			action = Localize("暂停")
		case "继续下载":
			action = Localize("继续")
		}
		b.DrawOver(func(pt *ui.Painter, r ui.Rect) {
			if fraction <= 0.005 || r.W <= 36 {
				return
			}
			// Luminous progress accent beam tracing the bottom interior lip.
			pad := float32(22)
			avail := r.W - 2*pad
			w := max(avail*float32(fraction), 8)
			pt.FillGradient(ui.Rect{X: r.X + pad, Y: r.Y + r.H - 3.5, W: w, H: 2.5}, ui.LinearGradient{
				Angle: 90,
				Stops: []ui.GradientStop{
					{Color: toneText.Alpha(.45), At: 0},
					{Color: toneText.Mix(pureWhite, .28), At: 1},
				},
			}, 1.25)
		})
		b.Children(func() {
			// Luminous orbital ring meter badge with glowing leading bead.
			ui.Row().Style(style.Width(homeDockBadgeSize), style.Height(homeDockBadgeSize), style.Align(style.Center), style.Justify(style.Center)).PassThrough(true).Draw(func(pt *ui.Painter, r ui.Rect) {
				paintOrbitalGauge(pt, r, float32(fraction), 2.3, style.RGBA(255, 255, 255, .15), toneText, true)
			}).Children(func() {
				mono(pct, 11).Style(style.FontWeight(700), style.TextColor(paper))
			})
			ui.Column().Style(style.Grow(1), style.MinWidth(0)).PassThrough(true).Children(func() {
				ui.DynamicOn(func() bool {
					return action != "" && (hovered.Get() || b.FocusVisible())
				}, func(showAction bool) {
					if showAction {
						ui.Text(action).Style(style.FontSize(downloadBodySize), style.FontWeight(600), style.SingleLine(true))
						return
					}
					ui.Text(Localize(p.Status)).Style(style.FontSize(13), style.FontWeight(600), style.SingleLine(true))
					if eta != "" {
						ui.Row().Style(style.Align(style.Center), style.Gap(3), style.TextColor(muted)).PassThrough(true).Children(func() {
							glyph("\uE895", 10)
							mono(eta, 11)
						})
					}
				})
			})
			switch p.Primary {
			case "暂停下载":
				glyph("\uE769", 13)
			case "继续下载":
				glyph("\uE768", 13)
			}
		})
	} else if p.Primary == "游戏运行中" && !s.Model.Download.GameSince.IsZero() {
		elapsed := c.Now().Sub(s.Model.Download.GameSince)
		if elapsed < 0 {
			elapsed = 0
		}
		b.Children(func() {
			// Concentric emerald orbital indicator while the game is live.
			ui.Box().Style(style.Width(18), style.Height(18)).PassThrough(true).Draw(func(pt *ui.Painter, r ui.Rect) {
				pt.Border(r, wishPityGreen.Alpha(.45), 1.2, 9)
				pt.Fill(ui.Rect{X: r.X + 5, Y: r.Y + 5, W: 8, H: 8}, wishPityGreen, 4)
			})
			ui.Column().PassThrough(true).Children(func() {
				ui.Text(Localize(p.Primary)).Style(style.FontSize(13), style.FontWeight(600), style.SingleLine(true))
				mono(formatDuration(int64(elapsed.Seconds())), 11).Style(style.TextColor(muted))
			})
		})
	} else {
		b.Children(func() {
			var icon string
			switch p.Primary {
			case "下载游戏", "更新游戏", "重试下载", "重试更新":
				icon = "\uE896"
			case "启动游戏", "重试启动":
				icon = "\uE768"
			}
			if s.radioHome() && prominent && icon != "" {
				s.launchRecord(hovered, icon, tone, fg)
				size := float32(26)
				title := Localize(p.Primary)
				if len([]rune(title)) > 8 {
					size = 18
				}
				ui.Text(title).Style(style.Grow(1), style.MinWidth(0), style.FontWeight(700), style.FontSize(size), style.SingleLine(true), style.TextAlign(style.Center)).PassThrough(true)
				ui.Row().Style(style.Gap(-6)).PassThrough(true).Children(func() {
					glyph("\uE76C", 15)
					glyph("\uE76C", 15)
				})
				return
			}
			if icon != "" {
				// Signature "异环" orbital medallion framing the primary action glyph.
				medallionBg := style.RGBA(0, 0, 0, .20)
				ringCol := fg.Alpha(.55)
				if fg == ink {
					medallionBg = ink.Alpha(.14)
					ringCol = ink.Alpha(.55)
				}
				ui.Row().Style(style.Width(30), style.Height(30), style.Radius(15), style.Background(medallionBg), style.Align(style.Center), style.Justify(style.Center)).PassThrough(true).DrawOver(func(pt *ui.Painter, r ui.Rect) {
					paintAnomalyRingAccent(pt, r, ringCol, fg)
				}).Children(func() {
					glyph(icon, 13)
				})
			}
			labelAttrs := []style.Attr{style.FontSize(16), style.FontWeight(700), style.LetterSpacing(0.8), style.SingleLine(true)}
			if fg == pureWhite {
				labelAttrs = append(labelAttrs, ui.TextShadow(0, 1, 6, style.RGBA(0, 0, 0, .35)))
			}
			ui.Text(Localize(p.Primary)).Style(labelAttrs...).PassThrough(true)
		})
	}
	b.OnClick(func() { s.Dispatch(state.Event{Kind: state.Primary}) })
}

// homeTransferSummary answers the hover question "what is it doing right now".
// It only displays backend-measured progress, throughput and remaining time,
// and keeps destructive cancellation accessible without dominating the card.
func (s *Shell) homeTransferSummary(p state.DownloadPresentation) {
	d := s.Model.Download
	toneText := s.toneText()
	isWarning := p.SpaceShort || p.Error != "" ||
		d.Phase == state.DownloadError || d.Phase == state.DownloadRecoveryRequired || d.Phase == state.DownloadStale ||
		d.Note == "disk-full" || d.Note == "disk-short" || d.Note == "official-running" || d.Note == "game-running" || d.Note == "login-running" || d.Note == "locked"
	dotColor := toneText
	switch {
	case isWarning:
		dotColor = warning
	case d.Phase == state.DownloadSuspended:
		dotColor = muted
	}
	card := ui.Column().Key("home-transfer-summary").Role(ui.RoleGroup).Label(Localize("下载详情")).
		Style(style.Width(homeTransferWidth), style.Padding(homeTransferPaddingY, homeDockPopupInset, homeTransferPaddingY, homeDockPopupInset), style.Gap(homeTransferGap), style.Radius(homeDockPopupRadius), style.Shadow(style.BoxShadow{X: 0, Y: 18, Blur: 42, Spread: -2, Color: style.RGBA(0, 0, 0, .40)})).Style(style.Background(albumBase))

	card.Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(7)).Children(func() {
			ui.Box().Style(style.Width(homeTransferDotSize), style.Height(homeTransferDotSize), style.Radius(homeTransferDotSize/2), style.Background(dotColor), style.Shadow(style.BoxShadow{X: 0, Y: 0, Blur: 6, Spread: 0, Color: dotColor.Alpha(.65)})).PassThrough(true)
			ui.Text(Localize(p.StageText)).Style(style.Grow(1), style.MinWidth(0), style.FontSize(homeTransferTitleSize), style.FontWeight(600), style.TextColor(paper), style.SingleLine(true))
			if p.CanCancel {
				s.homeTransferCancelButton()
			}
		})
		if p.ShowRate || p.ShowETA {
			ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(8)).Children(func() {
				if p.ShowRate {
					mono(formatRate(p.Rate), homeTransferSpeedSize).Style(style.FontWeight(600), style.TextColor(paper))
				}
				ui.Box().Style(style.Grow(1))
				if p.ShowETA {
					ui.Row().Style(style.Align(style.Center), style.Gap(3), style.TextColor(muted)).Children(func() {
						glyph("\uE895", 11)
						mono(Localize("剩 ")+formatDuration(p.ETA), homeTransferMetaSize)
					})
				}
			})
		}
		if p.ShowProgress {
			fraction := min(max(float64(p.Downloaded)/float64(p.Total), 0), 1)
			barValue := float32(fraction)
			barFill := toneText
			if d.Phase == state.DownloadSuspended {
				barFill = muted.Alpha(.72)
			}
			ui.ProgressBar(fraction).Key("home-transfer-progress").Label(Localize("当前阶段进度")).
				Style(style.Width(style.Fill), style.Height(homeTransferBarHeight), style.MinHeight(homeTransferBarHeight), style.Background(style.Transparent)).PassThrough(true).Draw(func(pt *ui.Painter, r ui.Rect) {
				pt.Fill(r, style.RGBA(255, 255, 255, .12), homeTransferBarHeight/2)
				if barValue > 0 {
					w := max(r.W*barValue, r.H)
					pt.FillGradient(ui.Rect{X: r.X, Y: r.Y, W: w, H: r.H}, ui.LinearGradient{
						Angle: 90,
						Stops: []ui.GradientStop{
							{Color: barFill.Alpha(.85), At: 0},
							{Color: barFill.Mix(pureWhite, .24), At: 1},
						},
					}, homeTransferBarHeight/2)
				}
			})
			bytes := formatSize(p.Downloaded, p.Total)
			if d.Kind == state.DownloadInstall && d.Stage == state.StageNetwork {
				bytes = installSize(p.Downloaded) + " / " + installSize(p.Total)
			}
			ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(6)).Children(func() {
				mono(bytes, homeTransferMetaSize).Style(style.TextColor(paper))
				ui.Box().Style(style.Grow(1))
				if (d.Stage == state.StageVerify || d.Stage == state.StageApply || d.Stage == state.StageCommit) && p.FilesTotal > 0 {
					mono(fmt.Sprintf(Localize("%d / %d 文件"), p.FilesDone, p.FilesTotal), homeTransferMetaSize).Style(style.TextColor(muted))
				}
			})
		}
		if p.NextAction != "" {
			if isWarning {
				ui.Box().Style(style.Width(style.Fill), style.Padding(5, 8), style.Radius(7), style.Background(homeTransferNoteFill), style.BorderWidth(1), style.BorderColor(warning.Alpha(.28))).Children(func() {
					ui.Text(Localize(p.NextAction)).Style(style.FontSize(homeTransferMetaSize), style.MaxLines(2), style.TextColor(warning))
				})
			} else {
				ui.Text(Localize(p.NextAction)).Style(style.FontSize(homeTransferMetaSize), style.MaxLines(2), style.TextColor(muted))
			}
		}
	})
}

func (s *Shell) homeTransferCancelButton() {
	hoverAttr := style.Of(style.Background(homeTransferCancelHover), style.TextColor(homeTransferCancelText))
	pressAttr := style.Of(style.Background(homeTransferCancelPress), style.TextColor(homeTransferCancelText))
	attrs := []style.Attr{
		style.Height(homeTransferCancelHeight), style.Padding(0, 7), style.Radius(homeTransferCancelRadius), style.Gap(3),
		style.Align(style.Center), style.Justify(style.Center),
		style.Background(homeTransferCancelFill), style.TextColor(muted),
		style.Hover(hoverAttr),
		style.FocusVisible(style.Of(hoverAttr, style.BorderWidth(1), style.BorderColor(s.toneText()))),
		style.Pressed(pressAttr),
	}
	if tr := s.colorTransition(); tr != (style.Attr{}) {
		attrs = append(attrs, tr)
	}
	b := ui.ButtonBase().Key("home-download-cancel").Label(Localize("取消任务")).Tooltip(Localize("取消当前任务")).Style(attrs...)
	b.Children(func() {
		glyph("\uE8BB", 9)
		ui.Text(Localize("取消任务")).Style(style.FontSize(homeTransferMetaSize), style.SingleLine(true)).PassThrough(true)
	}).OnClick(s.confirmDownloadCancel)
}

func (s *Shell) launchRecord(hovered *ui.Signal[bool], icon string, tone, fg style.Color) {
	angle := 0.0
	disc := ui.Box().Style(style.Width(62), style.Height(62), style.Align(style.Center), style.Justify(style.Center), style.TextColor(fg)).PassThrough(true).Draw(func(p *ui.Painter, r ui.Rect) {
		x, y := r.X+r.W/2, r.Y+r.H/2
		cityCircle(p, x, y, 31, fg)
		for i := range 6 {
			cityRing(p, x, y, 28-float32(i)*2, 1, tone.Alpha(.25))
		}
		stationArc(p, x, y, 26, 2.6, angle+3.34, angle+4.46, tone.Alpha(.65))
		stationArc(p, x, y, 26, 2.6, angle+.2, angle+1.32, tone.Alpha(.65))
		cityCircle(p, x, y, 15, tone)
	})
	disc.Children(func() {
		glyph(icon, 19)
		if s.motion() {
			ui.DynamicOn(hovered.Get, func(over bool) {
				// 两束反光相隔半圈，移出时缩短余下的滑行。
				start := ui.Current().Now()
				from := math.Mod(angle, math.Pi)
				duration := launchTurnDuration
				if !over {
					if from == 0 {
						return
					}
					duration = popupExitDuration
				}
				ui.OnFrame(func(frame ui.Frame) bool {
					t := min(1, float64(frame.Now.Sub(start))/float64(duration))
					angle = math.Pi - (math.Pi-from)*(1-t)*(1-t)*(1-t)
					disc.Repaint()
					return t < 1
				})
			})
		}
	})
}

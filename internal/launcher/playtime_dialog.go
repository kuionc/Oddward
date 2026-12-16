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

type (
	playtimeTabLensMatch     struct{}
	playtimeRangeLensMatch   struct{}
	playtimeCalModeLensMatch struct{}
)

func playTimeCalendarKey(pt state.PlayTimeState) string {
	return fmt.Sprintf("%d:%d:%d", pt.CalendarMode, pt.SelectedYear, pt.SelectedMonth)
}

func (s *Shell) playTimeModalMotionAttrs() []style.Attr {
	if !s.motion() {
		return nil
	}
	return []style.Attr{
		style.Enter(style.Y(18), style.Scale(0.94), style.Opacity(0)),
		style.Exit(style.Y(10), style.Scale(0.97), style.Opacity(0)),
		ui.Animate(&ui.Transition{
			Pose:         true,
			Opacity:      true,
			Animation:    ui.Animation{Spring: ui.SpringOptions{Duration: 280 * time.Millisecond, Bounce: 0.08}},
			ExitDuration: 160 * time.Millisecond,
			ExitEase:     ui.EaseOut,
		}),
	}
}

func (s *Shell) playTimeSlideMotionAttrs(dir int8) []style.Attr {
	if !s.motion() {
		return nil
	}
	if dir == 0 {
		return []style.Attr{
			style.Enter(style.Y(8), style.Scale(0.985), style.Opacity(0)),
			style.Exit(style.Y(-4), style.Opacity(0)),
			ui.Animate(&ui.Transition{
				Pose:         true,
				Opacity:      true,
				Animation:    ui.Animation{Duration: 210 * time.Millisecond, Ease: pageEaseOut},
				ExitDuration: 120 * time.Millisecond,
				ExitEase:     ui.EaseOut,
			}),
		}
	}
	dx := float32(dir) * 20
	return []style.Attr{
		style.Enter(style.X(dx), style.Opacity(0)),
		style.Exit(style.X(-dx*0.5), style.Opacity(0)),
		ui.Animate(&ui.Transition{
			Pose:         true,
			Opacity:      true,
			Animation:    ui.Animation{Duration: 210 * time.Millisecond, Ease: pageEaseOut},
			ExitDuration: 120 * time.Millisecond,
			ExitEase:     ui.EaseOut,
		}),
	}
}

func (s *Shell) playTimeBannerMotionAttrs() []style.Attr {
	if !s.motion() {
		return nil
	}
	return []style.Attr{
		style.Enter(style.Y(10), style.Scale(0.98), style.Opacity(0)),
		style.Exit(style.Y(8), style.Opacity(0)),
		ui.Animate(&ui.Transition{
			Pose:         true,
			Opacity:      true,
			Animation:    ui.Animation{Duration: 200 * time.Millisecond, Ease: pageEaseOut},
			ExitDuration: 130 * time.Millisecond,
			ExitEase:     ui.EaseOut,
		}),
	}
}

func (s *Shell) playTimeLensAttrs(match any, rad float32, toneText style.Color) []style.Attr {
	attrs := []style.Attr{
		style.Position(style.Absolute), style.Width(style.Fill), style.Height(style.Fill), style.Radius(rad),
		style.Background(toneText.Alpha(.22)),
		style.BorderWidth(1), style.BorderColor(toneText.Alpha(.46)),
	}
	if s.motion() {
		attrs = append(attrs, ui.Animate(&ui.Transition{
			Match:     match,
			Position:  true,
			Size:      true,
			Colors:    true,
			Animation: ui.Animation{Spring: ui.SpringOptions{Duration: 280 * time.Millisecond, Bounce: 0.12}},
		}))
	}
	return attrs
}

// playTimeDialogMount renders the full centered Liquid Glass playtime statistics
// & session management dialog when OverlayPlayTime is active.
func (s *Shell) playTimeDialogMount() {
	c := ui.Current()
	sig := s.ensureSignals()

	ui.Overlay(func() {
		ui.Box().Key("playtime-backdrop").Style(
			style.Position(style.Absolute), style.Left(0), style.Top(0), style.Right(0), style.Bottom(0),
			style.Background(style.RGBA(5, 7, 14, .48)),
			style.Dynamic(func() style.Attr {
				prefs := c.Preferences()
				return style.Of(s.overlayBackdropMotionAttrs(prefs.HighContrast || prefs.ReduceTransparency)...)
			}),
		)

		wrapAttrs := []style.Attr{
			style.Position(style.Absolute), style.Left(0), style.Top(0), style.Right(0), style.Bottom(0),
			style.Justify(style.Center), style.Align(style.Center),
			style.Padding(sheetInset),
		}
		wrapAttrs = append(wrapAttrs, s.playTimeModalMotionAttrs()...)
		wrap := ui.Row().Key("playtime-modal-wrap").Style(wrapAttrs...).PassThrough(true).Modal()
		wrap.OverlayShortcut(0, ui.KeyEscape, func() {
			s.Dispatch(state.Event{Kind: state.Dismiss})
		})
		wrap.Children(func() {
			panel := ui.Column().Key("playtime-panel").
				Role(ui.RoleDialog).Label("游戏时长统计").
				Style(
					style.Width(func() style.Length { return style.Px(min(playTimeDialogWidth, c.Size().Get().Width-2*sheetInset)) }),
					style.Height(func() style.Length { return style.Px(min(playTimeDialogHeight, c.Size().Get().Height-2*sheetInset)) }),
					style.Padding(18, 24, 14, 24), style.Gap(10),
					style.Radius(playTimeDialogRadius), style.Overflow(style.Clip),
					style.Shadow(style.BoxShadow{X: 0, Y: 24, Blur: 60, Spread: -2, Color: style.RGBA(0, 0, 0, .56)}),
				).
				Material(liquidGlass{Tint: style.RGBA(12, 15, 26, .68), Clarity: .26, Accent: s.toneText(), OpaqueFill: s.theme.Surface}).
				OnPressOutside(func() {
					if s.Model.PlayTime.ConfirmDeleteID == 0 {
						s.Dispatch(state.Event{Kind: state.Dismiss})
					}
				})

			panel.Children(func() {
				// Ambient orbital tint in top-left corner.
				ui.Box().Style(
					style.Position(style.Absolute), style.Left(-140), style.Top(-170), style.Width(380), style.Height(320),
					style.Dynamic(func() style.Attr {
						tone := sig.tone.Get()
						return ui.GradientFill(ui.RadialGradient{
							Radius: 190,
							Stops: []ui.GradientStop{
								{Color: tone.Alpha(.15), At: 0},
								{Color: style.Transparent, At: 1},
							},
						})
					}),
				).PassThrough(true)

				// Stable header with gliding segmented tabs.
				ui.Dynamic(func() {
					_ = sig.overlayContent.Get()
					_ = sig.tone.Get()
					s.playTimeHeaderRow()
				})

				ui.Box().Style(style.Width(style.Fill), style.Height(1), style.Background(style.RGBA(255, 255, 255, .10)))

				// Animated inline notice bar.
				ui.Show(sig.playtimeNoticeShown, func() {
					wrapNotice := ui.Box().Key("playtime-notice-wrap").Style(append([]style.Attr{style.Width(style.Fill)}, s.playTimeBannerMotionAttrs()...)...)
					wrapNotice.Children(func() {
						ui.Dynamic(func() {
							_ = sig.overlayContent.Get()
							_ = sig.tone.Get()
							s.playTimeNoticeBar()
						})
					})
				})

				// Scrollable content area with smooth animated tab switching.
				ui.ScrollView().Key("playtime-scroll").Style(style.Width(style.Fill), style.Grow(1), style.MinHeight(0)).Scrollbars(true).Children(func() {
					ui.DynamicOn(sig.playtimeTab.Get, func(tab state.PlayTimeTab) {
						dir := ui.Untrack(sig.playtimeTabDir.Get)
						paneAttrs := []style.Attr{style.Width(style.Fill), style.Gap(10), style.Padding(0, 4, 2, 0)}
						paneAttrs = append(paneAttrs, s.playTimeSlideMotionAttrs(dir)...)
						key := "playtime-pane-overview"
						if tab == state.PlayTimeTabRecords {
							key = "playtime-pane-records"
						}
						ui.Column().Key(key).Style(paneAttrs...).Children(func() {
							if tab == state.PlayTimeTabRecords {
								ui.Dynamic(func() {
									_ = sig.overlayContent.Get()
									_ = sig.tone.Get()
									s.playTimeRecordsTab(s.playtime.snapshot, s.Model.PlayTime, s.toneText())
								})
							} else {
								s.playTimeOverviewMount(sig)
							}
						})
					})
				})

				// Animated delete confirmation banner.
				ui.Show(sig.playtimeConfirmDel, func() {
					confirmWrap := ui.Box().Key("playtime-delete-confirm-wrap").Style(append([]style.Attr{style.Width(style.Fill)}, s.playTimeBannerMotionAttrs()...)...)
					confirmWrap.Children(func() {
						ui.Dynamic(func() {
							_ = sig.overlayContent.Get()
							s.playTimeDeleteConfirmBar(s.Model.PlayTime.ConfirmDeleteID, s.playtime.snapshot.Sessions)
						})
					})
				})

				// Footer row.
				ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {
					mono("ESC", 10).Style(style.Padding(2, 7), style.Radius(6), style.Background(style.RGBA(255, 255, 255, .07)), style.BorderWidth(1), style.BorderColor(style.RGBA(255, 255, 255, .10)), style.TextColor(muted))
					ui.Text("关闭当前面板").Style(style.FontSize(11.5), style.TextColor(muted), style.SingleLine(true))
					ui.Box().Style(style.Grow(1))
					ui.Text("仅统计通过 Oddward 启动的会话 · 跨零点按本地自然日拆分 · 数据仅保存在本地").
						Style(style.FontSize(11), style.TextColor(muted), style.SingleLine(true))
				})
			})
		})
	})
}

func (s *Shell) playTimeHeaderRow() {
	toneText := s.toneText()
	pt := s.Model.PlayTime
	snap := s.playtime.snapshot
	sum, live := s.playTimeLiveSummary()

	ui.Row().Key("playtime-header").Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(12)).Children(func() {
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
			mono("ODDWARD // PLAYTIME LEDGER", 10.5).Style(style.FontWeight(600), style.LetterSpacing(1.6), style.TextColor(toneText.Alpha(.90)))
			ui.Row().Style(style.Align(style.Center), style.Gap(10)).Children(func() {
				ui.Text("游戏时长统计").Style(style.FontSize(22), style.FontWeight(700), style.TextColor(paper), style.SingleLine(true))
				if sum.ActiveRunning {
					ui.Row().Style(style.Height(22), style.Padding(0, 9), style.Gap(5), style.Radius(11), style.Align(style.Center), style.Background(wishPityGreen.Alpha(.16)), style.BorderWidth(1), style.BorderColor(wishPityGreen.Alpha(.42))).Children(func() {
						ui.Box().Style(style.Width(6), style.Height(6), style.Radius(3), style.Background(wishPityGreen))
						mono("游玩中 "+state.FormatPlayTimeLive(live), 11).Style(style.FontWeight(700), style.TextColor(wishPityGreen))
					})
				}
			})
		})

		// Segmented tab switcher with spring-gliding active lens.
		ui.Row().Key("playtime-tabs").Style(style.Height(34), style.Padding(3), style.Gap(3), style.Radius(17), style.Background(style.RGBA(255, 255, 255, .06)), style.BorderWidth(1), style.BorderColor(style.RGBA(255, 255, 255, .10)), style.Align(style.Center)).Children(func() {
			s.playTimeSegTab("playtime-tab-overview", "统计概览", pt.Tab == state.PlayTimeTabOverview, toneText, func() {
				s.Dispatch(state.Event{Kind: state.PlayTimeSelectTab, PlayTime: state.PlayTimePayload{Tab: state.PlayTimeTabOverview}})
			})
			recLabel := "游玩记录"
			if len(snap.Sessions) > 0 {
				recLabel = fmt.Sprintf("游玩记录 (%d)", len(snap.Sessions))
			}
			s.playTimeSegTab("playtime-tab-records", recLabel, pt.Tab == state.PlayTimeTabRecords, toneText, func() {
				s.Dispatch(state.Event{Kind: state.PlayTimeSelectTab, PlayTime: state.PlayTimePayload{Tab: state.PlayTimeTabRecords}})
			})
		})

		noData := len(snap.Sessions) == 0 || pt.Busy
		s.playTimeMiniAction("playtime-export-json", "导出 JSON", noData, toneText, func() {
			s.Dispatch(state.Event{Kind: state.PlayTimeRequestExport, PlayTime: state.PlayTimePayload{ExportFormat: state.PlayTimeExportJSON}})
		})
		s.playTimeMiniAction("playtime-export-csv", "导出 CSV", noData, toneText, func() {
			s.Dispatch(state.Event{Kind: state.PlayTimeRequestExport, PlayTime: state.PlayTimePayload{ExportFormat: state.PlayTimeExportCSV}})
		})

		iconButton("playtime-close", "关闭面板", "\uE8BB", 32, func() {
			s.Dispatch(state.Event{Kind: state.Dismiss})
		})
	})
}

func (s *Shell) playTimeNoticeBar() {
	pt := s.Model.PlayTime
	msg := pt.Notice
	isErr := pt.NoticeIsError
	if msg == "" {
		msg = pt.Error
		isErr = true
	}
	if msg == "" {
		return
	}
	toneText := s.toneText()
	bg := toneText.Alpha(.14)
	border := toneText.Alpha(.36)
	fg := paper
	if isErr {
		bg = homeTransferNoteFill
		border = warning.Alpha(.42)
		fg = s.wishWarningColor()
	}
	ui.Row().Key("playtime-notice").Style(style.Width(style.Fill), style.Padding(7, 12), style.Radius(12), style.Background(bg), style.BorderWidth(1), style.BorderColor(border), style.Align(style.Center), style.Gap(8)).Children(func() {
		ui.Text(msg).Style(style.FontSize(12), style.TextColor(fg), style.Grow(1), style.SingleLine(true), style.Shrink(1))
		iconButton("playtime-notice-close", "关闭提示", "\uE8BB", 22, func() {
			s.Dispatch(state.Event{Kind: state.PlayTimeClearNotice})
		})
	})
}

func (s *Shell) playTimeOverviewMount(sig *shellSignals) {
	// 1) Overview KPI row (updates smoothly on live ticks without remounting charts).
	ui.Dynamic(func() {
		_ = sig.overlayContent.Get()
		_ = sig.tone.Get()
		sum, _ := s.playTimeLiveSummary()
		s.playTimeKPIRow(sum, s.tone(), s.toneText())
	})

	// 2) Daily trend bar chart card with animated 7d <-> 30d transitions.
	s.playTimeTrendCardMount(sig)

	// 3) Activity heatmap / monthly calendar card with animated mode & period transitions.
	s.playTimeActivityCardMount(sig)
}

func (s *Shell) playTimeKPIRow(sum PlayTimeSummary, tone, toneText style.Color) {
	ui.Row().Key("playtime-kpi-row").Style(style.Width(style.Fill), style.Gap(10), style.Align(style.Stretch)).Children(func() {
		ui.Column().Key("playtime-kpi-total").Style(style.Grow(1.2), style.Basis(0), style.MinWidth(0), style.Padding(10, 14), style.Radius(15), style.Gap(4)).
			Material(crystallineSurface{Tint: style.RGBA(18, 22, 36, .62), Aura: tone, Border: toneText.Alpha(.28)}).Children(func() {
			ui.Text("累计游玩").Style(style.FontSize(11), style.TextColor(muted), style.SingleLine(true))
			mono(state.FormatPlayTimeFull(sum.TotalDuration), 19).Style(style.FontWeight(700), style.TextColor(paper), style.SingleLine(true))
			ui.Textf("共启动 %d 次", sum.LaunchCount).Style(style.FontSize(11), style.TextColor(toneText), style.SingleLine(true))
		})

		kpiCard := func(key, title, val, sub string) {
			ui.Column().Key(key).Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Padding(10, 14), style.Radius(15), style.Gap(4)).
				Material(crystallineSurface{Tint: style.RGBA(18, 22, 36, .54)}).Children(func() {
				ui.Text(title).Style(style.FontSize(11), style.TextColor(muted), style.SingleLine(true))
				mono(val, 17.5).Style(style.FontWeight(700), style.TextColor(paper), style.SingleLine(true))
				ui.Text(sub).Style(style.FontSize(11), style.TextColor(muted), style.SingleLine(true), style.Shrink(1))
			})
		}

		kpiCard("playtime-kpi-today", "今日游玩",
			state.FormatPlayTimeFull(sum.TodayDuration),
			"上次："+formatPlayTimeRelative(sum.LastPlayedAt, sum.ActiveRunning, s.playTimeRefNow()))

		kpiCard("playtime-kpi-period", "本周 / 本月",
			state.FormatPlayTimeShort(sum.WeekDuration)+" / "+state.FormatPlayTimeShort(sum.MonthDuration),
			fmt.Sprintf("本周 %s", state.FormatPlayTimeFull(sum.WeekDuration)))

		avgText := "平均 0 分钟"
		if sum.LaunchCount > 0 {
			avgText = "平均 " + state.FormatPlayTimeFull(sum.AverageSession)
		}
		kpiCard("playtime-kpi-longest", "单次最长",
			state.FormatPlayTimeFull(sum.LongestSession),
			avgText)
	})
}

func (s *Shell) playTimeTrendCardMount(sig *shellSignals) {
	ui.Column().Key("playtime-trend-card").Style(style.Width(style.Fill), style.Padding(11, 15), style.Radius(16), style.Gap(7)).
		Material(crystallineSurface{Tint: style.RGBA(16, 20, 32, .56)}).Children(func() {
		// Card header: Title + 7d/30d switch with gliding lens + dynamic readout.
		ui.Dynamic(func() {
			_ = sig.overlayContent.Get()
			_ = sig.tone.Get()
			toneText := s.toneText()
			pt := s.Model.PlayTime
			days, rangeLabel := s.playTimeTrendDays(pt.ChartRange)
			var rangeTotal time.Duration
			for _, d := range days {
				rangeTotal += d.Duration
			}
			ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(10)).Children(func() {
				ui.Text("每日趋势").Style(style.FontSize(14), style.FontWeight(700), style.TextColor(paper), style.SingleLine(true))
				ui.Row().Style(style.Height(26), style.Padding(2), style.Gap(2), style.Radius(13), style.Background(style.RGBA(255, 255, 255, .06)), style.BorderWidth(1), style.BorderColor(style.RGBA(255, 255, 255, .10)), style.Align(style.Center)).Children(func() {
					s.playTimeCompactSwitch("playtime-range-7", "近 7 天", pt.ChartRange == state.PlayTimeRange7Days, playtimeRangeLensMatch{}, toneText, func() {
						sig.playtimeHoverBar.Set(-1)
						s.Dispatch(state.Event{Kind: state.PlayTimeSelectChartRange, PlayTime: state.PlayTimePayload{ChartRange: state.PlayTimeRange7Days}})
					})
					s.playTimeCompactSwitch("playtime-range-30", "近 30 天", pt.ChartRange == state.PlayTimeRange30Days, playtimeRangeLensMatch{}, toneText, func() {
						sig.playtimeHoverBar.Set(-1)
						s.Dispatch(state.Event{Kind: state.PlayTimeSelectChartRange, PlayTime: state.PlayTimePayload{ChartRange: state.PlayTimeRange30Days}})
					})
				})
				ui.Box().Style(style.Grow(1))
				ui.Dynamic(func() {
					hIdx := sig.playtimeHoverBar.Get()
					var activeDay *PlayTimeDay
					if hIdx >= 0 && hIdx < len(days) {
						d := days[hIdx]
						activeDay = &d
					} else if pt.SelectedDate != "" {
						for i := range days {
							if days[i].Date == pt.SelectedDate {
								d := days[i]
								activeDay = &d
								break
							}
						}
					}
					if activeDay != nil {
						readout := fmt.Sprintf("%s · %s · %d 次启动", activeDay.Date, state.FormatPlayTimeFull(activeDay.Duration), activeDay.Sessions)
						mono(readout, 11.5).Style(style.FontWeight(600), style.TextColor(toneText), style.SingleLine(true))
					} else {
						readout := fmt.Sprintf("%s合计 %s", rangeLabel, state.FormatPlayTimeFull(rangeTotal))
						mono(readout, 11.5).Style(style.TextColor(muted), style.SingleLine(true))
					}
				})
			})
		})

		// Animated bar chart body when toggling 7d <-> 30d.
		ui.DynamicOn(sig.playtimeChartRange.Get, func(rng state.PlayTimeChartRange) {
			attrs := []style.Attr{style.Width(style.Fill), style.Gap(5)}
			attrs = append(attrs, s.playTimeSlideMotionAttrs(0)...)
			key := "playtime-trend-7"
			if rng == state.PlayTimeRange30Days {
				key = "playtime-trend-30"
			}
			ui.Column().Key(key).Style(attrs...).Children(func() {
				ui.Dynamic(func() {
					_ = sig.overlayContent.Get()
					_ = sig.tone.Get()
					days, _ := s.playTimeTrendDays(rng)
					s.playTimeTrendBarsBody(days, s.Model.PlayTime.SelectedDate, s.toneText(), sig)
				})
			})
		})
	})
}

func (s *Shell) playTimeTrendDays(rng state.PlayTimeChartRange) ([]PlayTimeDay, string) {
	if rng == state.PlayTimeRange30Days {
		return s.playTimeLiveDays(s.playtime.snapshot.Recent30), "近 30 天"
	}
	return s.playTimeLiveDays(s.playtime.snapshot.Recent7), "近 7 天"
}

func (s *Shell) playTimeTrendBarsBody(days []PlayTimeDay, selectedDate string, toneText style.Color, sig *shellSignals) {
	var maxDur time.Duration
	for _, d := range days {
		if d.Duration > maxDur {
			maxDur = d.Duration
		}
	}

	// Chart plot row: Y-axis ticks + bars canvas.
	ui.Row().Style(style.Width(style.Fill), style.Height(playTimeBarPlotHeight), style.Gap(8), style.Align(style.Stretch)).Children(func() {
		ui.Column().Style(style.Width(42), style.Height(style.Fill), style.Justify(style.SpaceBetween), style.Align(style.End)).PassThrough(true).Children(func() {
			topLbl := "1h"
			midLbl := "30m"
			if maxDur > 0 {
				topLbl = state.FormatPlayTimeShort(maxDur)
				midLbl = state.FormatPlayTimeShort(maxDur / 2)
			}
			mono(topLbl, 10).Style(style.TextColor(muted), style.SingleLine(true))
			mono(midLbl, 10).Style(style.TextColor(muted), style.SingleLine(true))
			mono("0", 10).Style(style.TextColor(muted), style.SingleLine(true))
		})

		plotWrap := ui.Box().Key("playtime-bar-plot").Style(style.Grow(1), style.Height(style.Fill)).
			DrawOver(func(ptPaint *ui.Painter, r ui.Rect) {
				if r.W <= 0 || r.H <= 12 {
					return
				}
				prefs := ptPaint.Preferences()
				gridCol := style.RGBA(255, 255, 255, .07)
				baseCol := style.RGBA(255, 255, 255, .14)
				topY := r.Y + 5
				midY := r.Y + r.H/2
				baseY := r.Y + r.H - 4
				ptPaint.Line(r.X, topY, r.X+r.W, topY, 1, gridCol)
				ptPaint.Line(r.X, midY, r.X+r.W, midY, 1, gridCol)
				ptPaint.Line(r.X, baseY, r.X+r.W, baseY, 1, baseCol)

				n := len(days)
				if n == 0 {
					return
				}
				hIdx := sig.playtimeHoverBar.Peek()
				plotH := baseY - topY
				slotW := r.W / float32(n)
				barW := min(max(slotW*0.56, 6), 34)
				for i, d := range days {
					cx := r.X + slotW*(float32(i)+0.5)
					bx := cx - barW/2
					selected := d.Date == selectedDate
					hovered := i == hIdx
					barH := float32(3)
					fill := style.RGBA(255, 255, 255, .09)
					if d.Duration > 0 && maxDur > 0 {
						ratio := float32(d.Duration) / float32(maxDur)
						barH = max(ratio*plotH, 6)
						switch {
						case selected || hovered:
							fill = toneText
						case i == n-1:
							fill = toneText.Alpha(.84)
						case prefs.HighContrast:
							fill = toneText.Alpha(.78)
						default:
							fill = toneText.Alpha(.54)
						}
					} else if selected || hovered {
						fill = toneText.Alpha(.38)
					}
					rad := min(barW/2, 5)
					barRect := ui.Rect{X: bx, Y: baseY - barH, W: barW, H: barH}
					if (selected || hovered) && d.Duration > 0 && !prefs.HighContrast && !prefs.ReduceTransparency {
						ptPaint.Fill(ui.Rect{X: bx - 2, Y: barRect.Y - 2, W: barW + 4, H: barH + 2}, toneText.Alpha(.20), rad+2)
					}
					ptPaint.Fill(barRect, fill, rad)
				}
			})

		plotWrap.Children(func() {
			ui.Row().Style(style.Position(style.Absolute), style.Left(0), style.Right(0), style.Top(0), style.Bottom(0)).Children(func() {
				for i, d := range days {
					i, d := i, d
					label := fmt.Sprintf("趋势 %s，%s", d.Date, state.FormatPlayTimeFull(d.Duration))
					tip := fmt.Sprintf("%s，%s", d.Date, state.FormatPlayTimeFull(d.Duration))
					ui.ButtonBase().Key(fmt.Sprintf("pt-bar-%d-%s", i, d.Date)).Label(label).Tooltip(tip).
						Style(style.Grow(1), style.Basis(0), style.Height(style.Fill), style.Background(style.Transparent)).
						OnHover(func(in bool) {
							if in {
								sig.playtimeHoverBar.Set(i)
							} else if sig.playtimeHoverBar.Peek() == i {
								sig.playtimeHoverBar.Set(-1)
							}
						}).
						OnClick(func() {
							s.Dispatch(state.Event{Kind: state.PlayTimeSelectDate, PlayTime: state.PlayTimePayload{Date: d.Date}})
						})
				}
			})
		})
	})

	// X-axis date ticks aligned pixel-for-pixel with bar centers.
	ui.Row().Style(style.Width(style.Fill), style.Height(14), style.Padding(0, 0, 0, 50), style.Align(style.Center)).PassThrough(true).Children(func() {
		n := len(days)
		if n == 0 {
			return
		}
		step := 1
		if n > 10 {
			step = 5
		}
		for i, d := range days {
			show := n <= 10 || i == 0 || i == n-1 || i%step == 0
			text := ""
			if show {
				if i == n-1 {
					text = "今天"
				} else {
					text = fmt.Sprintf("%d/%d", int(d.Month), d.Day)
				}
			}
			col := muted
			if d.Date == selectedDate || i == n-1 {
				col = toneText
			}
			ui.Row().Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Justify(style.Center)).Children(func() {
				if text != "" {
					mono(text, 10).Style(style.TextColor(col), style.SingleLine(true))
				}
			})
		}
	})
}

func (s *Shell) playTimeActivityCardMount(sig *shellSignals) {
	ui.Column().Key("playtime-activity-card").Style(style.Width(style.Fill), style.Padding(11, 15), style.Radius(16), style.Gap(7)).
		Material(crystallineSurface{Tint: style.RGBA(16, 20, 32, .56)}).Children(func() {
		// Header: Title + Heatmap/Calendar mode toggle with gliding lens + Period Stepper + Readout/Legend.
		ui.Dynamic(func() {
			_ = sig.overlayContent.Get()
			_ = sig.tone.Get()
			toneText := s.toneText()
			pt := s.Model.PlayTime
			snap := s.playtime.snapshot
			year := snap.HeatmapYear
			if pt.SelectedYear > 0 {
				year = pt.SelectedYear
			}
			month := snap.CalendarMonth
			if pt.SelectedMonth >= 1 && pt.SelectedMonth <= 12 {
				month = pt.SelectedMonth
			}
			periodLabel := fmt.Sprintf("%d 年", year)
			if pt.CalendarMode == state.PlayTimeCalMonth {
				periodLabel = fmt.Sprintf("%d 年 %d 月", year, month)
			}

			ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(10)).Children(func() {
				ui.Text("游玩活跃度").Style(style.FontSize(14), style.FontWeight(700), style.TextColor(paper), style.SingleLine(true))
				ui.Row().Style(style.Height(26), style.Padding(2), style.Gap(2), style.Radius(13), style.Background(style.RGBA(255, 255, 255, .06)), style.BorderWidth(1), style.BorderColor(style.RGBA(255, 255, 255, .10)), style.Align(style.Center)).Children(func() {
					s.playTimeCompactSwitch("playtime-cal-heatmap", "年度热力图", pt.CalendarMode == state.PlayTimeCalHeatmap, playtimeCalModeLensMatch{}, toneText, func() {
						sig.playtimeHoverCal.Set("")
						s.Dispatch(state.Event{Kind: state.PlayTimeSelectCalendarMode, Now: s.now, PlayTime: state.PlayTimePayload{CalendarMode: state.PlayTimeCalHeatmap}})
					})
					s.playTimeCompactSwitch("playtime-cal-month", "月度日历", pt.CalendarMode == state.PlayTimeCalMonth, playtimeCalModeLensMatch{}, toneText, func() {
						sig.playtimeHoverCal.Set("")
						s.Dispatch(state.Event{Kind: state.PlayTimeSelectCalendarMode, Now: s.now, PlayTime: state.PlayTimePayload{CalendarMode: state.PlayTimeCalMonth}})
					})
				})

				ui.Row().Style(style.Height(26), style.Padding(0, 4), style.Gap(4), style.Radius(13), style.Background(style.RGBA(255, 255, 255, .05)), style.BorderWidth(1), style.BorderColor(style.RGBA(255, 255, 255, .10)), style.Align(style.Center)).Children(func() {
					iconButton("playtime-period-prev", "上一周期", "\uE72B", 22, func() {
						sig.playtimeHoverCal.Set("")
						s.Dispatch(state.Event{Kind: state.PlayTimeStepPeriod, Now: s.now, PlayTime: state.PlayTimePayload{Step: -1}})
					})
					mono(periodLabel, 11.5).Style(style.FontWeight(600), style.TextColor(paper), style.Padding(0, 4), style.SingleLine(true))
					iconButton("playtime-period-next", "下一周期", "\uE76C", 22, func() {
						sig.playtimeHoverCal.Set("")
						s.Dispatch(state.Event{Kind: state.PlayTimeStepPeriod, Now: s.now, PlayTime: state.PlayTimePayload{Step: 1}})
					})
				})

				ui.Box().Style(style.Grow(1))

				ui.Dynamic(func() {
					target := sig.playtimeHoverCal.Get()
					if target == "" {
						target = pt.SelectedDate
					}
					if target != "" {
						if d, ok := s.findPlayTimeDay(target); ok {
							mono(fmt.Sprintf("%s · %s", d.Date, state.FormatPlayTimeFull(d.Duration)), 11).
								Style(style.FontWeight(600), style.TextColor(toneText), style.SingleLine(true))
							return
						}
					}
					s.playTimeHeatmapLegend(toneText)
				})
			})
		})

		// Animated body for heatmap <-> calendar switch and prev/next period transitions.
		ui.DynamicOn(sig.playtimeCalKey.Get, func(calKey string) {
			dir := ui.Untrack(sig.playtimeCalDir.Get)
			attrs := []style.Attr{style.Width(style.Fill), style.Gap(5)}
			attrs = append(attrs, s.playTimeSlideMotionAttrs(dir)...)
			ui.Column().Key("playtime-cal-" + calKey).Style(attrs...).Children(func() {
				ui.Dynamic(func() {
					_ = sig.overlayContent.Get()
					_ = sig.tone.Get()
					pt := s.Model.PlayTime
					snap := s.playtime.snapshot
					if pt.CalendarMode == state.PlayTimeCalMonth {
						s.playTimeMonthCalendar(s.playTimeLiveDays(snap.MonthDays), pt.SelectedDate, s.toneText(), sig)
					} else {
						s.playTimeYearHeatmapView(s.playTimeLiveDays(snap.YearHeatmap), pt.SelectedDate, s.toneText(), sig)
					}
				})
			})
		})
	})
}

func (s *Shell) playTimeHeatmapLegend(toneText style.Color) {
	ui.Row().Style(style.Gap(4), style.Align(style.Center)).PassThrough(true).Children(func() {
		ui.Text("少").Style(style.FontSize(10), style.TextColor(muted), style.SingleLine(true))
		for lvl := uint8(0); lvl <= 4; lvl++ {
			col := playTimeLevelColor(lvl, toneText, false)
			ui.Box().Style(style.Width(10), style.Height(10), style.Radius(2.5), style.Background(col), style.BorderWidth(1), style.BorderColor(style.RGBA(255, 255, 255, .08)))
		}
		ui.Text("多").Style(style.FontSize(10), style.TextColor(muted), style.SingleLine(true))
	})
}

func (s *Shell) playTimeYearHeatmapView(days []PlayTimeDay, selectedDate string, toneText style.Color, sig *shellSignals) {
	if len(days) == 0 {
		ui.Text("该年份暂无日期数据").Style(style.FontSize(12), style.TextColor(muted))
		return
	}
	leadEmpty := (int(days[0].Weekday) + 6) % 7
	totalSlots := leadEmpty + len(days)
	cols := (totalSlots + 6) / 7
	if cols < 1 {
		cols = 1
	}

	// Compute the exact week-column index where each month begins so labels
	// sit dead-aligned above each month's first week column.
	monthCols := make([]int, 12)
	for i := range monthCols {
		monthCols[i] = -1
	}
	for i, d := range days {
		mIdx := int(d.Month) - 1
		if mIdx >= 0 && mIdx < 12 && monthCols[mIdx] < 0 {
			monthCols[mIdx] = (leadEmpty + i) / 7
		}
	}

	// Month labels header row: proportional column spans matching the matrix slots 1:1.
	ui.Row().Style(style.Width(style.Fill), style.Height(14), style.Padding(0, 0, 0, 26), style.Align(style.Center)).PassThrough(true).Children(func() {
		prevCol := 0
		for m := 0; m < 12; m++ {
			startCol := monthCols[m]
			if startCol < 0 {
				continue
			}
			if startCol > prevCol {
				ui.Box().Style(style.Grow(float32(startCol-prevCol)), style.Basis(0), style.MinWidth(0))
			}
			endCol := cols
			for next := m + 1; next < 12; next++ {
				if monthCols[next] >= 0 {
					endCol = monthCols[next]
					break
				}
			}
			span := max(endCol-startCol, 1)
			ui.Row().Style(style.Grow(float32(span)), style.Basis(0), style.MinWidth(0), style.Justify(style.Start)).Children(func() {
				mono(fmt.Sprintf("%d月", m+1), 9.5).Style(style.TextColor(muted), style.SingleLine(true))
			})
			prevCol = endCol
		}
	})

	// Weekday column (7 equal-height rows) + matrix canvas (7 equal-height rows × cols equal-width columns).
	ui.Row().Style(style.Width(style.Fill), style.Height(playTimeHeatmapGridHeight), style.Gap(6), style.Align(style.Stretch)).Children(func() {
		ui.Column().Style(style.Width(20), style.Height(style.Fill)).PassThrough(true).Children(func() {
			labels := [7]string{"一", "", "三", "", "五", "", "日"}
			for _, lbl := range labels {
				ui.Row().Style(style.Grow(1), style.Basis(0), style.Width(style.Fill), style.Align(style.Center), style.Justify(style.End)).Children(func() {
					if lbl != "" {
						ui.Text(lbl).Style(style.FontSize(9.5), style.TextColor(muted), style.SingleLine(true))
					}
				})
			}
		})

		var matrixEl ui.Element
		hitCell := func(px, py float32) (PlayTimeDay, bool) {
			b := matrixEl.Bounds()
			if b.W <= 0 || b.H <= 0 || px < 0 || py < 0 || px >= b.W || py >= b.H {
				return PlayTimeDay{}, false
			}
			slotW := b.W / float32(cols)
			slotH := b.H / 7
			col := int(math.Floor(float64(px / slotW)))
			row := int(math.Floor(float64(py / slotH)))
			if col < 0 || col >= cols || row < 0 || row >= 7 {
				return PlayTimeDay{}, false
			}
			idx := col*7 + row - leadEmpty
			if idx < 0 || idx >= len(days) {
				return PlayTimeDay{}, false
			}
			return days[idx], true
		}

		matrix := ui.Box().Key("playtime-heatmap-matrix").
			Role(ui.RoleGroup).Label("年度活跃热力图").
			Style(style.Grow(1), style.Height(style.Fill)).
			Ref(&matrixEl).
			OnPointerMove(func(px, py float32) {
				if d, ok := hitCell(px, py); ok {
					sig.playtimeHoverCal.Set(d.Date)
				} else if sig.playtimeHoverCal.Peek() != "" {
					sig.playtimeHoverCal.Set("")
				}
			}).
			OnHover(func(in bool) {
				if !in {
					sig.playtimeHoverCal.Set("")
				}
			}).
			OnClick(func() {
				if hovered := sig.playtimeHoverCal.Peek(); hovered != "" {
					s.Dispatch(state.Event{Kind: state.PlayTimeSelectDate, PlayTime: state.PlayTimePayload{Date: hovered}})
				}
			})

		matrix.DrawOver(func(ptPaint *ui.Painter, r ui.Rect) {
			if r.W <= 0 || r.H <= 0 {
				return
			}
			hc := ptPaint.Preferences().HighContrast
			slotW := r.W / float32(cols)
			slotH := r.H / 7
			cell := min(slotW-2.6, slotH-2.6)
			if cell < 4 {
				cell = 4
			}
			rad := min(cell*0.24, 3)
			hoveredDate := sig.playtimeHoverCal.Peek()

			for i, d := range days {
				slot := leadEmpty + i
				col := slot / 7
				row := slot % 7
				x := r.X + float32(col)*slotW + (slotW-cell)/2
				y := r.Y + float32(row)*slotH + (slotH-cell)/2
				rect := ui.Rect{X: x, Y: y, W: cell, H: cell}
				ptPaint.Fill(rect, playTimeLevelColor(d.Level, toneText, hc), rad)
				if d.Date == selectedDate || d.Date == hoveredDate {
					ptPaint.Border(rect, paper, 1.3, rad)
				}
			}
		})
	})
}

func (s *Shell) playTimeMonthCalendar(days []PlayTimeDay, selectedDate string, toneText style.Color, sig *shellSignals) {
	if len(days) == 0 {
		ui.Text("该月份暂无日期数据").Style(style.FontSize(12), style.TextColor(muted))
		return
	}
	todayStr := s.playTimeRefNow().Local().Format("2006-01-02")
	leadEmpty := (int(days[0].Weekday) + 6) % 7
	totalCells := leadEmpty + len(days)
	rows := (totalCells + 6) / 7
	cellH := float32(31)
	if rows >= 6 {
		cellH = 27
	}

	ui.Column().Key("playtime-month-calendar").Style(style.Width(style.Fill), style.Gap(4)).Children(func() {
		// Weekday headers Mon..Sun aligned 1:1 with the 7 day columns.
		ui.Row().Style(style.Width(style.Fill), style.Height(15), style.Gap(4), style.Align(style.Center)).PassThrough(true).Children(func() {
			for _, w := range []string{"周一", "周二", "周三", "周四", "周五", "周六", "周日"} {
				ui.Row().Style(style.Grow(1), style.Basis(0), style.Justify(style.Center)).Children(func() {
					ui.Text(w).Style(style.FontSize(10.5), style.TextColor(muted), style.SingleLine(true))
				})
			}
		})

		for r := 0; r < rows; r++ {
			r := r
			ui.Row().Style(style.Width(style.Fill), style.Gap(4)).Children(func() {
				for col := 0; col < 7; col++ {
					idx := r*7 + col - leadEmpty
					if idx < 0 || idx >= len(days) {
						// Match day-cell padding & border so flex widths stay 1:1 across partial rows.
						ui.Box().Style(
							style.Grow(1), style.Basis(0), style.MinWidth(0), style.Height(cellH),
							style.Padding(0, 9), style.BorderWidth(1), style.BorderColor(style.Transparent),
						)
						continue
					}
					d := days[idx]
					isToday := d.Date == todayStr
					isSel := d.Date == selectedDate
					bg := playTimeCalendarCellColor(d.Level, toneText)
					border := style.RGBA(255, 255, 255, .07)
					if d.Level >= 3 {
						border = toneText.Alpha(.40)
					}
					if isSel {
						border = paper
					} else if isToday {
						border = toneText.Alpha(.88)
					}
					label := fmt.Sprintf("日历 %s，%s", d.Date, state.FormatPlayTimeFull(d.Duration))
					tip := fmt.Sprintf("%s，%s", d.Date, state.FormatPlayTimeFull(d.Duration))
					cellAttrs := []style.Attr{
						style.Grow(1), style.Basis(0), style.MinWidth(0), style.Height(cellH),
						style.Padding(0, 9), style.Radius(9), style.Overflow(style.Clip),
						style.Align(style.Center),
						style.Background(bg), style.BorderWidth(1), style.BorderColor(border),
						style.Hover(style.BorderColor(toneText.Alpha(.85))),
						style.FocusVisible(style.BorderColor(paper)),
					}
					if tr := s.colorTransition(); tr != (style.Attr{}) {
						cellAttrs = append(cellAttrs, tr)
					}
					cell := ui.ButtonBase().Key("pt-cal-" + d.Date).Label(label).Tooltip(tip).Style(cellAttrs...).
						OnHover(func(in bool) {
							if in {
								sig.playtimeHoverCal.Set(d.Date)
							} else if sig.playtimeHoverCal.Peek() == d.Date {
								sig.playtimeHoverCal.Set("")
							}
						}).OnClick(func() {
						s.Dispatch(state.Event{Kind: state.PlayTimeSelectDate, PlayTime: state.PlayTimePayload{Date: d.Date}})
					})
					cell.Children(func() {
						if d.Level >= 3 {
							ui.Box().Style(style.Position(style.Absolute), style.Left(8), style.Right(8), style.Top(0), style.Height(2), style.Radius(1), style.Background(toneText.Alpha(.85))).PassThrough(true)
						}
						ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Justify(style.SpaceBetween)).PassThrough(true).Children(func() {
							dayCol := paper.Alpha(.88)
							if d.Level == 0 {
								dayCol = muted
							}
							if isToday {
								dayCol = toneText
							}
							mono(fmt.Sprintf("%d", d.Day), 11.5).Style(style.FontWeight(700), style.TextColor(dayCol), style.SingleLine(true))
							if d.Duration > 0 {
								mono(state.FormatPlayTimeShort(d.Duration), 10.5).Style(style.FontWeight(700), style.TextColor(paper), style.SingleLine(true))
							}
						})
					})
				}
			})
		}
	})
}

func (s *Shell) playTimeRecordsTab(snap PlayTimeSnapshot, pt state.PlayTimeState, toneText style.Color) {
	if len(snap.Sessions) == 0 {
		ui.Column().Key("playtime-records-empty").Style(style.Width(style.Fill), style.Padding(36, 24), style.Radius(18), style.Align(style.Center), style.Gap(8)).
			Material(crystallineSurface{Tint: style.RGBA(16, 20, 32, .52)}).Children(func() {
			if icon := lookupLauncherIcon("\uE895"); icon != nil {
				ui.Icon(icon).Style(style.FontSize(32), style.TextColor(muted))
			}
			ui.Text("还没有游戏时长记录").Style(style.FontSize(16), style.FontWeight(700), style.TextColor(paper))
			ui.Text("通过 Oddward 启动《异环》后会自动开始计时并在退出时结算。").
				Style(style.FontSize(12.5), style.TextColor(muted))
		})
		return
	}

	ui.Column().Key("playtime-records-list").Style(style.Width(style.Fill), style.Gap(8)).Children(func() {
		for _, sess := range snap.Sessions {
			sess := sess
			s.playTimeSessionRow(sess, pt, toneText)
		}
	})
}

func (s *Shell) playTimeSessionRow(sess PlayTimeSession, pt state.PlayTimeState, toneText style.Color) {
	startLocal := sess.StartedAt.Local()
	endStr := "进行中"
	if !sess.EndedAt.IsZero() {
		endLocal := sess.EndedAt.Local()
		if endLocal.Format("2006-01-02") == startLocal.Format("2006-01-02") {
			endStr = endLocal.Format("15:04")
		} else {
			endStr = endLocal.Format("01-02 15:04")
		}
	}
	timeRange := fmt.Sprintf("%s  %s — %s", startLocal.Format("2006-01-02"), startLocal.Format("15:04"), endStr)

	statusText, statusCol := "正常结束", muted
	switch sess.Status {
	case PlayTimeRunning:
		statusText, statusCol = "游玩中", wishPityGreen
	case PlayTimeCrashed:
		statusText, statusCol = "异常退出", homeTransferCancelText
		if sess.ExitCode != nil {
			statusText = fmt.Sprintf("异常退出 (%d)", *sess.ExitCode)
		}
	case PlayTimeInterrupted:
		statusText, statusCol = "记录中断", warning
	}

	dur := sess.Duration
	if sess.Status == PlayTimeRunning && !sess.StartedAt.IsZero() {
		liveDur := max(s.playTimeRefNow().Sub(sess.StartedAt), 0)
		if liveDur > dur {
			dur = liveDur
		}
	}

	ui.Row().Key(fmt.Sprintf("playtime-row-%d", sess.ID)).
		Style(style.Width(style.Fill), style.Padding(11, 14), style.Radius(14), style.Align(style.Center), style.Gap(12)).
		Material(crystallineSurface{Tint: style.RGBA(18, 22, 36, .52)}).Children(func() {
		ui.Box().Style(style.Width(8), style.Height(8), style.Radius(4), style.Background(statusCol))

		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(3)).Children(func() {
			mono(timeRange, 13).Style(style.FontWeight(600), style.TextColor(paper), style.SingleLine(true))
			ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				ui.Row().Style(style.Height(19), style.Padding(0, 7), style.Radius(9.5), style.Background(statusCol.Alpha(.15)), style.BorderWidth(1), style.BorderColor(statusCol.Alpha(.34)), style.Align(style.Center)).Children(func() {
					ui.Text(statusText).Style(style.FontSize(10.5), style.FontWeight(600), style.TextColor(statusCol), style.SingleLine(true))
				})
				if sess.GameVersion != "" {
					mono("v"+sess.GameVersion, 10.5).Style(style.TextColor(muted), style.SingleLine(true))
				}
				if sess.Status == PlayTimeInterrupted {
					ui.Text("启动器中断观察，仅计入已确认运行时间").Style(style.FontSize(10.5), style.TextColor(muted), style.SingleLine(true))
				}
			})
		})

		mono(state.FormatPlayTimeFull(dur), 14.5).Style(style.FontWeight(700), style.TextColor(toneText), style.SingleLine(true))

		delDisabled := pt.Busy || sess.Status == PlayTimeRunning
		delBtn := iconButton(fmt.Sprintf("playtime-del-%d", sess.ID), fmt.Sprintf("删除 %s 的游玩记录", startLocal.Format("2006-01-02 15:04")), "\uE74D", 30, func() {
			s.Dispatch(state.Event{Kind: state.PlayTimeRequestDelete, PlayTime: state.PlayTimePayload{SessionID: sess.ID}})
		})
		delBtn.Disabled(delDisabled).DimDisabled(true)
	})
}

func (s *Shell) playTimeDeleteConfirmBar(id int64, sessions []PlayTimeSession) {
	desc := "删除后无法恢复，并会重新计算统计时长。"
	for _, sess := range sessions {
		if sess.ID == id {
			desc = fmt.Sprintf("将删除 %s（%s）的游玩记录，删除后无法恢复。",
				sess.StartedAt.Local().Format("2006-01-02 15:04"), state.FormatPlayTimeFull(sess.Duration))
			break
		}
	}
	ui.Row().Key("playtime-delete-confirm").Role(ui.RoleAlertDialog).Label("确认删除游玩记录").
		Style(style.Width(style.Fill), style.Padding(12, 16), style.Radius(14), style.Background(style.RGBA(48, 20, 24, .82)), style.BorderWidth(1), style.BorderColor(homeTransferCancelText.Alpha(.45)), style.Align(style.Center), style.Gap(12)).Children(func() {
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
			ui.Text("确认删除这条游玩记录？").Style(style.FontSize(13.5), style.FontWeight(700), style.TextColor(paper))
			ui.Text(desc).Style(style.FontSize(11.5), style.TextColor(paper.Alpha(.82)), style.SingleLine(true), style.Shrink(1))
		})
		s.quietButton("playtime-del-cancel", "取消", false).Style(style.Height(32), style.Padding(0, 14)).OnClick(func() {
			s.Dispatch(state.Event{Kind: state.PlayTimeCancelDelete})
		})
		ui.ButtonBase().Key("playtime-del-confirm").Label("确认删除").Style(
			style.Height(32), style.Padding(0, 14), style.Radius(10),
			style.Justify(style.Center), style.Align(style.Center),
			style.Background(style.Hex("#D93D45")), style.TextColor(paper),
			style.Hover(style.Background(style.Hex("#E84C54"))),
			style.FocusVisible(style.BorderWidth(1.5), style.BorderColor(paper)),
			style.Pressed(style.Opacity(.85)),
		).Children(func() {
			ui.Text("确认删除").Style(style.FontSize(12.5), style.FontWeight(600), style.SingleLine(true))
		}).OnClick(func() {
			s.Dispatch(state.Event{Kind: state.PlayTimeConfirmDelete})
		})
	})
}

func (s *Shell) playTimeSegTab(key, label string, active bool, toneText style.Color, fn func()) {
	fg := muted
	if active {
		fg = paper
	}
	attrs := []style.Attr{
		style.Height(28), style.Padding(0, 12), style.Radius(14),
		style.Align(style.Center), style.Justify(style.Center),
		style.Background(style.Transparent), style.TextColor(fg),
		style.Hover(style.TextColor(paper)),
		style.FocusVisible(style.Of(style.BorderWidth(1), style.BorderColor(toneText))),
	}
	if tr := s.colorTransition(); tr != (style.Attr{}) {
		attrs = append(attrs, tr)
	}
	b := ui.ButtonBase().Key(key).Label(label).Style(attrs...)
	if active {
		b.Current(ui.CurrentPage)
	}
	b.Children(func() {
		if active {
			ui.Box().Key("playtime-tab-lens").Style(s.playTimeLensAttrs(playtimeTabLensMatch{}, 14, toneText)...).PassThrough(true)
		}
		ui.Text(label).Style(style.FontSize(12), style.FontWeight(600), style.SingleLine(true)).PassThrough(true)
	}).OnClick(fn)
}

func (s *Shell) playTimeCompactSwitch(key, label string, active bool, match any, toneText style.Color, fn func()) {
	fg := muted
	if active {
		fg = paper
	}
	attrs := []style.Attr{
		style.Height(22), style.Padding(0, 9), style.Radius(11),
		style.Align(style.Center), style.Justify(style.Center),
		style.Background(style.Transparent), style.TextColor(fg),
		style.Hover(style.TextColor(paper)),
		style.FocusVisible(style.Of(style.BorderWidth(1), style.BorderColor(toneText))),
	}
	if tr := s.colorTransition(); tr != (style.Attr{}) {
		attrs = append(attrs, tr)
	}
	ui.ButtonBase().Key(key).Label(label).Style(attrs...).Children(func() {
		if active {
			ui.Box().Key("lens-" + key).Style(s.playTimeLensAttrs(match, 11, toneText)...).PassThrough(true)
		}
		ui.Text(label).Style(style.FontSize(11), style.FontWeight(600), style.SingleLine(true)).PassThrough(true)
	}).OnClick(fn)
}

func (s *Shell) playTimeMiniAction(key, label string, disabled bool, toneText style.Color, fn func()) {
	fg := paper.Alpha(.88)
	if disabled {
		fg = style.Hex("#6E7482")
	}
	attrs := []style.Attr{
		style.Height(30), style.Padding(0, 10), style.Radius(10),
		style.Align(style.Center), style.Justify(style.Center),
		style.Background(style.RGBA(255, 255, 255, .07)),
		style.BorderWidth(1), style.BorderColor(style.RGBA(255, 255, 255, .13)),
		style.TextColor(fg),
		style.Hover(style.Of(style.Background(style.RGBA(255, 255, 255, .14)), style.BorderColor(toneText.Alpha(.65)))),
		style.FocusVisible(style.BorderColor(toneText)),
	}
	if !disabled {
		if tr := s.colorTransition(); tr != (style.Attr{}) {
			attrs = append(attrs, tr)
		}
	}
	b := ui.ButtonBase().Key(key).Label(label).Disabled(disabled).DimDisabled(false).Style(attrs...)
	b.Children(func() {
		ui.Text(label).Style(style.FontSize(11.5), style.FontWeight(500), style.SingleLine(true)).PassThrough(true)
	}).OnClick(fn)
}

func playTimeLevelColor(level uint8, toneText style.Color, highContrast bool) style.Color {
	if highContrast {
		switch level {
		case 0:
			return style.Hex("#202432")
		case 1:
			return toneText.Alpha(.38)
		case 2:
			return toneText.Alpha(.58)
		case 3:
			return toneText.Alpha(.80)
		default:
			return toneText
		}
	}
	switch level {
	case 0:
		return style.RGBA(255, 255, 255, .055)
	case 1:
		return toneText.Alpha(.24)
	case 2:
		return toneText.Alpha(.48)
	case 3:
		return toneText.Alpha(.72)
	default:
		return toneText.Alpha(.96)
	}
}

// playTimeCalendarCellColor keeps monthly calendar cells translucent enough
// that paper foreground text remains high-contrast across every version accent.
func playTimeCalendarCellColor(level uint8, toneText style.Color) style.Color {
	switch level {
	case 0:
		return style.RGBA(255, 255, 255, .04)
	case 1:
		return toneText.Alpha(.12)
	case 2:
		return toneText.Alpha(.20)
	case 3:
		return toneText.Alpha(.28)
	default:
		return toneText.Alpha(.38)
	}
}

func (s *Shell) findPlayTimeDay(date string) (PlayTimeDay, bool) {
	snap := s.playtime.snapshot
	for _, list := range [][]PlayTimeDay{
		s.playTimeLiveDays(snap.YearHeatmap),
		s.playTimeLiveDays(snap.MonthDays),
		s.playTimeLiveDays(snap.Recent30),
		s.playTimeLiveDays(snap.Recent7),
	} {
		for _, d := range list {
			if d.Date == date {
				return d, true
			}
		}
	}
	return PlayTimeDay{}, false
}

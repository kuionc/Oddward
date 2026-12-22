// SPDX-License-Identifier: GPL-3.0-or-later

package launcher

import (
	"sync"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/nerv-base/Oddward/internal/branding"
	"github.com/nerv-base/Oddward/internal/launcher/state"
)

func (s *Shell) navigation() {
	items := []struct {
		key, label, short, icon string
		page                    state.Page
	}{
		{"home", Localize("游戏主页"), Localize("主页"), "\uE80F", state.Home},
		{"wish-analysis", Localize("抽卡分析"), Localize("抽卡"), "\uE9D9", state.WishAnalysis},
		{"check-in", Localize("每日签到"), Localize("签到"), "\uE787", state.CheckIn},
		{"game-data", Localize("游戏数据"), Localize("数据"), "\uE8A5", state.GameData},
		{"gallery", Localize("相册"), Localize("相册"), "\uEB9F", state.Gallery},
		{"settings", Localize("启动器设置"), Localize("设置"), "\uE713", state.LauncherSettings},
	}

	tone := s.toneText()
	station := s.stationTheme()
	rail := ui.Box().Key("rail").Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Bottom(0), style.Width(railWidth), style.Background(bezel))
	if station {
		rail.Style(style.Background(stationRail))
	}
	rail.Children(func() {
		if station {
			ui.Box().Style(style.Position(style.Absolute), style.Left(24), style.Top(80), style.Width(28), style.Height(1), style.Background(hairline)).PassThrough(true)
		}
		ui.Box().Key("rail-mark").DragWindow().Style(style.Width(railWidth), style.Height(84), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
			ui.Icon(brandSymbol()).Style(style.Width(brandMarkSize), style.Height(brandMarkSize), style.TextColor(tone)).Label(Localize("Oddward 标志")).PassThrough(true)
		})
		for i, item := range items {
			selected := s.Model.Page == item.page
			fg, fill := muted, style.Transparent
			if selected {
				fg, fill = tone, s.tone().Alpha(.15)
			}
			pos := style.Top(float32(90 + i*70))
			if station {
				pos = style.Top(float32(105 + i*75))
			}
			if item.page == state.LauncherSettings {
				pos = style.Bottom(14)
			}
			hover := style.Of(style.Background(paper.Alpha(.1)), style.TextColor(paper))
			attrs := []style.Attr{style.Position(style.Absolute), pos, style.Left(8), style.Width(60), style.Height(railTileHeight), style.Radius(16), style.Gap(5), style.Align(style.Center), style.Justify(style.Center), style.Background(fill), style.TextColor(fg), style.Hover(hover), style.FocusVisible(hover), style.Pressed(style.Background(paper.Alpha(.18)))}
			if station && selected {
				attrs = append(attrs, style.BorderWidth(1), style.BorderColor(tone.Alpha(.16)))
			}
			if station && item.page == state.LauncherSettings {
				attrs = append(attrs, style.Height(48))
			}
			if tr := s.colorTransition(); tr != (style.Attr{}) {
				attrs = append(attrs, tr)
			}
			b := ui.ButtonBase().Key(item.key).Label(item.label).Tooltip(item.label).Style(attrs...)
			if selected {
				b.Current(ui.CurrentPage).Ref(&s.navigationFocus)
				if sig := s.rx.sig; sig != nil && sig.pendingNavFocus {
					sig.pendingNavFocus = false
					b.Focus()
				}
			}

			b.Children(func() {
				if selected {
					marker := ui.Box().Style(style.Position(style.Absolute), style.Left(0), style.Top(style.Percent(50)), style.Margin(-12, 0, 0, 0), style.Width(3), style.Height(24), style.Radius(2), style.Background(tone)).PassThrough(true)
					if station {
						marker.Style(s.indicatorMotion(railIndicator))
					}
				}
				ui.Box().Style(style.Width(60), style.Align(style.Center), style.Gap(5)).PassThrough(true).Children(func() {
					if station {
						glyph(item.icon, 24)
						if item.page != state.LauncherSettings {
							ui.Text(item.short).Style(style.Width(60), style.TextAlign(style.Center), style.SingleLine(true), style.FontSize(13), style.FontWeight(600), style.LetterSpacing(.5)).PassThrough(true)
						}
						return
					}
					glyph(item.icon, 22)
					ui.Text(item.short).Style(style.Width(60), style.TextAlign(style.Center), style.SingleLine(true), style.FontSize(12), style.FontWeight(600)).PassThrough(true)
				})
			}).OnClick(func() { s.Dispatch(state.Event{Kind: state.Navigate, Page: item.page}) })
		}
	})
}

var brandSymbol = sync.OnceValue(func() *ui.SVG {
	return ui.MustParseSVG(branding.SymbolSVG)
})

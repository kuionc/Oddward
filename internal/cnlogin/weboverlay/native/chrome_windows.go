// SPDX-License-Identifier: GPL-3.0-or-later
//go:build windows

package native

import (
	"fmt"
	"math"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/nerv-base/Oddward/internal/cnlogin/weboverlay"
	"github.com/nerv-base/Oddward/internal/uitext"
)

const (
	chromeTitleBarDIP      = float32(35)
	chromeSideWidthDIP     = float32(112)
	chromeBtnSize          = float32(28)
	chromeCardRadius       = float32(6)
	chromeLoadingDelayMS   = 900
	chromeRevealFallbackMS = 3500
)

var (
	colChromeBackdrop      = style.RGBA(8, 10, 14, 0.58)
	colChromeBackdropSolid = style.RGB(13, 15, 20)
	colChromeCardBg        = style.RGB(18, 20, 26)
	colChromeBarBgDefault  = style.RGB(14, 16, 22)
	colChromeBarDivider    = style.RGBA(255, 255, 255, 0.10)
	colChromeCardBorder    = style.RGBA(255, 255, 255, 0.16)
	colChromeBtnHover      = style.RGBA(255, 255, 255, 0.12)
	colChromeBtnPress      = style.RGBA(255, 255, 255, 0.18)
	colChromeCloseHover    = style.RGB(196, 43, 28)
	colChromeClosePress    = style.RGB(165, 34, 22)
	colChromeIcon          = style.RGB(224, 228, 236)
	colChromeIconDisabled  = style.RGBA(224, 228, 236, 0.28)
	colChromeSpinTrack     = style.RGBA(255, 255, 255, 0.16)
	colChromeTitle         = style.RGB(168, 173, 184)
	colChromeMuted         = style.RGB(126, 127, 127) // official #7e7f7f
	colChromeGold          = style.RGB(219, 182, 105) // official #dbb669
	colChromeGoldHover     = style.RGB(235, 202, 132)
	colChromeWhite         = style.RGB(255, 255, 255)
	colChromeBlack         = style.RGB(0, 0, 0)
	colChromeTransparent   = style.RGBA(0, 0, 0, 0)
	colChromeRetryBg       = style.RGB(28, 31, 40)
	colChromeRetryHover    = style.RGB(44, 49, 62)
	colChromeRetryPress    = style.RGB(20, 22, 30)

	svgWebBack   = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M15 6l-6 6 6 6"/></svg>`))
	svgWebFwd    = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M9 6l6 6-6 6"/></svg>`))
	svgWebRef    = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"><path d="M20 11a8 8 0 1 0 2 5.3"/><path d="M20 4v7h-7"/></svg>`))
	svgWebExt    = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"><path d="M14 5h5v5"/><path d="M10 14L19 5"/><path d="M19 13v5a1 1 0 0 1-1 1H6a1 1 0 0 1-1-1V6a1 1 0 0 1 1-1h5"/></svg>`))
	svgWebX      = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><path d="M6 6l12 12"/><path d="M18 6l-12 12"/></svg>`))
	svgWebErr    = ui.MustParseSVG([]byte(`<svg viewBox="0 0 64 64" fill="none" stroke="currentColor" stroke-width="2.4" stroke-linecap="round" stroke-linejoin="round"><circle cx="32" cy="32" r="24"/><path d="M23 23l18 18"/><path d="M41 23L23 41"/></svg>`))
	svgSpinTrack = ui.MustParseSVG([]byte(`<svg viewBox="0 0 48 48" fill="none" stroke="currentColor" stroke-width="3"><circle cx="24" cy="24" r="18.5"/></svg>`))
	svgSpinArcs  = buildSpinnerArcSVGs()
)

// buildSpinnerArcSVGs precomputes 12 rotated spinner arc frames (30° per step,
// matching official WebLoadingWindow.qml) using explicit arc endpoints and
// currentColor so ui.Icon tints them cleanly in warm gold.
func buildSpinnerArcSVGs() [12]*ui.SVG {
	var out [12]*ui.SVG
	const (
		cx, cy = 24.0, 24.0
		r      = 18.5
	)
	for i := range out {
		a0 := (float64(i)*30.0 - 90.0) * math.Pi / 180.0
		a1 := (float64(i)*30.0 + 10.0) * math.Pi / 180.0
		x0, y0 := cx+r*math.Cos(a0), cy+r*math.Sin(a0)
		x1, y1 := cx+r*math.Cos(a1), cy+r*math.Sin(a1)
		raw := fmt.Sprintf(
			`<svg viewBox="0 0 48 48" fill="none" stroke="currentColor" stroke-width="3.2" stroke-linecap="round"><path d="M%.2f %.2f A18.5 18.5 0 0 1 %.2f %.2f"/></svg>`,
			x0, y0, x1, y1,
		)
		out[i] = ui.MustParseSVG([]byte(raw))
	}
	return out
}

type chromeState struct {
	Layout       weboverlay.Layout
	CardX        float32
	CardY        float32
	CardW        float32
	CardH        float32
	PageTitle    string
	CanGoBack    bool
	CanGoForward bool
	ShowLoading  bool
	SpinStep     int
	HasError     bool
}

type chromeFrameKey struct {
	locale     string
	hasCard    bool
	showTopBar bool
	backBtn    bool
	forwardBtn bool
	refreshBtn bool
	browserBtn bool
}

type chromeBodyKey struct {
	hasError     bool
	showLoading  bool
	spinStep     int
	highContrast bool
	reduceMotion bool
}

type chromeActions struct {
	OnBack    func()
	OnForward func()
	OnReload  func()
	OnBrowser func()
	OnClose   func()
}

// chromeShell renders Oddward's native MyGo chrome container mirroring the
// official GameCoverWnd + webpage.qml layout: dimmed full-client backdrop,
// centered card frame, 35 px title bar (Back / Forward / Refresh / centered
// Title / Browser / Close), 900 ms delayed loading ring, and official-style
// load error panel with Retry and warm-gold Close link.
type chromeShell struct {
	actions      chromeActions
	OnInvalidate func()
	stateSig     *ui.Signal[chromeState]
	state        chromeState
}

func newChromeShell(actions chromeActions) *chromeShell {
	s := &chromeShell{actions: actions}
	s.stateSig = ui.NewSignal(s.state)
	return s
}

func (s *chromeShell) SetState(st chromeState) {
	if s.state == st {
		return
	}
	s.state = st
	s.stateSig.Set(st)
	if s.OnInvalidate != nil {
		s.OnInvalidate()
	}
}

func (s *chromeShell) Update(fn func(*chromeState)) {
	next := s.state
	fn(&next)
	if next == s.state {
		return
	}
	s.state = next
	s.stateSig.Set(next)
	if s.OnInvalidate != nil {
		s.OnInvalidate()
	}
}

func (s *chromeShell) View() {
	c := ui.Current()
	ui.Shortcut(0, ui.KeyEscape, func() {
		if s.stateSig.Peek().Layout.AllowEsc && s.actions.OnClose != nil {
			s.actions.OnClose()
		}
	})

	// Root full-client dimmed backdrop (matches GameCoverWnd.qml).
	root := ui.Box().Key("web-backdrop").Style(
		style.Width(style.Fill),
		style.Height(style.Fill),
		style.Background(func() style.Color {
			prefs := c.Preferences()
			if prefs.HighContrast || prefs.ReduceTransparency {
				return colChromeBackdropSolid
			}
			return colChromeBackdrop
		}),
	).OnClick(func() {
		if s.stateSig.Peek().Layout.CanTouchOutside && s.actions.OnClose != nil {
			s.actions.OnClose()
		}
	})

	root.Children(func() {
		ui.DynamicOn(func() chromeFrameKey {
			st := s.stateSig.Get()
			return chromeFrameKey{
				locale:     c.Locale(),
				hasCard:    st.CardW > 0 && st.CardH > 0,
				showTopBar: st.Layout.ShowTopBar,
				backBtn:    st.Layout.BackBtn,
				forwardBtn: st.Layout.ForwardBtn,
				refreshBtn: st.Layout.RefreshBtn,
				browserBtn: st.Layout.BrowserBtn,
			}
		}, func(fk chromeFrameKey) {
			if !fk.hasCard {
				return
			}
			s.renderCard(c, fk)
		})
	})
}

func (s *chromeShell) renderCard(c *ui.Context, fk chromeFrameKey) {
	card := ui.Column().Key("web-card").
		Role(ui.RoleDialog).
		Label(uitext.Localize("网页活动窗口")).
		Style(
			style.Position(style.Absolute),
			style.Radius(chromeCardRadius),
			style.Overflow(style.Clip),
			style.BorderWidth(1),
			style.Shadow(style.BoxShadow{X: 0, Y: 10, Blur: 32, Spread: 0, Color: style.RGBA(0, 0, 0, 0.56)}),
			style.Dynamic(func() style.Attr {
				st := s.stateSig.Get()
				hc := c.Preferences().HighContrast
				border := colChromeCardBorder
				if hc {
					border = colChromeWhite
				}
				bg := colChromeCardBg
				if st.Layout.WebBgColor != "" {
					if r, g, b, a, ok := weboverlay.ParseHexColor(st.Layout.WebBgColor); ok && a == 0xFF {
						bg = style.RGB(r, g, b)
					}
				}
				if hc {
					bg = colChromeBlack
				}
				return style.Of(
					style.Left(st.CardX),
					style.Top(st.CardY),
					style.Width(st.CardW),
					style.Height(st.CardH),
					style.Background(bg),
					style.BorderColor(border),
				)
			}),
		).
		// Swallow clicks inside the card so CanTouchOutside only fires on the backdrop.
		OnClick(func() {})

	card.Children(func() {
		if fk.showTopBar {
			s.renderTitleBar(c, fk)
			ui.Box().Key("web-bar-divider").Style(
				style.Width(style.Fill),
				style.Height(1),
				style.Background(func() style.Color {
					if c.Preferences().HighContrast {
						return colChromeWhite
					}
					return colChromeBarDivider
				}),
			)
		}

		// Content viewport area (WebView2 child HWND sits directly over this rect
		// once contentReady && !HasError).
		ui.Column().Key("web-content").Style(
			style.Width(style.Fill),
			style.Grow(1),
			style.Justify(style.Center),
			style.Align(style.Center),
			style.Background(func() style.Color {
				st := s.stateSig.Get()
				if !st.HasError {
					return colChromeTransparent
				}
				if c.Preferences().HighContrast {
					return colChromeBlack
				}
				return colChromeWhite
			}),
		).Children(func() {
			ui.DynamicOn(func() chromeBodyKey {
				st := s.stateSig.Get()
				prefs := c.Preferences()
				step := 0
				if st.ShowLoading && !prefs.ReduceMotion {
					step = ((st.SpinStep % 12) + 12) % 12
				}
				return chromeBodyKey{
					hasError:     st.HasError,
					showLoading:  st.ShowLoading,
					spinStep:     step,
					highContrast: prefs.HighContrast,
					reduceMotion: prefs.ReduceMotion,
				}
			}, func(bk chromeBodyKey) {
				if bk.hasError {
					s.renderErrorPanel(bk.highContrast)
					return
				}
				if bk.showLoading {
					s.renderLoadingPanel(bk.spinStep)
				}
			})
		})
	})
}

func (s *chromeShell) renderTitleBar(c *ui.Context, fk chromeFrameKey) {
	ui.Row().Key("web-titlebar").Style(
		style.Width(style.Fill),
		style.Height(chromeTitleBarDIP-1),
		style.Align(style.Center),
		style.Background(func() style.Color {
			if c.Preferences().HighContrast {
				return colChromeBlack
			}
			st := s.stateSig.Get()
			if st.Layout.BarBgColor != "" {
				if r, g, b, _, ok := weboverlay.ParseHexColor(st.Layout.BarBgColor); ok {
					return style.RGB(r, g, b)
				}
			}
			return colChromeBarBgDefault
		}),
	).Children(func() {
		// Symmetrical left nav group (official webpage.qml leftMargin: 20, spacing: 10).
		ui.Row().Key("web-nav-left").Style(
			style.Width(chromeSideWidthDIP),
			style.Height(style.Fill),
			style.Padding(0, 0, 0, 12),
			style.Align(style.Center),
			style.Gap(4),
		).Children(func() {
			if fk.backBtn {
				s.navButton("web-back", uitext.Localize("后退"), svgWebBack, func() bool {
					return !s.stateSig.Get().CanGoBack
				}, false, func() {
					if s.actions.OnBack != nil {
						s.actions.OnBack()
					}
				})
			}
			if fk.forwardBtn {
				s.navButton("web-forward", uitext.Localize("前进"), svgWebFwd, func() bool {
					return !s.stateSig.Get().CanGoForward
				}, false, func() {
					if s.actions.OnForward != nil {
						s.actions.OnForward()
					}
				})
			}
			if fk.refreshBtn {
				s.navButton("web-refresh", uitext.Localize("刷新"), svgWebRef, func() bool { return false }, false, func() {
					if s.actions.OnReload != nil {
						s.actions.OnReload()
					}
				})
			}
		})

		// Strictly centered title (hidden when UseHeader is true).
		ui.Row().Key("web-title-wrap").Style(
			style.Grow(1),
			style.Height(style.Fill),
			style.Justify(style.Center),
			style.Align(style.Center),
			style.Padding(0, 8, 0, 8),
			style.Overflow(style.Clip),
		).Children(func() {
			ui.Text(func() string {
				st := s.stateSig.Get()
				if st.Layout.UseHeader {
					return ""
				}
				if t := strings.TrimSpace(st.Layout.Title); t != "" {
					return t
				}
				return strings.TrimSpace(st.PageTitle)
			}).Key("web-title").Style(
				style.Font(uitext.Font()),
				style.FontSize(14),
				style.SingleLine(true),
				style.Ellipsis("…"),
				style.TextColor(func() style.Color {
					if c.Preferences().HighContrast {
						return colChromeWhite
					}
					return colChromeTitle
				}),
			)
		})

		// Symmetrical right actions group (optional open-in-browser + close).
		ui.Row().Key("web-nav-right").Style(
			style.Width(chromeSideWidthDIP),
			style.Height(style.Fill),
			style.Padding(0, 8, 0, 0),
			style.Justify(style.End),
			style.Align(style.Center),
			style.Gap(4),
		).Children(func() {
			if fk.browserBtn {
				s.navButton("web-browser", uitext.Localize("在浏览器中打开"), svgWebExt, func() bool { return false }, false, func() {
					if s.actions.OnBrowser != nil {
						s.actions.OnBrowser()
					}
				})
			}
			s.navButton("web-close", uitext.Localize("关闭"), svgWebX, func() bool { return false }, true, func() {
				if s.actions.OnClose != nil {
					s.actions.OnClose()
				}
			})
		})
	})
}

func (s *chromeShell) navButton(key, label string, icon *ui.SVG, disabled func() bool, isClose bool, onClick func()) {
	hoverBg := colChromeBtnHover
	pressBg := colChromeBtnPress
	if isClose {
		hoverBg = colChromeCloseHover
		pressBg = colChromeClosePress
	}
	b := ui.ButtonBase().Key(key).
		Label(label).
		Disabled(disabled).
		DimDisabled(false).
		Style(
			style.Width(chromeBtnSize),
			style.Height(chromeBtnSize),
			style.Radius(5),
			style.Justify(style.Center),
			style.Align(style.Center),
			style.Background(colChromeTransparent),
			style.Hover(style.Background(hoverBg)),
			style.Pressed(style.Background(pressBg)),
			style.Disabled(style.Opacity(0.30), style.Background(colChromeTransparent)),
			style.FocusVisible(style.BorderWidth(1.5), style.BorderColor(colChromeGold)),
		).
		OnClick(onClick)
	b.Children(func() {
		ui.Icon(icon).Style(
			style.Width(16),
			style.Height(16),
			style.TextColor(func() style.Color {
				if disabled != nil && disabled() {
					return colChromeIconDisabled
				}
				return colChromeIcon
			}),
		)
	})
}

func (s *chromeShell) renderLoadingPanel(spinStep int) {
	ui.Column().Key("web-loading").Style(
		style.Align(style.Center),
		style.Gap(12),
	).Children(func() {
		ui.Box().Style(style.Width(44), style.Height(44)).Children(func() {
			ui.Icon(svgSpinTrack).Style(
				style.Position(style.Absolute),
				style.Left(0),
				style.Top(0),
				style.Width(44),
				style.Height(44),
				style.TextColor(colChromeSpinTrack),
			)
			ui.Icon(svgSpinArcs[spinStep]).Style(
				style.Position(style.Absolute),
				style.Left(0),
				style.Top(0),
				style.Width(44),
				style.Height(44),
				style.TextColor(colChromeGold),
			)
		})
		ui.Text(uitext.Localize("页面加载中…")).Style(
			style.Font(uitext.Font()),
			style.FontSize(13),
			style.TextColor(colChromeTitle),
		)
	})
}

func (s *chromeShell) renderErrorPanel(hc bool) {
	msgColor := colChromeMuted
	retryBg := colChromeRetryBg
	retryHover := colChromeRetryHover
	retryPress := colChromeRetryPress
	retryText := colChromeWhite
	if hc {
		msgColor = colChromeWhite
		retryBg = colChromeWhite
		retryHover = colChromeWhite
		retryPress = colChromeWhite
		retryText = colChromeBlack
	}
	ui.Column().Key("web-error").Style(
		style.Align(style.Center),
		style.Justify(style.Center),
		style.Gap(16),
	).Children(func() {
		ui.Icon(svgWebErr).Style(style.Width(64), style.Height(64), style.TextColor(msgColor))
		ui.Text(uitext.Localize("加载失败~")).Style(
			style.Font(uitext.Font()),
			style.FontSize(18),
			style.TextColor(msgColor),
		)
		ui.ButtonBase().Key("web-retry").
			Label(uitext.Localize("重试")).
			Style(
				style.Margin(4, 0, 0, 0),
				style.Width(124),
				style.Height(36),
				style.Radius(18),
				style.Justify(style.Center),
				style.Align(style.Center),
				style.Background(retryBg),
				style.Hover(style.Background(retryHover)),
				style.Pressed(style.Background(retryPress)),
				style.FocusVisible(style.BorderWidth(1.5), style.BorderColor(colChromeGold)),
			).
			OnClick(func() {
				if s.actions.OnReload != nil {
					s.actions.OnReload()
				}
			}).
			Children(func() {
				ui.Text(uitext.Localize("重试")).Style(
					style.Font(uitext.Font()),
					style.FontSize(14),
					style.FontWeight(500),
					style.TextColor(retryText),
				)
			})
		ui.ButtonBase().Key("web-err-close").
			Label(uitext.Localize("关闭页面")).
			Style(
				style.Padding(4, 12, 4, 12),
				style.Radius(6),
				style.Background(colChromeTransparent),
				style.Hover(style.Background(style.RGBA(219, 182, 105, 0.10))),
				style.FocusVisible(style.BorderWidth(1.5), style.BorderColor(colChromeGold)),
			).
			OnClick(func() {
				if s.actions.OnClose != nil {
					s.actions.OnClose()
				}
			}).
			Children(func() {
				ui.Column().Style(style.Align(style.Center), style.Gap(2)).Children(func() {
					ui.Text(uitext.Localize("关闭页面")).Style(
						style.Font(uitext.Font()),
						style.FontSize(18),
						style.TextColor(colChromeGold),
					)
					ui.Box().Style(
						style.Width(72),
						style.Height(1.5),
						style.Background(colChromeGoldHover),
					)
				})
			})
	})
}

func pxToDIP(px int32, dpi uint32) float32 {
	if dpi == 0 {
		dpi = 96
	}
	return float32(float64(px) * 96.0 / float64(dpi))
}

func dipToPx(dip float32, dpi uint32) int32 {
	if dpi == 0 {
		dpi = 96
	}
	return int32(math.Round(float64(dip) * float64(dpi) / 96.0))
}

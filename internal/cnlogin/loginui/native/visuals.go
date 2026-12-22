// SPDX-License-Identifier: GPL-3.0-or-later

package native

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/nerv-base/Oddward/internal/branding"
)

// Design dimensions and color tokens for Oddward's login card and welcome
// banner rendered with pure MyGo Native UI vectors and system fonts.
const (
	cardWidth       float32 = 420
	cardHeight      float32 = 520
	cardRadius      float32 = 18
	bezelWidth      float32 = 6
	frameRadius     float32 = 12
	headerHeight    float32 = 64
	headerSideWidth float32 = 104
	fieldWidth      float32 = 344
	fieldHeight     float32 = 52
	tabBarHeight    float32 = 32
	primaryHeight   float32 = 52
	secondaryHeight float32 = 44
	rememberHeight  float32 = 26
	footerHeight    float32 = 144
	footerInset     float32 = 18
	iconBtnSize     float32 = 44
	accountsMaxH    float32 = 164
	statusMaxH      float32 = 76
	bannerTopInset  float32 = 48
	bannerSideInset float32 = 24

	// Banner timing contract (docs/architecture.md & §7):
	// 220ms cubic-out fade in, 2400ms hold, 380ms cubic-in fade out.
	BannerFadeIn  = 220 * time.Millisecond
	BannerHold    = 2400 * time.Millisecond
	BannerFadeOut = 380 * time.Millisecond
	BannerTotal   = BannerFadeIn + BannerHold + BannerFadeOut

	wordmarkFont = "Bahnschrift"
)

var (
	colHeader        = s.Hex("#101A26")
	colBody          = s.Hex("#1B2431")
	colStatus        = s.Hex("#101721")
	colInputBg       = s.Hex("#111924")
	colInputBorder   = s.Hex("#394A5B")
	colInputFocus    = s.Hex("#78E8C5")
	colText          = s.Hex("#F0EFE5")
	colMutedText     = s.Hex("#AFBDCB")
	colBezelTop      = s.Hex("#344D52")
	colBezelBottom   = s.Hex("#18212E")
	colBezelBorder   = s.RGBA(0x7A, 0x7B, 0x80, 0.40)
	colBannerBezel   = s.Hex("#1B2431")
	colSeam          = s.Hex("#2D424B")
	colWhite         = s.Hex("#FFFFFF")
	colBlack         = s.Hex("#000000")
	colTransparent   = s.RGBA(0, 0, 0, 0)
	colPrimaryRingBg = s.Hex("#1B2431")
	colPrimaryRingBd = s.Hex("#1B2431")
	colPrimaryTop    = s.Hex("#84EECD")
	colPrimaryBot    = s.Hex("#6AD9BC")
	colPrimaryBorder = s.Hex("#78E8C5")
	colPrimaryText   = s.Hex("#101923")
	colPrimaryPress  = s.Hex("#5EC6A9")
	colPrimaryDisBg  = s.Hex("#324F50")
	colPrimaryDisTxt = s.Hex("#B6C8CA")
	colSecondBg      = s.Hex("#2A3746")
	colSecondHover   = s.Hex("#36485A")
	colSecondPress   = s.Hex("#202D3D")
	colSecondText    = s.Hex("#DCE5E8")
	colLinkText      = s.Hex("#78E8C5")
	colLinkHoverBg   = s.RGBA(255, 255, 255, 0.10)
	colLinkDisText   = s.Hex("#A3AEBF")
	colGhostHover    = s.RGBA(255, 255, 255, 0.12)
	colGhostPress    = s.RGBA(255, 255, 255, 0.20)
	colGhostFocus    = s.RGBA(255, 255, 255, 0.80)
	colCheckRing     = s.Hex("#91A3BA")
	colCheckLabel    = s.Hex("#D3DDE3")
	colAccBg         = s.Hex("#28574F")
	colAccHover      = s.Hex("#34495B")
	colAccSelText    = s.Hex("#F0EFE5")
	colAccAvatarBg   = s.Hex("#172230")
	colTagBorder     = s.RGBA(255, 255, 255, 0.50)
	colTagText       = s.RGBA(255, 255, 255, 0.80)
	colScrollbar     = s.Hex("#708A9B")
	colSelection     = s.Hex("#376860")
	colTabTrackBg    = s.Hex("#111924")
	colTabActiveBg   = s.Hex("#2B494A")
	colTabActiveText = s.Hex("#78E8C5")
	colTabIdleText   = s.Hex("#D2DBE6")
)

var (
	svgBrandMark = ui.MustParseSVG(branding.SymbolSVG)
	svgClose     = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><path fill="#FFFFFF" d="M1,1 L12,8.6 L23,1 L15.4,12 L23,23 L12,15.4 L1,23 L8.6,12 Z"/></svg>`))
	svgBack      = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><path fill="none" stroke="#FFFFFF" stroke-width="3.6" stroke-linecap="round" stroke-linejoin="round" d="M15,3 L6,12 L15,21"/></svg>`))
	svgHelp      = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><circle cx="12" cy="12" r="10" fill="none" stroke="#FFFFFF" stroke-width="2"/><path fill="none" stroke="#FFFFFF" stroke-width="2.1" stroke-linecap="round" d="M9.4,9.3 C9.7,7.7 10.9,6.8 12.2,6.8 C13.8,6.8 14.9,7.8 14.9,9.2 C14.9,10.5 13.9,11.2 12.9,11.9 C12.2,12.4 12,12.9 12,14"/><circle cx="12" cy="17.2" r="1.2" fill="#FFFFFF"/></svg>`))
	svgUser      = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><path fill="#FFFFFF" d="M12,12 A4.6,4.6 0 1 0 12,2.8 A4.6,4.6 0 1 0 12,12 Z M3.5,22 C3.5,17.2 7.3,14.2 12,14.2 C16.7,14.2 20.5,17.2 20.5,22 Z"/></svg>`))
	svgCheck     = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 18 18"><path fill="none" stroke="#FFFFFF" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" d="M4.5,9.2 L7.6,12.2 L13.5,6.2"/></svg>`))
	svgEyeOpen   = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><path fill="none" stroke="#3A3B3F" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" d="M2,12 C4.8,7.4 8.2,5.5 12,5.5 C15.8,5.5 19.2,7.4 22,12 C19.2,16.6 15.8,18.5 12,18.5 C8.2,18.5 4.8,16.6 2,12 Z"/><circle cx="12" cy="12" r="3" fill="none" stroke="#3A3B3F" stroke-width="2"/></svg>`))
	svgEyeClosed = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><path fill="none" stroke="#3A3B3F" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" d="M3,3 L21,21 M10.6,6.1 C11.1,5.9 11.5,5.8 12,5.8 C15.8,5.8 19.2,7.6 22,12 C20.9,13.8 19.6,15.3 18.1,16.4 M14.8,17.9 C13.9,18.3 13,18.5 12,18.5 C8.2,18.5 4.8,16.6 2,12 C3.3,9.9 4.9,8.3 6.7,7.2"/></svg>`))
)

// OverlayMaskColor returns the backdrop mask color behind the login card.
// High contrast or disabled Windows transparency falls back to opaque black.
func OverlayMaskColor(highContrast, transparencyEnabled bool) s.Color {
	if highContrast || !transparencyEnabled {
		return s.RGB(0, 0, 0)
	}
	return s.Hex("#000000A6")
}

// BannerColors returns the pill background, border and monochrome foreground
// for the welcome banner, respecting high contrast and reduced transparency.
func BannerColors(highContrast, transparencyEnabled bool) (bg, border, fg s.Color) {
	if highContrast {
		return colBlack, colWhite, colWhite
	}
	if !transparencyEnabled {
		return colBody, colBannerBezel, colText
	}
	return s.Hex("#1B2431EB"), colBannerBezel, colText
}

// OverlayCardScale computes the uniform zoom factor that fits the 420×520 card
// inside 90% of the client width and 80% of the client height.
func OverlayCardScale(clientW, clientH float32) float32 {
	if clientW <= 0 || clientH <= 0 {
		return 1
	}
	sx := (clientW * 0.9) / cardWidth
	sy := (clientH * 0.8) / cardHeight
	scale := sx
	if sy < scale {
		scale = sy
	}
	if scale < 0.25 {
		return 0.25
	}
	if scale > 5 {
		return 5
	}
	return scale
}

// BannerOpacity evaluates the welcome banner's opacity curve at elapsed time
// since first shown. Under reduceMotion, fade-in and fade-out are skipped and
// only the 2.4 s hold remains.
func BannerOpacity(elapsed time.Duration, reduceMotion bool) (alpha float32, done bool) {
	if elapsed < 0 {
		elapsed = 0
	}
	if reduceMotion {
		if elapsed >= BannerHold {
			return 0, true
		}
		return 1, false
	}
	switch {
	case elapsed < BannerFadeIn:
		t := float64(elapsed) / float64(BannerFadeIn)
		u := 1 - t
		return float32(1 - u*u*u), false
	case elapsed < BannerFadeIn+BannerHold:
		return 1, false
	case elapsed < BannerTotal:
		t := float64(elapsed-(BannerFadeIn+BannerHold)) / float64(BannerFadeOut)
		return float32(1 - t*t*t), false
	default:
		return 0, true
	}
}

// SPDX-License-Identifier: GPL-3.0-or-later

package launcher

import (
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/nerv-base/Oddward/internal/launcher/state"
)

const (
	pageEnterDuration     = 240 * time.Millisecond
	pageExitDuration      = 160 * time.Millisecond
	backdropEnterDuration = 220 * time.Millisecond
	backdropExitDuration  = 160 * time.Millisecond
	overlayEnterDuration  = 220 * time.Millisecond
	overlayExitDuration   = 150 * time.Millisecond
	sectionEnterDuration  = 190 * time.Millisecond
	sectionExitDuration   = 120 * time.Millisecond
	popupEnterDuration    = 170 * time.Millisecond
	popupExitDuration     = 120 * time.Millisecond
)

var (
	// pageEaseOut gives page and sheet entrances a swift initial response with
	// a calm, zero-overshoot deceleration into rest.
	pageEaseOut = ui.CubicBezier(0.22, 1, 0.36, 1)

	// subpageBackdropTint unifies the atmospheric frosted veil across secondary
	// pages so switching sub-pages never darkens during overlap or thrashes the
	// offscreen blur cache.
	subpageBackdropTint = style.RGBA(8, 11, 20, .55)
)

type settingsTabBarMatch struct{}

func pageKey(p state.Page) string {
	switch p {
	case state.Home:
		return "page-home"
	case state.WishAnalysis:
		return "page-wish"
	case state.CheckIn:
		return "page-checkin"
	case state.GameData:
		return "page-gamedata"
	case state.Gallery:
		return "page-gallery"
	case state.LauncherSettings:
		return "page-settings"
	default:
		return "page-unknown"
	}
}

// pageTransitionDir returns +1 when moving right along the top sky nav, -1 when
// moving left, and 0 for depth transitions into or out of LauncherSettings.
func pageTransitionDir(prev, next state.Page) int8 {
	if prev == next || prev == state.LauncherSettings || next == state.LauncherSettings {
		return 0
	}
	if next > prev {
		return 1
	}
	return -1
}

// settingsSectionDir returns +1 when moving downward in the settings tab list
// and -1 when moving upward.
func settingsSectionDir(prev, next state.LauncherSettingsSection) int8 {
	if next > prev {
		return 1
	}
	if next < prev {
		return -1
	}
	return 0
}

func pageEnterAttr(dir int8) style.Attr {
	if dir == 0 {
		return style.Of(style.Y(pageDepthDistance), style.Opacity(0))
	}
	return style.Of(style.X(float32(dir)*pageSlideDistance), style.Opacity(0))
}

func pageExitAttr(dir int8) style.Attr {
	if dir == 0 {
		return style.Of(style.Y(pageDepthDistance*0.5), style.Opacity(0))
	}
	return style.Of(style.X(float32(-dir)*pageExitDistance), style.Opacity(0))
}

func (s *Shell) pageTransitionAttrs(dir int8) []style.Attr {
	if !s.motion() {
		return nil
	}
	return []style.Attr{
		style.Enter(pageEnterAttr(dir)),
		style.Exit(pageExitAttr(dir)),
		ui.Animate(&ui.Transition{
			Pose:         true,
			Opacity:      true,
			Animation:    ui.Animation{Duration: pageEnterDuration, Ease: pageEaseOut},
			ExitDuration: pageExitDuration,
			ExitEase:     ui.EaseOut,
		}),
	}
}

func (s *Shell) sectionTransitionAttrs(dir int8) []style.Attr {
	if !s.motion() {
		return nil
	}
	if dir == 0 {
		dir = 1
	}
	return []style.Attr{
		style.Enter(style.Y(float32(dir)*settingsSectionEnterY), style.Opacity(0)),
		style.Exit(style.Opacity(0)),
		ui.Animate(&ui.Transition{
			Pose:         true,
			Opacity:      true,
			Animation:    ui.Animation{Duration: sectionEnterDuration, Ease: pageEaseOut},
			ExitDuration: sectionExitDuration,
			ExitEase:     ui.EaseOut,
		}),
	}
}

func (s *Shell) fadeTransitionAttrs(enter, exit time.Duration) []style.Attr {
	if !s.motion() {
		return nil
	}
	return []style.Attr{
		style.Enter(style.Opacity(0)),
		style.Exit(style.Opacity(0)),
		ui.Animate(&ui.Transition{
			Opacity:      true,
			Animation:    ui.Animation{Duration: enter, Ease: pageEaseOut},
			ExitDuration: exit,
			ExitEase:     ui.EaseOut,
		}),
	}
}

func (s *Shell) popupTransitionAttrs() []style.Attr {
	if !s.motion() {
		return nil
	}
	return []style.Attr{
		style.Enter(style.Y(popupEnterDistance), style.Opacity(0)),
		style.Exit(style.Y(popupExitDistance), style.Opacity(0)),
		ui.Animate(&ui.Transition{
			Pose:         true,
			Opacity:      true,
			Animation:    ui.Animation{Duration: popupEnterDuration, Ease: pageEaseOut},
			ExitDuration: popupExitDuration,
			ExitEase:     ui.EaseOut,
		}),
	}
}

func (s *Shell) overlayBackdropMotionAttrs(opaque bool) []style.Attr {
	if !s.motion() || opaque {
		return nil
	}
	return s.fadeTransitionAttrs(overlayEnterDuration, overlayExitDuration)
}

func (s *Shell) overlayPanelMotionAttrs(enterPose, exitPose style.Attr) []style.Attr {
	if !s.motion() {
		return nil
	}
	return []style.Attr{
		style.Enter(enterPose, style.Opacity(0)),
		style.Exit(exitPose, style.Opacity(0)),
		ui.Animate(&ui.Transition{
			Pose:         true,
			Opacity:      true,
			Animation:    ui.Animation{Duration: overlayEnterDuration, Ease: pageEaseOut},
			ExitDuration: overlayExitDuration,
			ExitEase:     ui.EaseOut,
		}),
	}
}

// subpageBackdropMount maintains one persistent frosted veil & orbital aura
// beneath all secondary pages. Leaving Home fades the veil in once; moving
// between secondary pages keeps it rock-solid with zero cache thrashing or
// alpha darkening dip; returning to Home fades it back out to full-bleed art.
func (s *Shell) subpageBackdropMount() {
	c := ui.Current()
	sig := s.ensureSignals()
	ui.Show(func() bool {
		return sig.page.Get() != state.Home
	}, func() {
		wrap := canvas("subpage-backdrop").PassThrough(true).Style(
			style.Dynamic(func() style.Attr {
				_ = sig.stage.Get()
				prefs := c.Preferences()
				if prefs.HighContrast || prefs.ReduceTransparency || !s.motion() {
					return style.Attr{}
				}
				return style.Of(s.fadeTransitionAttrs(backdropEnterDuration, backdropExitDuration)...)
			}),
		)
		wrap.Children(func() {
			ui.Dynamic(func() {
				_ = sig.stage.Get()
				_ = sig.tone.Get()
				_ = c.Preferences()
				surface := s.pageSurface("feature-surface", subpageBackdropTint)
				surface.PassThrough(true).Children(func() {
					s.pageAura()
				})
			})
		})
	})
}

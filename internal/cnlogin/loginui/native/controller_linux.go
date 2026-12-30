// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package native

import (
	"errors"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/nerv-base/Oddward/internal/branding"
	"github.com/nerv-base/Oddward/internal/cnlogin/loginui"
	"github.com/nerv-base/Oddward/internal/cnlogin/loginui/state"
	"github.com/nerv-base/Oddward/internal/uitext"
)

var errWindowCreate = errors.New("loginui/native: failed to create native window")

// controller manages the standalone Linux MyGo window and welcome banner
// animation. Every state mutation runs on the MyGo main (UI) thread.
type controller struct {
	emit   func(loginui.Event) bool
	onStop func(int)

	shell *ViewShell
	win   *mygo.Window

	closeRequested bool
	bannerMode     bool
	bannerStarted  bool
	bannerStop     chan struct{}
	bannerDone     chan struct{}

	stopped  bool
	exitCode int
	stopOnce sync.Once
}

func newController(emit func(loginui.Event) bool, onStop func(int)) *controller {
	c := &controller{emit: emit, onStop: onStop}
	c.shell = NewViewShell(c.handleEffect)
	c.shell.OnInvalidate = func() {
		if c.win != nil {
			c.win.Invalidate()
		}
	}
	return c
}

func (c *controller) handleEffect(fx state.Effect) {
	if c.stopped {
		return
	}
	switch fx.Kind {
	case state.EffectEmitEvent:
		if !c.emit(fx.Event) {
			c.Stop(1)
		}
	case state.EffectRequestClose:
		c.requestUserClose()
	case state.EffectEnterBanner:
		c.enterBannerMode()
	}
}

func (c *controller) requestUserClose() {
	if c.stopped {
		return
	}
	c.closeRequested = true
	if c.win != nil {
		c.win.Close()
		return
	}
	if !c.bannerMode {
		_ = c.emit(loginui.Event{Kind: "cancel"})
	}
	c.Stop(0)
}

func (c *controller) enterBannerMode() {
	if c.bannerMode {
		if c.win != nil {
			c.win.Invalidate()
		}
		return
	}
	c.bannerMode = true
	if c.win != nil {
		c.win.SetIgnoreMouseEvents(true)
		if !c.shell.BannerAlphaSet {
			c.shell.SetBannerAlpha(0)
		}
	}
}

// Apply processes one validated loginui.Model frame on the UI thread. The game
// process identity fields are Windows-only and intentionally ignored here.
func (c *controller) Apply(m loginui.Model) {
	if c.stopped {
		return
	}
	c.shell.ApplyModel(m)
	if c.win == nil {
		if err := c.createWindow(); err != nil {
			c.Stop(1)
			return
		}
	}
	if c.win != nil {
		c.win.Invalidate()
		if !c.win.IsVisible() {
			if c.bannerMode {
				c.win.ShowInactive()
				c.beginBannerAnimation()
			} else {
				c.win.Show()
			}
		}
	}
}

func (c *controller) createWindow() error {
	w := mygo.NewWindow(mygo.WindowOptions{
		Title:             uitext.Localize("Oddward 国服登录"),
		Width:             int(cardWidth),
		Height:            int(cardHeight),
		Frameless:         true,
		Transparent:       true,
		DisableResize:     true,
		DisableMaximize:   true,
		DisableMinimize:   true,
		DisableFullScreen: true,
		DisableShadow:     true,
		SkipTaskbar:       c.bannerMode,
		IgnoreMouseEvents: c.bannerMode,
		Hidden:            true,
		Content:           ui.View(c.shell.View),
	})
	if w == nil {
		return errWindowCreate
	}
	c.win = w
	c.closeRequested = false
	_ = w.SetIcon(branding.IconPNG)
	w.OnClose(func(_ *mygo.CloseEvent) {
		c.closeRequested = true
	})
	w.OnClosed(func() {
		c.onWindowClosed(w)
	})
	return nil
}

func (c *controller) onWindowClosed(w *mygo.Window) {
	if c.stopped || c.win != w {
		return
	}
	c.win = nil
	if c.closeRequested {
		if c.bannerMode {
			c.Stop(0)
			return
		}
		_ = c.emit(loginui.Event{Kind: "cancel"})
		c.Stop(0)
		return
	}
	c.Stop(0)
}

func (c *controller) beginBannerAnimation() {
	if c.bannerStarted || c.stopped {
		return
	}
	c.bannerStarted = true
	c.bannerStop = make(chan struct{})
	c.bannerDone = make(chan struct{})
	stopCh := c.bannerStop
	doneCh := c.bannerDone

	start := time.Now()
	c.shell.SetBannerAlpha(0)
	if c.win != nil {
		c.win.Invalidate()
	}
	go func() {
		defer close(doneCh)
		animatePhase := func(end time.Duration) bool {
			ticker := time.NewTicker(16 * time.Millisecond)
			defer ticker.Stop()
			for {
				select {
				case <-stopCh:
					return false
				case <-ticker.C:
					elapsed := time.Since(start)
					alpha, done := BannerOpacity(elapsed, false)
					mygo.RunOnMain(func() {
						if c.stopped {
							return
						}
						c.shell.SetBannerAlpha(alpha)
						if c.win != nil {
							c.win.Invalidate()
						}
					})
					if done || elapsed >= end {
						return true
					}
				}
			}
		}
		if !animatePhase(BannerFadeIn) {
			return
		}
		mygo.RunOnMain(func() {
			if c.stopped {
				return
			}
			c.shell.SetBannerAlpha(1)
			if c.win != nil {
				c.win.Invalidate()
			}
		})
		holdWait := time.Until(start.Add(BannerFadeIn + BannerHold))
		if holdWait > 0 {
			timer := time.NewTimer(holdWait)
			select {
			case <-stopCh:
				timer.Stop()
				return
			case <-timer.C:
			}
		}
		if !animatePhase(BannerTotal) {
			return
		}
		mygo.RunOnMain(c.dismissBanner)
	}()
}

func (c *controller) dismissBanner() {
	if c.stopped {
		return
	}
	c.closeRequested = true
	if c.win != nil {
		c.win.Close()
		return
	}
	c.Stop(0)
}

// Stop releases the native window and timer idempotently on the UI thread,
// then signals exit with code.
func (c *controller) Stop(code int) {
	c.stopOnce.Do(func() {
		c.stopped = true
		c.exitCode = code
		if c.bannerStop != nil {
			close(c.bannerStop)
		}
		if c.win != nil {
			w := c.win
			c.win = nil
			w.Close()
		}
		if c.onStop != nil {
			c.onStop(code)
		}
	})
}

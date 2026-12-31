// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows || linux

package main

import "sync"

// launcherActivationWindow is the part of *mygo.Window used to bring the main
// launcher window back after another launch was handed over by
// RequestSingleInstanceLock.
type launcherActivationWindow interface {
	Restore()
	Show()
	Focus()
	IsDestroyed() bool
}

// launcherActivationController serializes second-instance activations with the
// creation and destruction of the main window. A request that arrives before
// the window exists is kept pending and runs as soon as the window attaches.
type launcherActivationController struct {
	mu       sync.Mutex
	window   launcherActivationWindow
	operated func()
	pending  bool
}

func newLauncherActivationController() *launcherActivationController {
	return &launcherActivationController{}
}

// Attach records the main window and the callback clearing its hidden-to-tray
// state. If a second instance arrived earlier, the window is activated now.
func (c *launcherActivationController) Attach(w launcherActivationWindow, operated func()) {
	c.mu.Lock()
	if w == nil || w.IsDestroyed() {
		c.window = nil
		c.operated = nil
		c.mu.Unlock()
		return
	}
	c.window = w
	c.operated = operated
	activate := c.pending
	c.pending = false
	c.mu.Unlock()
	if activate {
		activateLauncherWindow(w, operated)
	}
}

// Detach forgets the window once it has closed, so a later activation cannot
// touch a destroyed window. Passing a different window leaves the current one
// untouched.
func (c *launcherActivationController) Detach(w launcherActivationWindow) {
	if w == nil {
		return
	}
	c.mu.Lock()
	if c.window == w {
		c.window = nil
		c.operated = nil
	}
	c.mu.Unlock()
}

// Activate restores, shows and focuses the main window. Before the window is
// attached the request stays pending for Attach to complete.
func (c *launcherActivationController) Activate() {
	c.mu.Lock()
	w := c.window
	operated := c.operated
	if w == nil || w.IsDestroyed() {
		c.window = nil
		c.operated = nil
		c.pending = true
		c.mu.Unlock()
		return
	}
	c.pending = false
	c.mu.Unlock()
	activateLauncherWindow(w, operated)
}

func activateLauncherWindow(w launcherActivationWindow, operated func()) {
	if w == nil || w.IsDestroyed() {
		return
	}
	if operated != nil {
		operated()
	}
	// MyGo Restore only unminimizes, Show maps and focuses, Focus takes focus
	// after mapping. Wayland activation tokens are applied by OnSecondInstance
	// around this callback.
	w.Restore()
	w.Show()
	w.Focus()
}

// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

// Package desktopactivation requests XDG activation tokens from the focused
// Oddward window on Wayland and builds helper environments that carry one.
package desktopactivation

import (
	"os"
	"strings"
	"sync"
)

const (
	activationTokenVariable = "XDG_ACTIVATION_TOKEN"
	startupIDVariable       = "DESKTOP_STARTUP_ID"
	maxTokenBytes           = 4096
)

// ChildEnv returns a copy of base with stale activation variables removed.
// A valid token is exposed to the child as XDG_ACTIVATION_TOKEN, which GTK
// consumes and clears before its first window is presented.
func ChildEnv(base []string, token string) []string {
	out := make([]string, 0, len(base)+1)
	for _, entry := range base {
		key, _, _ := strings.Cut(entry, "=")
		if key == activationTokenVariable || key == startupIDVariable {
			continue
		}
		out = append(out, entry)
	}
	if token = normalizeToken(token); token != "" {
		out = append(out, activationTokenVariable+"="+token)
	}
	return out
}

func normalizeToken(token string) string {
	if token == "" || len(token) > maxTokenBytes || strings.ContainsAny(token, "\x00\r\n") {
		return ""
	}
	return token
}

// Env returns the current environment with a fresh activation token when one
// can be acquired from a focused Oddward window.
func Env() []string { return ChildEnv(os.Environ(), Token()) }

// Grant reserves one activation token for an upcoming helper window that may
// be created after the launcher has lost focus, for example while a fullscreen
// game starts. Tokens are single-use and never shared between launches.
type Grant struct {
	mu       sync.Mutex
	reserved string
	acquire  func() string
	baseEnv  func() []string
}

// NewGrant creates an empty activation grant backed by the launcher window.
func NewGrant() *Grant {
	return &Grant{acquire: Token, baseEnv: os.Environ}
}

func (g *Grant) acquireToken() string {
	acquire := g.acquire
	if acquire == nil {
		acquire = Token
	}
	return normalizeToken(acquire())
}

func (g *Grant) base() []string {
	if g.baseEnv != nil {
		return g.baseEnv()
	}
	return os.Environ()
}

// Reserve replaces any previous reservation with a token acquired now. It is
// called while the launcher still has keyboard focus, before a game can take
// focus and enter fullscreen.
func (g *Grant) Reserve() {
	token := g.acquireToken()
	g.mu.Lock()
	g.reserved = token
	g.mu.Unlock()
}

// Env prefers a fresh token while Oddward has focus. When no window of the
// app is focused, it consumes the token reserved by Reserve instead. Without
// either, the child receives a clean environment and the compositor decides
// whether to focus the new window.
func (g *Grant) Env() []string {
	token := g.acquireToken()
	g.mu.Lock()
	if token != "" {
		g.reserved = ""
	} else {
		token = g.reserved
		g.reserved = ""
	}
	g.mu.Unlock()
	return ChildEnv(g.base(), token)
}

// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package system

import (
	"context"
	"errors"
	"time"

	"github.com/nerv-base/Oddward/internal/cnlogin/accounts"
	"github.com/nerv-base/Oddward/internal/tajiduo"
)

const (
	DefaultKeepaliveInterval     = 12 * time.Hour
	DefaultKeepalivePollInterval = 1 * time.Minute
	DefaultKeepaliveWakeJump     = 2 * time.Minute
	DefaultKeepaliveWakeSettle   = 15 * time.Second
	DefaultKeepaliveBackoffMin   = 1 * time.Minute
	DefaultKeepaliveBackoffMax   = 1 * time.Hour
)

// KeepaliveConfig governs the optional low-frequency background session refresh.
// Production uses conservative defaults; tests inject controllable Now and After.
type KeepaliveConfig struct {
	Interval     time.Duration
	PollInterval time.Duration
	WakeJump     time.Duration
	WakeSettle   time.Duration
	BackoffMin   time.Duration
	BackoffMax   time.Duration
	Now          func() time.Time
	After        func(time.Duration) <-chan time.Time
}

func DefaultKeepaliveConfig() KeepaliveConfig {
	return KeepaliveConfig{
		Interval:     DefaultKeepaliveInterval,
		PollInterval: DefaultKeepalivePollInterval,
		WakeJump:     DefaultKeepaliveWakeJump,
		WakeSettle:   DefaultKeepaliveWakeSettle,
		BackoffMin:   DefaultKeepaliveBackoffMin,
		BackoffMax:   DefaultKeepaliveBackoffMax,
		Now:          time.Now,
	}
}

func normalizeKeepaliveConfig(cfg KeepaliveConfig) KeepaliveConfig {
	if cfg.Interval <= 0 {
		cfg.Interval = DefaultKeepaliveInterval
	}
	if cfg.PollInterval <= 0 {
		cfg.PollInterval = DefaultKeepalivePollInterval
	}
	if cfg.BackoffMin <= 0 {
		cfg.BackoffMin = DefaultKeepaliveBackoffMin
	}
	if cfg.BackoffMax < cfg.BackoffMin {
		cfg.BackoffMax = max(DefaultKeepaliveBackoffMax, cfg.BackoffMin)
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	return cfg
}

// SetKeepaliveConfig replaces the keepalive scheduling parameters (used by tests).
func (b *TajiduoBackend) SetKeepaliveConfig(cfg KeepaliveConfig) {
	b.mu.Lock()
	b.keepaliveCfg = normalizeKeepaliveConfig(cfg)
	b.mu.Unlock()
	b.reconcileKeepalive()
}

// StartKeepalive activates background keepalive reconciliation for the launcher
// lifetime. No keepalive goroutine runs unless the active linked account opted in.
func (b *TajiduoBackend) StartKeepalive() {
	b.mu.Lock()
	b.keepaliveStarted = true
	b.mu.Unlock()
	b.reconcileKeepalive()
}

// SetOnStateChange registers a passive notification callback invoked when
// background keepalive stops due to terminal authentication/challenge failure.
func (b *TajiduoBackend) SetOnStateChange(fn func()) {
	b.mu.Lock()
	b.onStateChange = fn
	b.mu.Unlock()
}

func (b *TajiduoBackend) notifyStateChange() {
	b.mu.Lock()
	fn := b.onStateChange
	b.mu.Unlock()
	if fn != nil {
		fn()
	}
}

func (b *TajiduoBackend) keepaliveConfig() KeepaliveConfig {
	b.mu.Lock()
	cfg := b.keepaliveCfg
	b.mu.Unlock()
	return normalizeKeepaliveConfig(cfg)
}

func (b *TajiduoBackend) stopKeepaliveLocked() {
	if b.keepaliveCancel != nil {
		b.keepaliveCancel()
		b.keepaliveCancel = nil
	}
	b.keepaliveID = ""
}

// reconcileKeepalive ensures at most one keepalive goroutine runs, and only for
// the currently selected account when it is linked, healthy, and explicitly opted in.
// Must be called without holding b.mu.
func (b *TajiduoBackend) reconcileKeepalive() {
	b.mu.Lock()
	started := b.keepaliveStarted
	closed := b.ctx.Err() != nil
	hasDeps := b.accounts != nil && b.client != nil
	if !started || closed || !hasDeps {
		b.stopKeepaliveLocked()
		b.mu.Unlock()
		return
	}
	b.mu.Unlock()

	wantID := ""
	if id, err := b.accounts.Last(); err == nil && id != "" {
		if b.keepaliveEnabled(b.ctx, id) {
			if _, exists, err := b.accounts.TajiduoUpdatedAt(id); err == nil && exists {
				wantID = id
			}
		}
	}

	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.keepaliveStarted || b.ctx.Err() != nil {
		b.stopKeepaliveLocked()
		return
	}
	if wantID != "" {
		if link := b.sessions[wantID]; link != nil && link.committed && link.session.NeedsRelink() {
			wantID = ""
		}
	}
	if b.keepaliveID == wantID && (wantID == "" || b.keepaliveCancel != nil) {
		return
	}
	b.stopKeepaliveLocked()
	if wantID == "" {
		return
	}
	kCtx, kCancel := context.WithCancel(b.ctx)
	b.keepaliveID = wantID
	b.keepaliveCancel = kCancel
	b.keepaliveGen++
	gen := b.keepaliveGen
	b.keepaliveWG.Add(1)
	go b.runKeepalive(kCtx, wantID, gen)
}

func keepaliveWait(ctx context.Context, cfg KeepaliveConfig, d time.Duration) bool {
	if d <= 0 {
		return ctx.Err() == nil
	}
	if cfg.After != nil {
		select {
		case <-ctx.Done():
			return false
		case <-cfg.After(d):
			return ctx.Err() == nil
		}
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return ctx.Err() == nil
	}
}

func nextKeepaliveBackoff(current time.Duration, cfg KeepaliveConfig) time.Duration {
	if current <= 0 {
		return cfg.BackoffMin
	}
	next := current * 2
	if next > cfg.BackoffMax || next <= 0 {
		return cfg.BackoffMax
	}
	return next
}

func (b *TajiduoBackend) runKeepalive(ctx context.Context, id string, gen uint64) {
	defer b.keepaliveWG.Done()
	defer func() {
		b.mu.Lock()
		if b.keepaliveGen == gen {
			b.stopKeepaliveLocked()
		}
		b.mu.Unlock()
	}()

	cfg := b.keepaliveConfig()
	lastWall := cfg.Now().UnixNano()
	var (
		backoff       time.Duration
		nextAttemptAt time.Time
		lastSuccessAt time.Time
	)

	for {
		if ctx.Err() != nil {
			return
		}
		if err := b.current(ctx, id); err != nil || !b.keepaliveEnabled(ctx, id) {
			return
		}
		updatedAt, exists, err := b.accounts.TajiduoUpdatedAt(id)
		if err != nil || !exists {
			return
		}
		anchor := updatedAt
		if lastSuccessAt.After(anchor) {
			anchor = lastSuccessAt
		}
		now := cfg.Now()
		dueAt := anchor.Add(cfg.Interval)
		if backoff > 0 && nextAttemptAt.After(dueAt) {
			dueAt = nextAttemptAt
		}
		if now.Before(dueAt) {
			wait := dueAt.Sub(now)
			if cfg.PollInterval > 0 && wait > cfg.PollInterval {
				wait = cfg.PollInterval
			}
			if !keepaliveWait(ctx, cfg, wait) {
				return
			}
			curWall := cfg.Now().UnixNano()
			wallDelta := time.Duration(curWall - lastWall)
			lastWall = curWall
			if cfg.WakeJump > 0 && wallDelta > wait+cfg.WakeJump {
				// System resumed from sleep/hibernation: settle briefly so
				// network interfaces can reconnect before touching the server.
				if cfg.WakeSettle > 0 && !keepaliveWait(ctx, cfg, cfg.WakeSettle) {
					return
				}
				lastWall = cfg.Now().UnixNano()
			}
			continue
		}
		lastWall = now.UnixNano()

		// Re-verify active ownership and opt-in right before network I/O.
		if err := b.current(ctx, id); err != nil || !b.keepaliveEnabled(ctx, id) {
			return
		}
		link, err := b.savedLink(ctx, id)
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, context.Canceled) {
				return
			}
			if errors.Is(err, accounts.ErrNoTajiduo) || errors.Is(err, accounts.ErrCorrupt) || errors.Is(err, tajiduo.ErrIdentityMismatch) {
				b.notifyStateChange()
				return
			}
			backoff = nextKeepaliveBackoff(backoff, cfg)
			nextAttemptAt = cfg.Now().Add(backoff)
			continue
		}
		if link.session.NeedsRelink() {
			b.notifyStateChange()
			return
		}
		// Keepalive ONLY refreshes session tokens, strictly decoupled from gacha sync and check-in.
		reqCtx, cancelReq := link.request(ctx)
		err = link.session.RefreshNow(reqCtx)
		cancelReq()
		if err == nil {
			backoff = 0
			nextAttemptAt = time.Time{}
			lastSuccessAt = cfg.Now()
			continue
		}
		if ctx.Err() != nil || errors.Is(err, context.Canceled) {
			return
		}
		if errors.Is(err, tajiduo.ErrNetwork) || errors.Is(err, context.DeadlineExceeded) {
			backoff = nextKeepaliveBackoff(backoff, cfg)
			nextAttemptAt = cfg.Now().Add(backoff)
			continue
		}
		// Terminal auth expiry, challenge, protocol change, identity/role mismatch,
		// or persistence failure: circuit-break immediately without looping.
		b.notifyStateChange()
		return
	}
}

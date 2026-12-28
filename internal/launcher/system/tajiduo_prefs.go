// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package system

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/nerv-base/Oddward/internal/cnlogin/accounts"
	"github.com/nerv-base/Oddward/internal/tajiduo"
)

const (
	tajiduoAutoRecoverPrefix = "tajiduo.auto_recover."
	tajiduoKeepalivePrefix   = "tajiduo.keepalive."
)

func validTajiduoAccountID(id string) bool {
	if len(id) != 32 {
		return false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

func (b *TajiduoBackend) readSessionPref(ctx context.Context, key string) bool {
	if b.db == nil {
		return false
	}
	var val string
	err := b.db.QueryRow(ctx, `SELECT value FROM app_meta WHERE key = ?`, key).Scan(&val)
	if err != nil {
		return false
	}
	return strings.TrimSpace(val) == "1"
}

func (b *TajiduoBackend) loadSessionPrefs(ctx context.Context, id string) (autoRecover, keepalive bool) {
	if !validTajiduoAccountID(id) {
		return false, false
	}
	return b.readSessionPref(ctx, tajiduoAutoRecoverPrefix+id), b.readSessionPref(ctx, tajiduoKeepalivePrefix+id)
}

func (b *TajiduoBackend) autoRecoverEnabled(ctx context.Context, id string) bool {
	if !validTajiduoAccountID(id) {
		return false
	}
	return b.readSessionPref(ctx, tajiduoAutoRecoverPrefix+id)
}

func (b *TajiduoBackend) keepaliveEnabled(ctx context.Context, id string) bool {
	if !validTajiduoAccountID(id) {
		return false
	}
	return b.readSessionPref(ctx, tajiduoKeepalivePrefix+id)
}

func (b *TajiduoBackend) saveSessionPref(ctx context.Context, id, prefix string, enabled bool) error {
	if err := b.current(ctx, id); err != nil {
		return tajiduoFailure(err)
	}
	if b.db == nil || !validTajiduoAccountID(id) {
		return tajiduoFailure(tajiduo.ErrInvalidInput)
	}
	grant, err := b.accounts.UnlockTajiduo(id)
	if err != nil {
		if errors.Is(err, accounts.ErrNoTajiduo) || errors.Is(err, accounts.ErrCorrupt) {
			return tajiduoFailure(tajiduo.ErrNeedsRelink)
		}
		return tajiduoFailure(err)
	}
	grant.Wipe()
	val := "0"
	if enabled {
		val = "1"
	}
	if err := b.db.Tx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		_, execErr := tx.ExecContext(ctx,
			`INSERT INTO app_meta(key, value) VALUES(?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`,
			prefix+id, val)
		return execErr
	}); err != nil {
		return tajiduoFailure(err)
	}
	return nil
}

// SetAutoRecover toggles opt-in P1 credential recovery for one linked account.
func (b *TajiduoBackend) SetAutoRecover(ctx context.Context, accountID string, enabled bool) error {
	if err := b.saveSessionPref(ctx, accountID, tajiduoAutoRecoverPrefix, enabled); err != nil {
		return err
	}
	if enabled {
		// If the in-memory link previously entered NeedsRelink while recovery
		// was off, drop it so the next operation can reload and attempt recovery once.
		b.mu.Lock()
		if link := b.sessions[accountID]; link != nil && link.committed && link.session.NeedsRelink() {
			b.discardLocked(accountID)
		}
		b.mu.Unlock()
	}
	b.reconcileKeepalive()
	return nil
}

// SetKeepalive toggles opt-in P2 low-frequency keepalive for one linked account.
func (b *TajiduoBackend) SetKeepalive(ctx context.Context, accountID string, enabled bool) error {
	if err := b.saveSessionPref(ctx, accountID, tajiduoKeepalivePrefix, enabled); err != nil {
		return err
	}
	b.reconcileKeepalive()
	return nil
}

// clearSessionPrefs removes stored opt-in authorizations when an account is unlinked.
func (b *TajiduoBackend) clearSessionPrefs(ctx context.Context, id string) {
	if b.db == nil || !validTajiduoAccountID(id) {
		return
	}
	_ = b.db.Tx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `DELETE FROM app_meta WHERE key IN (?, ?)`,
			tajiduoAutoRecoverPrefix+id, tajiduoKeepalivePrefix+id)
		return err
	})
}

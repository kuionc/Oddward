// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package main

import (
	"context"
	"errors"
	"path/filepath"
	"sync"

	"github.com/nerv-base/Oddward/internal/cnlogin/accounts"
	"github.com/nerv-base/Oddward/internal/cnlogin/session"
	"github.com/nerv-base/Oddward/internal/database"
)

// linuxAccountSession is the account store surface used by the launcher and
// the managed game login session. It starts with the process-lifetime memory
// fallback so the window can open immediately, then atomically upgrades to the
// persistent store once the key backend has been initialized in the background.
type linuxAccountSession struct {
	mu    sync.RWMutex
	store linuxAccountStore
}

func newLinuxAccountSession(store linuxAccountStore) *linuxAccountSession {
	return &linuxAccountSession{store: store}
}

func (s *linuxAccountSession) current() linuxAccountStore {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.store
}

func (s *linuxAccountSession) upgrade(store linuxAccountStore) {
	s.mu.Lock()
	s.store = store
	s.mu.Unlock()
}

func (s *linuxAccountSession) StorageKind() string {
	return s.current().StorageKind()
}

func (s *linuxAccountSession) ListBasic(ctx context.Context) ([]accounts.Account, string, error) {
	return s.current().ListBasic(ctx)
}

func (s *linuxAccountSession) List() ([]accounts.Account, int, error) {
	return s.current().List()
}

func (s *linuxAccountSession) Unlock(id string) (accounts.Secret, error) {
	return s.current().Unlock(id)
}

func (s *linuxAccountSession) Last() (string, error) {
	return s.current().Last()
}

func (s *linuxAccountSession) SetLast(id string) error {
	return s.current().SetLast(id)
}

func (s *linuxAccountSession) Rename(id, label string) error {
	return s.current().Rename(id, label)
}

func (s *linuxAccountSession) Remove(id string) error {
	return s.current().Remove(id)
}

func (s *linuxAccountSession) Prepare(a accounts.Account, sec accounts.Secret) (accounts.Pending, error) {
	return s.current().Prepare(a, sec)
}

func (s *linuxAccountSession) NoticeAcknowledged(revision int) (bool, error) {
	return s.current().NoticeAcknowledged(revision)
}

func (s *linuxAccountSession) AcceptNotice(revision int) error {
	return s.current().AcceptNotice(revision)
}

var (
	_ linuxAccountStore = (*linuxAccountSession)(nil)
	_ session.Accounts  = (*linuxAccountSession)(nil)
)

// openLinuxPersistentAccounts selects and unlocks the configured key backend,
// opens the persistent account store, and adopts legacy records. It is only
// called from the background startup worker.
func openLinuxPersistentAccounts(
	ctx context.Context,
	db *database.DB,
	dataDir string,
	choice accounts.AccountBackend,
	prompt accounts.PasswordPrompt,
	logf func(string, ...any),
) (*accounts.Store, error) {
	if db == nil {
		return nil, errors.New("account database unavailable")
	}
	protector, err := accounts.OpenLinuxKeyProtector(ctx, accounts.LinuxOptions{
		Backend:        choice,
		PromptPassword: prompt,
		Logf:           logf,
	})
	if err != nil {
		return nil, err
	}
	if protector == nil {
		return nil, nil
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	candidate, err := accounts.Open(db, filepath.Join(dataDir, "accounts"), protector)
	if err != nil {
		return nil, err
	}
	if err := candidate.ImportLegacy(ctx); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return candidate, nil
}

// startLinuxPersistentAccounts runs open in the background and hands a usable
// store to onReady. It returns immediately, so a hanging Bitwarden CLI or D-Bus
// service never delays window creation. Cancellation drops the result.
func startLinuxPersistentAccounts(
	ctx context.Context,
	open func(context.Context) (*accounts.Store, error),
	onReady func(*accounts.Store),
	logf func(string, ...any),
) {
	go func() {
		store, err := open(ctx)
		if err != nil {
			if ctx.Err() == nil && logf != nil {
				logf("account key backend unavailable, using memory session: %v", err)
			}
			return
		}
		if store == nil || ctx.Err() != nil {
			return
		}
		if onReady != nil {
			onReady(store)
		}
	}()
}

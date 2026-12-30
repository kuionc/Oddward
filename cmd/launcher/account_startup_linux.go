// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package main

import (
	"context"
	"errors"
	"fmt"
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
//
// A save staged against the memory store may cross the upgrade before it is
// committed. Pending saves therefore keep the plain request/credential until
// they settle and rebind themselves to the active store; accounts already
// committed to the memory store are migrated before the swap.
type linuxAccountSession struct {
	mu             sync.RWMutex
	store          linuxAccountStore
	memorySelected bool
	// saveMu serializes save preparation/commit/rollback with upgrade so an
	// account cannot land in a store while it is being replaced.
	saveMu sync.Mutex
	// aliases maps account IDs created by the memory fallback to the persistent
	// IDs that replaced them during upgrade, so cached old references keep
	// working for unlock/select/rename/remove.
	aliases map[string]string
	// resolveHook lets tests pause a resolved account operation while it holds
	// the store read lock, proving upgrades cannot slip in between resolution and
	// the underlying store call.
	resolveHook func(string)
}

func newLinuxAccountSession(store linuxAccountStore) *linuxAccountSession {
	return &linuxAccountSession{store: store}
}

func (s *linuxAccountSession) current() linuxAccountStore {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.store
}

var errMemorySessionSelected = errors.New("accounts: memory session selected")

// upgrade activates the persistent store once initialization completes. Any
// account saved during the memory fallback is migrated in one database
// transaction first, preserving the remembered selection; pending saves rebase
// themselves at Commit. If migration fails the memory store stays active so a
// successful login is never reported as saved against an invisible store.
func (s *linuxAccountSession) upgrade(ctx context.Context, store linuxAccountStore) error {
	if store == nil {
		return errors.New("accounts: persistent store unavailable")
	}
	s.saveMu.Lock()
	defer s.saveMu.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if s.memorySelected {
		return errMemorySessionSelected
	}
	if s.store == store {
		return nil
	}
	memoryStore, isMemory := s.store.(*accounts.MemoryStore)
	if isMemory {
		list, _, err := memoryStore.List()
		if err != nil {
			return err
		}
		if len(list) == 0 {
			s.store = store
			return nil
		}
		memoryLast, err := memoryStore.Last()
		if err != nil {
			return err
		}
		entries := make([]accounts.MigrationAccount, 0, len(list))
		defer func() {
			for i := range entries {
				entries[i].Secret.Wipe()
			}
		}()
		for _, current := range list {
			secret, err := memoryStore.Unlock(current.ID)
			if err != nil {
				return err
			}
			entries = append(entries, accounts.MigrationAccount{
				SourceID: current.ID,
				Account:  accounts.Account{Label: current.Label},
				Secret:   secret,
			})
		}
		migrator, ok := store.(interface {
			MigrateAccounts(context.Context, []accounts.MigrationAccount, string) (map[string]string, error)
		})
		if !ok {
			return fmt.Errorf("accounts: persistent store does not support atomic migration")
		}
		migrated, err := migrator.MigrateAccounts(ctx, entries, memoryLast)
		if err != nil {
			return err
		}
		if len(migrated) > 0 {
			if s.aliases == nil {
				s.aliases = make(map[string]string, len(migrated))
			}
			for oldID, newID := range migrated {
				if oldID != newID {
					s.aliases[oldID] = newID
				}
			}
		}
	}
	s.store = store
	return nil
}

// resolveAccountIDLocked returns the mapped ID for the currently active store.
// The caller must hold s.mu (read or write).
func (s *linuxAccountSession) resolveAccountIDLocked(id string) string {
	mapped := id
	for i := 0; i < 8; i++ {
		next, ok := s.aliases[mapped]
		if !ok || next == mapped {
			break
		}
		mapped = next
	}
	return mapped
}

// withResolvedID runs call against the active store while holding s.mu.RLock,
// so an upgrade cannot replace the store between ID resolution and the call.
func (s *linuxAccountSession) withResolvedID(id string, call func(linuxAccountStore, string) error) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	mapped := s.resolveAccountIDLocked(id)
	if s.resolveHook != nil {
		s.resolveHook(mapped)
	}
	return call(s.store, mapped)
}

// linuxPreparedSave keeps the whole save transaction coherent across a backend
// upgrade: Commit either reaches the store that staged it or is re-prepared and
// committed against the active store, and Account reflects the final identity.
type linuxPreparedSave struct {
	session *linuxAccountSession
	source  linuxAccountStore
	request accounts.Account
	secret  accounts.Secret

	mu        sync.Mutex
	pending   accounts.Pending
	account   accounts.Account
	committed bool
	done      bool
}

func (p *linuxPreparedSave) Account() accounts.Account {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.account
}

func (p *linuxPreparedSave) Commit() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.committed {
		return nil
	}
	if p.done {
		return errors.New("accounts: save was rolled back")
	}
	p.session.saveMu.Lock()
	defer p.session.saveMu.Unlock()
	current := p.session.current()
	if current != p.source {
		_ = p.pending.Rollback()
		replacement, err := current.Prepare(p.request, p.secret)
		if err != nil {
			p.secret.Wipe()
			p.done = true
			return err
		}
		if err := replacement.Commit(); err != nil {
			_ = replacement.Rollback()
			p.secret.Wipe()
			p.done = true
			return err
		}
		p.pending = replacement
		p.source = current
		p.account = replacement.Account()
	} else {
		if err := p.pending.Commit(); err != nil {
			return err
		}
		p.account = p.pending.Account()
	}
	p.secret.Wipe()
	p.committed, p.done = true, true
	return nil
}

func (p *linuxPreparedSave) Rollback() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.done {
		return nil
	}
	p.session.saveMu.Lock()
	defer p.session.saveMu.Unlock()
	err := p.pending.Rollback()
	p.secret.Wipe()
	p.done = true
	return err
}

func (s *linuxAccountSession) StorageKind() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.store.StorageKind()
}

func (s *linuxAccountSession) ListBasic(ctx context.Context) ([]accounts.Account, string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.store.ListBasic(ctx)
}

func (s *linuxAccountSession) List() ([]accounts.Account, int, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.store.List()
}

func (s *linuxAccountSession) Unlock(id string) (accounts.Secret, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	mapped := s.resolveAccountIDLocked(id)
	if s.resolveHook != nil {
		s.resolveHook(mapped)
	}
	return s.store.Unlock(mapped)
}

func (s *linuxAccountSession) Last() (string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.store.Last()
}

func (s *linuxAccountSession) SetLast(id string) error {
	return s.withResolvedID(id, func(store linuxAccountStore, mapped string) error {
		return store.SetLast(mapped)
	})
}

func (s *linuxAccountSession) Rename(id, label string) error {
	return s.withResolvedID(id, func(store linuxAccountStore, mapped string) error {
		return store.Rename(mapped, label)
	})
}

func (s *linuxAccountSession) Remove(id string) error {
	return s.withResolvedID(id, func(store linuxAccountStore, mapped string) error {
		return store.Remove(mapped)
	})
}

func (s *linuxAccountSession) Prepare(a accounts.Account, sec accounts.Secret) (accounts.Pending, error) {
	s.saveMu.Lock()
	defer s.saveMu.Unlock()
	source := s.current()
	pending, err := source.Prepare(a, sec)
	if err != nil {
		return nil, err
	}
	return &linuxPreparedSave{
		session: s,
		source:  source,
		request: a,
		secret:  sec,
		pending: pending,
		account: pending.Account(),
	}, nil
}

// 登录告知必须和后续保存使用同一后端。用户看到内存告知后，本次运行不再升级。
func (s *linuxAccountSession) noticeStore() linuxAccountStore {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, s.memorySelected = s.store.(*accounts.MemoryStore)
	return s.store
}

func (s *linuxAccountSession) NoticeAcknowledged(revision int) (bool, error) {
	return s.noticeStore().NoticeAcknowledged(revision)
}

func (s *linuxAccountSession) AcceptNotice(revision int) error {
	return s.noticeStore().AcceptNotice(revision)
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

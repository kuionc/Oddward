// SPDX-License-Identifier: GPL-3.0-or-later

package accounts

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"
)

// MemoryStore is a process-lifetime account store for the first Linux native
// login path. It never writes to disk and keeps credentials only in memory.
type MemoryStore struct {
	mu      sync.Mutex
	entries map[string]memoryEntry
	last    string
	chosen  bool
	notice  int
	now     func() time.Time
}

type memoryEntry struct {
	account Account
	secret  Secret
}

// NewMemoryStore returns an empty in-memory account store.
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{entries: make(map[string]memoryEntry), now: time.Now}
}

// StorageKind names the in-memory fallback for the login notice.
func (*MemoryStore) StorageKind() string { return "memory" }

func (s *MemoryStore) currentTime() time.Time {
	if s.now != nil {
		return s.now()
	}
	return time.Now()
}

// List returns readable accounts newest first. The corrupt count is always 0.
func (s *MemoryStore) List() ([]Account, int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Account, 0, len(s.entries))
	for _, entry := range s.entries {
		out = append(out, entry.account)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].SavedAt.Equal(out[j].SavedAt) {
			return out[i].SavedAt.After(out[j].SavedAt)
		}
		return out[i].ID < out[j].ID
	})
	return out, 0, nil
}

// ListBasic returns the saved account list and remembered id without any
// platform credential decryption.
func (s *MemoryStore) ListBasic(context.Context) ([]Account, string, error) {
	list, _, err := s.List()
	if err != nil {
		return nil, "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.chosen {
		if len(list) == 1 {
			return list, list[0].ID, nil
		}
		return list, "", nil
	}
	if s.last == "" {
		return list, "", nil
	}
	for _, a := range list {
		if a.ID == s.last {
			return list, s.last, nil
		}
	}
	return list, "", nil
}

// Unlock returns the in-memory secret of one account.
func (s *MemoryStore) Unlock(id string) (Secret, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, ok := s.entries[id]
	if !ok {
		return Secret{}, ErrNotFound
	}
	return entry.secret, nil
}

// Last returns the remembered account id, or the only account when no choice
// has been recorded.
func (s *MemoryStore) Last() (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.chosen {
		if len(s.entries) == 1 {
			for id := range s.entries {
				return id, nil
			}
		}
		return "", nil
	}
	if s.last == "" {
		return "", nil
	}
	if _, ok := s.entries[s.last]; !ok {
		return "", nil
	}
	return s.last, nil
}

// SetLast remembers the account the launcher starts with. An empty id records
// an explicit "no account" choice.
func (s *MemoryStore) SetLast(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if id != "" {
		if _, ok := s.entries[id]; !ok {
			return ErrNotFound
		}
	}
	s.last = id
	s.chosen = true
	return nil
}

// Rename changes the label of a stored account.
func (s *MemoryStore) Rename(id, label string) error {
	label, err := sanitizeLabel(label)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, ok := s.entries[id]
	if !ok {
		return ErrNotFound
	}
	entry.account.Label = label
	s.entries[id] = entry
	return nil
}

// Remove deletes one stored account.
func (s *MemoryStore) Remove(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.entries[id]; !ok {
		return ErrNotFound
	}
	delete(s.entries, id)
	if s.last == id {
		s.last = ""
		s.chosen = true
	}
	return nil
}

// Prepare stages a save without storing it. The caller commits only after the
// credential was delivered to the game.
func (s *MemoryStore) Prepare(a Account, sec Secret) (Pending, error) {
	if err := sec.validate(); err != nil {
		return nil, err
	}
	label := ""
	if a.Label != "" {
		sanitized, err := sanitizeLabel(a.Label)
		if err != nil {
			return nil, err
		}
		label = sanitized
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var (
		next     Account
		dups     []string
		existing bool
	)
	for id, entry := range s.entries {
		if entry.secret.ChannelUID == sec.ChannelUID {
			dups = append(dups, id)
			if !existing {
				next = entry.account
				existing = true
			}
		}
	}
	sort.Strings(dups)
	if existing {
		// Keep the original label; Prepare never replaces it.
		next.SavedAt = s.currentTime().UTC().Round(0)
	} else {
		if label == "" {
			return nil, fmt.Errorf("%w: a new account needs a label", ErrInvalidLabel)
		}
		if len(s.entries) >= MaxAccounts {
			return nil, ErrTooManyAccounts
		}
		id, err := memoryID()
		if err != nil {
			return nil, fmt.Errorf("accounts: new id: %w", err)
		}
		next = Account{ID: id, Label: label, SavedAt: s.currentTime().UTC().Round(0)}
	}
	return &memoryPending{store: s, account: next, secret: sec, obsolete: dups}, nil
}

type memoryPending struct {
	store    *MemoryStore
	account  Account
	secret   Secret
	obsolete []string

	mu        sync.Mutex
	committed bool
	done      bool
}

func (p *memoryPending) Account() Account { return p.account }

func (p *memoryPending) Commit() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.committed {
		return nil
	}
	if p.done {
		return errors.New("accounts: save was rolled back")
	}
	p.store.mu.Lock()
	defer p.store.mu.Unlock()
	for _, id := range p.obsolete {
		if id != p.account.ID {
			delete(p.store.entries, id)
			if p.store.last == id {
				p.store.last = ""
				p.store.chosen = true
			}
		}
	}
	p.store.entries[p.account.ID] = memoryEntry{account: p.account, secret: p.secret}
	p.committed, p.done = true, true
	return nil
}

func (p *memoryPending) Rollback() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.done = true
	return nil
}

// NoticeAcknowledged reports whether revision was acknowledged.
func (s *MemoryStore) NoticeAcknowledged(revision int) (bool, error) {
	if revision < 1 {
		return false, fmt.Errorf("%w: %d", ErrInvalidNotice, revision)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.notice == revision, nil
}

// AcceptNotice records the acknowledged notice revision in memory.
func (s *MemoryStore) AcceptNotice(revision int) error {
	if revision < 1 {
		return fmt.Errorf("%w: %d", ErrInvalidNotice, revision)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.notice = revision
	return nil
}

func memoryID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

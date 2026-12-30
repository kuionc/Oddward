// SPDX-License-Identifier: GPL-3.0-or-later

package accounts

import (
	"context"
	"database/sql"
	"fmt"
	"sort"

	"github.com/nerv-base/Oddward/internal/database"
)

// MigrationAccount is one memory-fallback account to move into a persistent
// store. SourceID is the caller's temporary id and is only used to report the
// resulting persistent id; Account carries the label and Secret holds the
// credential.
type MigrationAccount struct {
	SourceID string
	Account  Account
	Secret   Secret
}

type preparedMigration struct {
	account  Account
	identity string
	data     []byte
	obsolete []string
}

// MigrateAccounts stores every memory-fallback account in one database
// transaction, including obsolete duplicate removals, their Tajiduo
// attachments, the subject key and the remembered last account. Any failure
// rolls the whole transaction back, leaving the persistent store exactly as it
// was. It returns a map from each entry's SourceID to its persistent account
// id.
func (s *Store) MigrateAccounts(entries []MigrationAccount, lastSourceID string) (map[string]string, error) {
	labels := make([]string, len(entries))
	for i, entry := range entries {
		if err := entry.Secret.validate(); err != nil {
			return nil, err
		}
		if entry.Account.Label != "" {
			label, err := sanitizeLabel(entry.Account.Label)
			if err != nil {
				return nil, err
			}
			labels[i] = label
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	ctx := context.Background()
	if err := s.checkDir(); err != nil {
		return nil, err
	}
	recs, _, err := s.storedRecords(ctx)
	if err != nil {
		return nil, err
	}

	prepared := make([]preparedMigration, 0, len(entries))
	migrated := make(map[string]string, len(entries))
	targets := make(map[string]bool, len(entries))
	obsoleteSet := make(map[string]bool)
	newAccounts := 0
	for i, entry := range entries {
		var (
			next     Account
			identity string
			dups     []record
		)
		if len(recs) > 0 {
			key, fresh, err := s.subjectKey(ctx)
			if err != nil {
				return nil, err
			}
			identity = identityKeyFor(key, entry.Secret.ChannelUID)
			wipeBytes(key)
			dups = s.matchRecords(recs, identity, fresh, entry.Secret.ChannelUID)
		}
		switch {
		case len(dups) > 0:
			next = pickDuplicate(dups).Account
		case labels[i] == "":
			return nil, fmt.Errorf("%w: a new account needs a label", ErrInvalidLabel)
		default:
			id, err := newID()
			if err != nil {
				return nil, fmt.Errorf("accounts: new id: %w", err)
			}
			next = Account{ID: id, Label: labels[i]}
			newAccounts++
		}
		next.SavedAt = s.now().UTC().Round(0)
		next.Protection = s.protection
		data, err := s.sealNew(next, identity, entry.Secret)
		if err != nil {
			return nil, err
		}
		var obsolete []string
		for _, r := range dups {
			if r.ID != next.ID {
				obsolete = append(obsolete, r.ID)
				obsoleteSet[r.ID] = true
			}
		}
		migrated[entry.SourceID] = next.ID
		targets[next.ID] = true
		prepared = append(prepared, preparedMigration{
			account:  next,
			identity: identityColumn(next.ID, identity),
			data:     data,
			obsolete: obsolete,
		})
	}

	// A row written by another migration entry must win over being marked
	// obsolete by an earlier entry; memory sessions never contain two accounts
	// with the same channel uid, so this is only a defensive guard.
	obsolete := make([]string, 0, len(obsoleteSet))
	for id := range obsoleteSet {
		if !targets[id] {
			obsolete = append(obsolete, id)
		}
	}
	if finalCount := len(recs) + newAccounts - len(obsolete); finalCount > MaxAccounts {
		return nil, ErrTooManyAccounts
	}
	sort.Strings(obsolete)

	var (
		lastID      string
		lastWrapped []byte
	)
	if lastSourceID != "" {
		if id, ok := migrated[lastSourceID]; ok {
			lastID = id
			wrapped, err := s.sealState(lastFileName, maxStateSize, lastState{
				Version: stateVersion,
				Purpose: lastPurpose,
				ID:      id,
			})
			if err != nil {
				return nil, err
			}
			lastWrapped = wrapped
		}
	}

	change := mirrorChange{write: make(map[string][]byte, len(prepared)+3)}
	err = s.writeTx(ctx, func(ctx context.Context, tx *sql.Tx) (mirrorChange, error) {
		now := database.Stamp(s.now())
		if wrapped, err := s.pendingSubjectKey(); err != nil {
			return mirrorChange{}, err
		} else if wrapped != nil {
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO account_state(id, subject_key, last_account, notice_revision, updated_at)
				VALUES(1, ?, NULL, 0, ?)
				ON CONFLICT(id) DO UPDATE SET subject_key = excluded.subject_key, updated_at = excluded.updated_at`,
				wrapped, now); err != nil {
				return mirrorChange{}, fmt.Errorf("accounts: store subject key: %w", err)
			}
			change.write[subjectFileName] = wrapped
		}
		for _, id := range obsolete {
			if _, err := tx.ExecContext(ctx, `DELETE FROM accounts WHERE id = ?`, id); err != nil {
				return mirrorChange{}, fmt.Errorf("accounts: migrate remove obsolete: %w", err)
			}
			// Same order as Remove: the attachment goes before its account.
			change.remove = append(change.remove, id+tajiduoExt, id+recordExt)
		}
		for _, item := range prepared {
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO accounts(id, label, identity_key, saved_at, protection, record, updated_at)
				VALUES(?, ?, ?, ?, ?, ?, ?)
				ON CONFLICT(id) DO UPDATE SET
					label = excluded.label,
					identity_key = excluded.identity_key,
					saved_at = excluded.saved_at,
					protection = excluded.protection,
					record = excluded.record,
					updated_at = excluded.updated_at`,
				item.account.ID, item.account.Label, item.identity,
				database.Stamp(item.account.SavedAt), s.protection, item.data, now); err != nil {
				return mirrorChange{}, fmt.Errorf("accounts: migrate account: %w", err)
			}
			change.write[item.account.ID+recordExt] = item.data
		}
		if lastWrapped != nil {
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO account_state(id, subject_key, last_account, notice_revision, updated_at)
				VALUES(1, NULL, ?, 0, ?)
				ON CONFLICT(id) DO UPDATE SET last_account = excluded.last_account, updated_at = excluded.updated_at`,
				lastID, database.Stamp(s.now())); err != nil {
				return mirrorChange{}, fmt.Errorf("accounts: remember last account: %w", err)
			}
			change.write[lastFileName] = lastWrapped
		}
		return change, nil
	})
	if err != nil {
		return nil, err
	}
	s.forgetPendingSubjectKey()
	return migrated, nil
}

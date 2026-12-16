// SPDX-License-Identifier: GPL-3.0-or-later

package playtime

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/nerv-base/Oddward/internal/database"
)

const maxGameVersionBytes = 64

// Store persists playtime sessions in Oddward's local SQLite database.
type Store struct {
	db  *database.DB
	now func() time.Time
}

// Open constructs a playtime store backed by db.
func Open(db *database.DB) *Store {
	return OpenWithClock(db, time.Now)
}

// OpenWithClock constructs a playtime store with an injectable clock for tests.
func OpenWithClock(db *database.DB, now func() time.Time) *Store {
	if now == nil {
		now = time.Now
	}
	return &Store{db: db, now: now}
}

// ReconcileRunning closes any session left in the running state from an earlier
// launcher run (crash or forced exit). It commits only the last confirmed
// last_seen_at timestamp and never invents elapsed time up to the current clock.
func (s *Store) ReconcileRunning(ctx context.Context) (int, error) {
	if s == nil || s.db == nil {
		return 0, errors.New("playtime: store is unavailable")
	}
	var count int
	err := s.db.Tx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `
			UPDATE playtime_sessions
			SET ended_at = last_seen_at,
			    duration_ns = CASE
			        WHEN last_seen_at > started_at AND (last_seen_at - started_at) > duration_ns
			            THEN last_seen_at - started_at
			        ELSE duration_ns
			    END,
			    status = 'interrupted'
			WHERE status = 'running'
		`)
		if err != nil {
			return fmt.Errorf("playtime: reconcile running sessions: %w", err)
		}
		n, err := res.RowsAffected()
		if err != nil {
			return fmt.Errorf("playtime: read reconciled rows: %w", err)
		}
		count = int(n)
		return nil
	})
	return count, err
}

// BeginSession inserts a newly observed running session identified by (pid, creationTime).
// If the exact process identity is already recorded, its existing row ID is returned.
func (s *Store) BeginSession(ctx context.Context, pid uint32, creationTime uint64, startedAt time.Time, gameVersion string) (int64, error) {
	if s == nil || s.db == nil {
		return 0, errors.New("playtime: store is unavailable")
	}
	if pid == 0 || creationTime == 0 {
		return 0, ErrInvalidIdentity
	}
	if startedAt.IsZero() {
		startedAt = s.now()
	}
	startNS := startedAt.UTC().UnixNano()
	if startNS <= 0 {
		return 0, errors.New("playtime: invalid start timestamp")
	}
	ver := clampUTF8(strings.TrimSpace(gameVersion), maxGameVersionBytes)

	var id int64
	err := s.db.Tx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		err := tx.QueryRowContext(ctx,
			`SELECT id FROM playtime_sessions WHERE pid = ? AND creation_time = ?`,
			int64(pid), int64(creationTime),
		).Scan(&id)
		if err == nil {
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("playtime: lookup session identity: %w", err)
		}
		res, err := tx.ExecContext(ctx, `
			INSERT INTO playtime_sessions(
				pid, creation_time, started_at, ended_at, last_seen_at,
				duration_ns, status, exit_code, game_version
			) VALUES(?, ?, ?, NULL, ?, 0, 'running', NULL, ?)
		`, int64(pid), int64(creationTime), startNS, startNS, ver)
		if err != nil {
			return fmt.Errorf("playtime: insert session: %w", err)
		}
		id, err = res.LastInsertId()
		if err != nil {
			return fmt.Errorf("playtime: read session id: %w", err)
		}
		return nil
	})
	return id, err
}

// TouchSession advances the heartbeat timestamp for a running session without
// allowing clock jitter to move confirmed progress backwards.
func (s *Store) TouchSession(ctx context.Context, id int64, seenAt time.Time) error {
	if s == nil || s.db == nil {
		return errors.New("playtime: store is unavailable")
	}
	if id <= 0 {
		return ErrNotFound
	}
	if seenAt.IsZero() {
		seenAt = s.now()
	}
	seenNS := seenAt.UTC().UnixNano()
	if seenNS <= 0 {
		return nil
	}
	return s.db.Tx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `
			UPDATE playtime_sessions
			SET last_seen_at = CASE WHEN ? > last_seen_at THEN ? ELSE last_seen_at END,
			    duration_ns = CASE
			        WHEN ? > last_seen_at AND ? > started_at THEN ? - started_at
			        ELSE duration_ns
			    END
			WHERE id = ? AND status = 'running'
		`, seenNS, seenNS, seenNS, seenNS, seenNS, id)
		if err != nil {
			return fmt.Errorf("playtime: touch session %d: %w", id, err)
		}
		return nil
	})
}

// FinishSession seals a session with its final observed end timestamp and status.
// Backwards wall-clock jumps are clamped to started_at (duration 0) rather than failing.
func (s *Store) FinishSession(ctx context.Context, id int64, endedAt time.Time, exitCode *uint32, status Status) error {
	if s == nil || s.db == nil {
		return errors.New("playtime: store is unavailable")
	}
	if id <= 0 {
		return ErrNotFound
	}
	switch status {
	case StatusCompleted, StatusCrashed, StatusInterrupted:
	default:
		if exitCode != nil && *exitCode != 0 {
			status = StatusCrashed
		} else {
			status = StatusCompleted
		}
	}
	return s.db.Tx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		var startNS, lastSeenNS int64
		err := tx.QueryRowContext(ctx,
			`SELECT started_at, last_seen_at FROM playtime_sessions WHERE id = ?`,
			id,
		).Scan(&startNS, &lastSeenNS)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("playtime: read session %d: %w", id, err)
		}
		var endNS int64
		if endedAt.IsZero() {
			if status == StatusInterrupted {
				endNS = lastSeenNS
			} else {
				endNS = s.now().UTC().UnixNano()
			}
		} else {
			endNS = endedAt.UTC().UnixNano()
		}
		if endNS < startNS {
			endNS = startNS
		}
		if endNS > lastSeenNS {
			lastSeenNS = endNS
		}
		durNS := endNS - startNS

		var codeArg any
		if exitCode != nil {
			codeArg = int64(*exitCode)
		}
		_, err = tx.ExecContext(ctx, `
			UPDATE playtime_sessions
			SET ended_at = ?,
			    last_seen_at = ?,
			    duration_ns = ?,
			    status = ?,
			    exit_code = ?
			WHERE id = ?
		`, endNS, lastSeenNS, durNS, string(status), codeArg, id)
		if err != nil {
			return fmt.Errorf("playtime: finish session %d: %w", id, err)
		}
		return nil
	})
}

// ListSessions returns all recorded sessions ordered newest first.
func (s *Store) ListSessions(ctx context.Context) ([]Session, error) {
	if s == nil || s.db == nil {
		return nil, errors.New("playtime: store is unavailable")
	}
	rows, err := s.db.Query(ctx, `
		SELECT id, pid, creation_time, started_at, ended_at, last_seen_at,
		       duration_ns, status, exit_code, game_version
		FROM playtime_sessions
		ORDER BY started_at DESC, id DESC
	`)
	if err != nil {
		return nil, fmt.Errorf("playtime: list sessions: %w", err)
	}
	defer rows.Close()

	var out []Session
	for rows.Next() {
		var (
			id, pid, creation, startNS, lastSeenNS, durNS int64
			endNS                                         sql.NullInt64
			exitCode                                      sql.NullInt64
			status, version                               string
		)
		if err := rows.Scan(&id, &pid, &creation, &startNS, &endNS, &lastSeenNS, &durNS, &status, &exitCode, &version); err != nil {
			return nil, fmt.Errorf("playtime: scan session: %w", err)
		}
		item := Session{
			ID:           id,
			PID:          uint32(pid),
			CreationTime: uint64(creation),
			StartedAt:    time.Unix(0, startNS).UTC(),
			LastSeenAt:   time.Unix(0, lastSeenNS).UTC(),
			Duration:     time.Duration(max(durNS, 0)),
			Status:       Status(status),
			GameVersion:  version,
		}
		if endNS.Valid && endNS.Int64 > 0 {
			item.EndedAt = time.Unix(0, endNS.Int64).UTC()
		}
		if exitCode.Valid {
			code := uint32(exitCode.Int64)
			item.ExitCode = &code
		}
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("playtime: iterate sessions: %w", err)
	}
	return out, nil
}

// DeleteSession removes one finished session. Live running sessions cannot be deleted.
func (s *Store) DeleteSession(ctx context.Context, id int64) error {
	if s == nil || s.db == nil {
		return errors.New("playtime: store is unavailable")
	}
	if id <= 0 {
		return ErrNotFound
	}
	return s.db.Tx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		var status string
		err := tx.QueryRowContext(ctx, `SELECT status FROM playtime_sessions WHERE id = ?`, id).Scan(&status)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("playtime: inspect session %d: %w", id, err)
		}
		if Status(status) == StatusRunning {
			return ErrSessionRunning
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM playtime_sessions WHERE id = ?`, id); err != nil {
			return fmt.Errorf("playtime: delete session %d: %w", id, err)
		}
		return nil
	})
}

func clampUTF8(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	n := 0
	for i := range s {
		if i > maxBytes {
			break
		}
		n = i
	}
	if n == 0 && maxBytes > 0 {
		_, size := utf8.DecodeRuneInString(s)
		if size <= maxBytes {
			return s[:size]
		}
		return ""
	}
	return s[:n]
}

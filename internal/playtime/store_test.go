// SPDX-License-Identifier: GPL-3.0-or-later

package playtime

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/nerv-base/Oddward/internal/database/dbtest"
)

func TestStoreLifecycleAndIdentity(t *testing.T) {
	ctx := context.Background()
	db := dbtest.Open(t)
	store := Open(db)

	if _, err := store.BeginSession(ctx, 0, 100, time.Now(), "0.1.0"); !errors.Is(err, ErrInvalidIdentity) {
		t.Fatalf("pid 0 must fail with ErrInvalidIdentity, got %v", err)
	}
	if _, err := store.BeginSession(ctx, 100, 0, time.Now(), "0.1.0"); !errors.Is(err, ErrInvalidIdentity) {
		t.Fatalf("creation_time 0 must fail with ErrInvalidIdentity, got %v", err)
	}

	t0 := time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)
	id1, err := store.BeginSession(ctx, 4242, 13370001, t0, "0.4.1")
	if err != nil || id1 <= 0 {
		t.Fatalf("begin session: id=%d err=%v", id1, err)
	}

	// Duplicate (pid, creation_time) returns the same session without creating a duplicate row.
	idDup, err := store.BeginSession(ctx, 4242, 13370001, t0.Add(5*time.Second), "0.4.1")
	if err != nil {
		t.Fatalf("duplicate identity begin: %v", err)
	}
	if idDup != id1 {
		t.Fatalf("duplicate identity created new row: got %d want %d", idDup, id1)
	}

	// Heartbeat advances last_seen_at without moving backwards.
	if err := store.TouchSession(ctx, id1, t0.Add(20*time.Minute)); err != nil {
		t.Fatalf("touch session: %v", err)
	}
	if err := store.TouchSession(ctx, id1, t0.Add(5*time.Minute)); err != nil {
		t.Fatalf("older touch should be ignored cleanly, got %v", err)
	}

	// Running session cannot be deleted.
	if err := store.DeleteSession(ctx, id1); !errors.Is(err, ErrSessionRunning) {
		t.Fatalf("delete running session must return ErrSessionRunning, got %v", err)
	}

	// Finish cleanly with exit code 0.
	code0 := uint32(0)
	t1 := t0.Add(45 * time.Minute)
	if err := store.FinishSession(ctx, id1, t1, &code0, StatusCompleted); err != nil {
		t.Fatalf("finish session: %v", err)
	}

	// Second session crashes with non-zero exit code and clock drift protection.
	t2 := t0.Add(2 * time.Hour)
	id2, err := store.BeginSession(ctx, 4243, 13370002, t2, "0.4.2")
	if err != nil {
		t.Fatalf("begin session 2: %v", err)
	}
	codeFail := uint32(3221225477)
	// Simulate clock moved backwards before finish: must clamp cleanly to 0 rather than error or store negative.
	if err := store.FinishSession(ctx, id2, t2.Add(-10*time.Minute), &codeFail, StatusCrashed); err != nil {
		t.Fatalf("finish session with clock skew: %v", err)
	}

	sessions, err := store.ListSessions(ctx)
	if err != nil {
		t.Fatalf("list sessions: %v", err)
	}
	if len(sessions) != 2 {
		t.Fatalf("len(sessions) = %d, want 2", len(sessions))
	}
	// Newest first.
	if sessions[0].ID != id2 || sessions[0].Status != StatusCrashed || sessions[0].Duration != 0 || sessions[0].ExitCode == nil || *sessions[0].ExitCode != codeFail {
		t.Fatalf("unexpected session[0]: %+v", sessions[0])
	}
	if sessions[1].ID != id1 || sessions[1].Status != StatusCompleted || sessions[1].Duration != 45*time.Minute || sessions[1].GameVersion != "0.4.1" || sessions[1].ExitCode == nil || *sessions[1].ExitCode != 0 {
		t.Fatalf("unexpected session[1]: %+v", sessions[1])
	}

	// Delete finished session works; deleting again returns ErrNotFound.
	if err := store.DeleteSession(ctx, id2); err != nil {
		t.Fatalf("delete finished session: %v", err)
	}
	if err := store.DeleteSession(ctx, id2); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second delete must return ErrNotFound, got %v", err)
	}
	sessions, err = store.ListSessions(ctx)
	if err != nil || len(sessions) != 1 || sessions[0].ID != id1 {
		t.Fatalf("after delete: len=%d err=%v", len(sessions), err)
	}
}

func TestStoreReconcileRunningUsesLastConfirmedSeenOnly(t *testing.T) {
	ctx := context.Background()
	db := dbtest.Open(t)
	t0 := time.Date(2026, 12, 16, 8, 0, 0, 0, time.UTC)
	// Clock at startup is 5 hours later: reconciliation MUST NOT invent 5 hours!
	store := OpenWithClock(db, func() time.Time { return t0.Add(5 * time.Hour) })

	id, err := store.BeginSession(ctx, 9001, 555001, t0, "0.4.1")
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	if err := store.TouchSession(ctx, id, t0.Add(17*time.Minute)); err != nil {
		t.Fatalf("touch: %v", err)
	}

	reconciled, err := store.ReconcileRunning(ctx)
	if err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if reconciled != 1 {
		t.Fatalf("reconciled = %d, want 1", reconciled)
	}

	sessions, err := store.ListSessions(ctx)
	if err != nil || len(sessions) != 1 {
		t.Fatalf("list: len=%d err=%v", len(sessions), err)
	}
	got := sessions[0]
	if got.Status != StatusInterrupted {
		t.Fatalf("status = %q, want %q", got.Status, StatusInterrupted)
	}
	if got.Duration != 17*time.Minute {
		t.Fatalf("duration = %v, want 17m (must never fabricate unseen time)", got.Duration)
	}
	if !got.EndedAt.Equal(t0.Add(17 * time.Minute)) {
		t.Fatalf("ended_at = %v, want %v", got.EndedAt, t0.Add(17*time.Minute))
	}

	// Second reconcile is a no-op.
	reconciled, err = store.ReconcileRunning(ctx)
	if err != nil || reconciled != 0 {
		t.Fatalf("second reconcile = (%d, %v), want (0, nil)", reconciled, err)
	}
}

func TestStoreSoftDeleteUndoExpirySurvivesRestart(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	t0 := time.Date(2026, 12, 16, 9, 0, 0, 0, time.UTC)
	now := t0
	clock := func() time.Time { return now }

	db := dbtest.OpenAt(t, dir)
	store := OpenWithClock(db, clock)
	id, err := store.BeginSession(ctx, 7101, 900001, t0, "0.5.0")
	if err != nil {
		t.Fatalf("begin session: %v", err)
	}
	if err := store.FinishSession(ctx, id, t0.Add(40*time.Minute), nil, StatusCompleted); err != nil {
		t.Fatalf("finish session: %v", err)
	}

	now = t0.Add(time.Hour)
	if err := store.SoftDeleteSession(ctx, id); err != nil {
		t.Fatalf("soft delete session: %v", err)
	}
	sessions, err := store.ListSessions(ctx)
	if err != nil {
		t.Fatalf("list after soft delete: %v", err)
	}
	if len(sessions) != 0 {
		t.Fatalf("soft-deleted session remained visible: %+v", sessions)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close first database: %v", err)
	}

	now = t0.Add(time.Hour + 5*time.Second)
	db = dbtest.OpenAt(t, dir)
	store = OpenWithClock(db, clock)
	sessions, err = store.ListSessions(ctx)
	if err != nil || len(sessions) != 0 {
		t.Fatalf("soft delete did not survive restart: len=%d err=%v", len(sessions), err)
	}
	if err := store.UndoDeleteSession(ctx, id); err != nil {
		t.Fatalf("undo within window after restart: %v", err)
	}
	sessions, err = store.ListSessions(ctx)
	if err != nil || len(sessions) != 1 || sessions[0].ID != id {
		t.Fatalf("undo did not restore session after restart: sessions=%+v err=%v", sessions, err)
	}

	if err := store.SoftDeleteSession(ctx, id); err != nil {
		t.Fatalf("soft delete again: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close second database: %v", err)
	}

	now = t0.Add(time.Hour + 15*time.Second)
	db = dbtest.OpenAt(t, dir)
	store = OpenWithClock(db, clock)
	if err := store.UndoDeleteSession(ctx, id); !errors.Is(err, ErrUndoExpired) {
		t.Fatalf("undo at boundary = %v, want ErrUndoExpired", err)
	}
	sessions, err = store.ListSessions(ctx)
	if err != nil || len(sessions) != 0 {
		t.Fatalf("expired session became visible: len=%d err=%v", len(sessions), err)
	}
	var count int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM playtime_sessions WHERE id = ?`, id).Scan(&count); err != nil {
		t.Fatalf("count expired session: %v", err)
	}
	if count != 0 {
		t.Fatalf("expired soft-deleted session still stored: count=%d", count)
	}
}

func TestStoreSoftDeleteRejectsRunningAndKeepsPhysicalDelete(t *testing.T) {
	ctx := context.Background()
	db := dbtest.Open(t)
	t0 := time.Date(2026, 12, 16, 11, 0, 0, 0, time.UTC)
	now := t0
	store := OpenWithClock(db, func() time.Time { return now })

	id, err := store.BeginSession(ctx, 7201, 900002, t0, "0.5.0")
	if err != nil {
		t.Fatalf("begin session: %v", err)
	}
	if err := store.SoftDeleteSession(ctx, id); !errors.Is(err, ErrSessionRunning) {
		t.Fatalf("soft delete running = %v, want ErrSessionRunning", err)
	}
	if err := store.UndoDeleteSession(ctx, id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("undo non-deleted = %v, want ErrNotFound", err)
	}
	if err := store.SoftDeleteSession(ctx, 0); !errors.Is(err, ErrNotFound) {
		t.Fatalf("soft delete id 0 = %v, want ErrNotFound", err)
	}
	if err := store.FinishSession(ctx, id, t0.Add(20*time.Minute), nil, StatusCompleted); err != nil {
		t.Fatalf("finish session: %v", err)
	}

	now = t0.Add(30 * time.Minute)
	if err := store.SoftDeleteSession(ctx, id); err != nil {
		t.Fatalf("soft delete finished: %v", err)
	}
	if err := store.SoftDeleteSession(ctx, id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second soft delete = %v, want ErrNotFound", err)
	}
	if err := store.DeleteSession(ctx, id); err != nil {
		t.Fatalf("physical delete after soft delete: %v", err)
	}
	if err := store.UndoDeleteSession(ctx, id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("undo physically deleted = %v, want ErrNotFound", err)
	}
	var count int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM playtime_sessions WHERE id = ?`, id).Scan(&count); err != nil {
		t.Fatalf("count physically deleted session: %v", err)
	}
	if count != 0 {
		t.Fatalf("physical delete left row behind: count=%d", count)
	}
}

func TestReconcileExpiredDeletion(t *testing.T) {
	ctx := t.Context()
	db := dbtest.Open(t)
	now := time.Unix(100, 0)
	s := OpenWithClock(db, func() time.Time { return now })
	id, err := s.BeginSession(ctx, 100, 1234, now, "1.0.0")
	if err != nil {
		t.Fatal(err)
	}
	if err = s.FinishSession(ctx, id, now.Add(time.Minute), nil, StatusCompleted); err != nil {
		t.Fatal(err)
	}
	if err = s.SoftDeleteSession(ctx, id); err != nil {
		t.Fatal(err)
	}
	now = now.Add(UndoWindow)
	if _, err = s.ReconcileRunning(ctx); err != nil {
		t.Fatal(err)
	}
	var count int
	if err = db.QueryRow(ctx, "SELECT COUNT(*) FROM playtime_sessions WHERE id=?", id).Scan(&count); err != nil || count != 0 {
		t.Fatalf("过期记录仍存在 %d %v", count, err)
	}
}

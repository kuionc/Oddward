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

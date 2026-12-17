// SPDX-License-Identifier: GPL-3.0-or-later

package system

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/nerv-base/Oddward/internal/cnlogin/broker"
	"github.com/nerv-base/Oddward/internal/database/dbtest"
	"github.com/nerv-base/Oddward/internal/launcher"
	"github.com/nerv-base/Oddward/internal/launcher/state"
	"github.com/nerv-base/Oddward/internal/process"
)

type trackedSessionFake struct {
	identity process.Identity
	version  string
	release  chan struct{}
	code     uint32
	err      error
	closed   int
}

func (f *trackedSessionFake) Identity() process.Identity { return f.identity }
func (f *trackedSessionFake) InstalledVersion() string   { return f.version }
func (f *trackedSessionFake) Wait(ctx context.Context) (uint32, error) {
	select {
	case <-f.release:
		return f.code, f.err
	case <-ctx.Done():
		return 0, ctx.Err()
	}
}
func (f *trackedSessionFake) Close() error {
	f.closed++
	return nil
}

func TestPlayTimeBackendTracksCleanCrashAndInterruptedSessions(t *testing.T) {
	ctx := context.Background()
	db := dbtest.Open(t)
	loc := time.FixedZone("CST", 8*3600)

	var clockMu sync.Mutex
	cur := time.Date(2026, 12, 16, 18, 0, 0, 0, loc)
	now := func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return cur
	}
	advance := func(d time.Duration) {
		clockMu.Lock()
		cur = cur.Add(d)
		clockMu.Unlock()
	}

	backend, err := newPlayTimeBackend(ctx, db, now, loc, time.Minute)
	if err != nil {
		t.Fatalf("newPlayTimeBackend: %v", err)
	}
	hbTicks := make(chan time.Time)
	backend.newTicker = func(time.Duration) (<-chan time.Time, func()) {
		return hbTicks, func() {}
	}
	sendHeartbeat := func(wantLastSeen time.Time) {
		t.Helper()
		select {
		case hbTicks <- wantLastSeen:
		case <-time.After(2 * time.Second):
			t.Fatal("timed out sending heartbeat tick")
		}
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			sessions, err := backend.store.ListSessions(ctx)
			if err == nil && len(sessions) > 0 && sessions[0].LastSeenAt.Equal(wantLastSeen) {
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for heartbeat persistence at %v", wantLastSeen)
	}

	// 1) Clean exit session with heartbeat and verified identity.
	fake1 := &trackedSessionFake{
		identity: process.Identity{PID: 5100, CreationTime: 880001},
		version:  "0.4.1",
		release:  make(chan struct{}),
		code:     0,
	}
	sess1 := nativeSession{session: backend.trackSession(ctx, fake1)}
	// Drain initial start notification.
	select {
	case <-backend.Changes():
	case <-time.After(time.Second):
		t.Fatal("expected start change notification")
	}

	advance(40 * time.Minute)
	sendHeartbeat(now())

	snap, err := backend.Load(ctx, launcher.PlayTimeQuery{Year: 2026, Month: 12})
	if err != nil {
		t.Fatalf("load running snapshot: %v", err)
	}
	if !snap.Summary.ActiveRunning || snap.Summary.LaunchCount != 1 {
		t.Fatalf("expected active running session, got %+v", snap.Summary)
	}

	advance(20 * time.Minute)
	close(fake1.release)
	if err := sess1.Wait(ctx); err != nil {
		t.Fatalf("clean exit wait: %v", err)
	}
	_ = sess1.Close()

	// 2) Crashing session with non-zero exit code.
	advance(30 * time.Minute)
	fake2 := &trackedSessionFake{
		identity: process.Identity{PID: 5101, CreationTime: 880002},
		version:  "0.4.1",
		release:  make(chan struct{}),
		code:     7,
	}
	sess2 := nativeSession{session: backend.trackSession(ctx, fake2)}
	advance(10 * time.Minute)
	close(fake2.release)
	var exitErr *launcher.GameExitError
	if err := sess2.Wait(ctx); !errors.As(err, &exitErr) || exitErr.Code != 7 {
		t.Fatalf("crash wait err = %v, want GameExitError(7)", err)
	}
	_ = sess2.Close()

	// 3) Unobserved exit must NOT fabricate time after last confirmed heartbeat.
	advance(10 * time.Minute)
	fake3 := &trackedSessionFake{
		identity: process.Identity{PID: 5102, CreationTime: 880003},
		version:  "0.4.1",
		release:  make(chan struct{}),
		err:      broker.ErrUnobserved,
	}
	sess3 := nativeSession{session: backend.trackSession(ctx, fake3)}
	advance(5 * time.Minute)
	sendHeartbeat(now()) // heartbeat confirms +5m
	// Now jump 3 hours and fail with ErrUnobserved: must NOT add the unobserved 3 hours!
	advance(3 * time.Hour)
	close(fake3.release)
	if err := sess3.Wait(ctx); !errors.Is(err, broker.ErrUnobserved) {
		t.Fatalf("unobserved wait err = %v", err)
	}
	_ = sess3.Close()

	snap, err = backend.Load(ctx, launcher.PlayTimeQuery{Year: 2026, Month: 12})
	if err != nil {
		t.Fatalf("load final snapshot: %v", err)
	}
	if snap.Summary.LaunchCount != 3 || snap.Summary.ActiveRunning {
		t.Fatalf("final summary: %+v", snap.Summary)
	}
	// Total must be 60m + 10m + 5m = 75m (not +3h!).
	wantTotal := 75 * time.Minute
	if snap.Summary.TotalDuration != wantTotal {
		t.Fatalf("TotalDuration = %v, want %v", snap.Summary.TotalDuration, wantTotal)
	}
	if snap.Sessions[0].Status != launcher.PlayTimeInterrupted || snap.Sessions[0].Duration != 5*time.Minute {
		t.Fatalf("unobserved session = %+v, want interrupted 5m", snap.Sessions[0])
	}
	if snap.Sessions[1].Status != launcher.PlayTimeCrashed || snap.Sessions[1].ExitCode == nil || *snap.Sessions[1].ExitCode != 7 {
		t.Fatalf("crashed session = %+v", snap.Sessions[1])
	}
	if snap.Sessions[2].Status != launcher.PlayTimeCompleted || snap.Sessions[2].Duration != 60*time.Minute {
		t.Fatalf("completed session = %+v", snap.Sessions[2])
	}

	// Delete one session and export remaining to JSON and CSV.
	if err := backend.Delete(ctx, snap.Sessions[0].ID); err != nil {
		t.Fatalf("delete session: %v", err)
	}
	outDir := t.TempDir()
	jsonPath := filepath.Join(outDir, "playtime.json")
	csvPath := filepath.Join(outDir, "playtime.csv")
	if err := backend.Export(ctx, jsonPath, state.PlayTimeExportJSON); err != nil {
		t.Fatalf("export JSON: %v", err)
	}
	if err := backend.Export(ctx, csvPath, state.PlayTimeExportCSV); err != nil {
		t.Fatalf("export CSV: %v", err)
	}
	for _, p := range []string{jsonPath, csvPath} {
		info, err := os.Stat(p)
		if err != nil || info.Size() == 0 {
			t.Fatalf("exported file %s invalid: err=%v", p, err)
		}
	}
}

func TestPlayTimeBackendCloseFlushesActiveSessionBeforeDBClose(t *testing.T) {
	ctx := context.Background()
	db := dbtest.Open(t)
	loc := time.FixedZone("CST", 8*3600)

	var clockMu sync.Mutex
	cur := time.Date(2026, 12, 16, 20, 0, 0, 0, loc)
	now := func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return cur
	}
	advance := func(d time.Duration) {
		clockMu.Lock()
		cur = cur.Add(d)
		clockMu.Unlock()
	}

	// Long heartbeat so no heartbeat fires before launcher closes.
	backend, err := newPlayTimeBackend(ctx, db, now, loc, time.Hour)
	if err != nil {
		t.Fatalf("newPlayTimeBackend: %v", err)
	}
	fake := &trackedSessionFake{
		identity: process.Identity{PID: 7777, CreationTime: 990001},
		version:  "0.4.2",
		release:  make(chan struct{}),
	}
	sess := nativeSession{session: backend.trackSession(ctx, fake)}
	advance(12*time.Minute + 30*time.Second)

	// Simulate launcher shutdown: backend.Close() runs synchronously before db.Close().
	backend.Close()

	snap, err := backend.Load(ctx, launcher.PlayTimeQuery{Year: 2026, Month: 12})
	if err != nil {
		t.Fatalf("load after Close: %v", err)
	}
	if snap.Summary.ActiveRunning || len(snap.Sessions) != 1 {
		t.Fatalf("unexpected snapshot after Close: %+v", snap.Summary)
	}
	if snap.Sessions[0].Status != launcher.PlayTimeInterrupted || snap.Sessions[0].Duration != 12*time.Minute+30*time.Second {
		t.Fatalf("Close did not flush exact elapsed time before DB close: %+v", snap.Sessions[0])
	}
	close(fake.release)
	_ = sess.Close()
}

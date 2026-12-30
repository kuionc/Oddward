// SPDX-License-Identifier: GPL-3.0-or-later

package system

import (
	"context"
	"errors"
	"runtime"
	"testing"

	"github.com/nerv-base/Oddward/internal/database/dbtest"
)

func newTestLaunchGuard(t *testing.T) *LaunchGuard {
	t.Helper()
	return &LaunchGuard{
		DB: dbtest.Open(t), StateRoot: t.TempDir(),
		processes: func(context.Context) (downloadProcesses, error) { return downloadProcesses{}, nil },
	}
}

func TestLaunchGuardBlocksWithoutDownloadBackend(t *testing.T) {
	// Windows named mutexes are recursive per OS thread. Keep every lock this
	// test acquires in the main goroutine on its own OS thread so contenders on
	// other threads really contend instead of re-entering through the scheduler.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	root := t.TempDir()
	guard := newTestLaunchGuard(t)
	ready := make(chan struct{})
	release := make(chan struct{})
	holderDone := make(chan error, 1)
	go func() {
		// Windows named mutexes are recursive per thread. Hold the first lock on
		// a dedicated OS thread so contention matches separate launcher threads.
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		unlock, err := guard.BeginLaunch(context.Background(), root)
		if err != nil {
			holderDone <- err
			return
		}
		close(ready)
		<-release
		unlock()
		holderDone <- nil
	}()
	<-ready
	if second, err := guard.BeginLaunch(context.Background(), root); !errors.Is(err, errDownloadMutation) {
		if second != nil {
			second()
		}
		close(release)
		<-holderDone
		t.Fatalf("second LaunchGuard lock = %v, want errDownloadMutation", err)
	}
	backend := &GameDownloadBackend{DB: guard.DB, StateRoot: guard.StateRoot}
	if unlock, err := backend.BeginLaunch(context.Background(), root); !errors.Is(err, errDownloadMutation) {
		if unlock != nil {
			unlock()
		}
		close(release)
		<-holderDone
		t.Fatalf("download backend bypassed guard lock: %v", err)
	}
	close(release)
	if err := <-holderDone; err != nil {
		t.Fatal(err)
	}
	unlock, err := guard.BeginLaunch(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	contended := make(chan error, 1)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		release, err := backend.BeginLaunch(context.Background(), root)
		if release != nil {
			release()
		}
		contended <- err
	}()
	if err := <-contended; !errors.Is(err, errDownloadMutation) {
		t.Fatalf("guard lock did not block download backend on another thread: %v", err)
	}
}

func TestLaunchGuardFailsClosedWithoutDatabase(t *testing.T) {
	root := t.TempDir()
	if err := (&LaunchGuard{}).CheckLaunch(context.Background(), root); !errors.Is(err, errLaunchStateUnknown) {
		t.Fatalf("empty guard CheckLaunch = %v, want errLaunchStateUnknown", err)
	}
	var nilGuard *LaunchGuard
	if err := nilGuard.CheckLaunch(context.Background(), root); !errors.Is(err, errLaunchStateUnknown) {
		t.Fatalf("nil guard CheckLaunch = %v, want errLaunchStateUnknown", err)
	}
	if _, err := nilGuard.BeginLaunch(context.Background(), root); !errors.Is(err, errLaunchStateUnknown) {
		t.Fatalf("nil guard BeginLaunch = %v, want errLaunchStateUnknown", err)
	}
	// The failed BeginLaunch must release the mutation lock.
	lock, err := acquireDownloadMutation(root)
	if err != nil {
		t.Fatalf("failed guard retained mutation lock: %v", err)
	}
	_ = lock.Close()
}

func TestLaunchGuardChecksProcessesAndTransactionStatus(t *testing.T) {
	root := t.TempDir()
	guard := newTestLaunchGuard(t)
	guard.processes = func(context.Context) (downloadProcesses, error) {
		return downloadProcesses{}, errors.New("proc unavailable")
	}
	if err := guard.CheckLaunch(context.Background(), root); !errors.Is(err, errDownloadProcessCheck) {
		t.Fatalf("process failure = %v", err)
	}
	guard.processes = func(context.Context) (downloadProcesses, error) {
		return downloadProcesses{official: true}, nil
	}
	if err := guard.CheckLaunch(context.Background(), root); !errors.Is(err, errDownloadOfficial) {
		t.Fatalf("official running = %v", err)
	}
	guard.processes = func(context.Context) (downloadProcesses, error) {
		return downloadProcesses{game: true}, nil
	}
	if err := guard.CheckLaunch(context.Background(), root); !errors.Is(err, errDownloadGame) {
		t.Fatalf("game running = %v", err)
	}
	if got := DownloadErrorMessage(errLaunchStateUnknown); got != "无法确认安装更新状态，已阻止启动" {
		t.Fatalf("state unavailable message = %q", got)
	}
}

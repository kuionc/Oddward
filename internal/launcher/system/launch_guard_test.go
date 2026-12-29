// SPDX-License-Identifier: GPL-3.0-or-later

package system

import (
	"context"
	"errors"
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
	root := t.TempDir()
	guard := newTestLaunchGuard(t)
	first, err := guard.BeginLaunch(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	if second, err := guard.BeginLaunch(context.Background(), root); !errors.Is(err, errDownloadMutation) {
		if second != nil {
			second()
		}
		t.Fatalf("second LaunchGuard lock = %v, want errDownloadMutation", err)
	}
	backend := &GameDownloadBackend{DB: guard.DB, StateRoot: guard.StateRoot}
	if release, err := backend.BeginLaunch(context.Background(), root); !errors.Is(err, errDownloadMutation) {
		if release != nil {
			release()
		}
		t.Fatalf("download backend bypassed guard lock: %v", err)
	}
	first()
	release, err := guard.BeginLaunch(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := backend.BeginLaunch(context.Background(), root); !errors.Is(err, errDownloadMutation) {
		t.Fatalf("guard lock did not block download backend: %v", err)
	}
	release()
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

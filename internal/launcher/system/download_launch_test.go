// SPDX-License-Identifier: GPL-3.0-or-later

package system

import (
	"context"
	"errors"
	"testing"

	"github.com/nerv-base/Oddward/internal/database/dbtest"
)

func TestBeginLaunchHoldsMutationAndPrebuildGuard(t *testing.T) {
	root := t.TempDir()
	backend := &GameDownloadBackend{DB: dbtest.Open(t), StateRoot: t.TempDir()}
	release, err := backend.BeginLaunch(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := acquireDownloadMutation(root); !errors.Is(err, errDownloadMutation) {
		t.Fatalf("nested mutation lock = %v, want errDownloadMutation", err)
	}
	if _, err := backend.BeginLaunch(context.Background(), root); !errors.Is(err, errDownloadGame) {
		t.Fatalf("concurrent launch = %v, want errDownloadGame", err)
	}
	release()
	lock, err := acquireDownloadMutation(root)
	if err != nil {
		t.Fatalf("lock not released after launch preparation: %v", err)
	}
	if err := lock.Close(); err != nil {
		t.Fatal(err)
	}
	release2, err := backend.BeginLaunch(context.Background(), root)
	if err != nil {
		t.Fatalf("prebuild guard not released: %v", err)
	}
	release2()
}

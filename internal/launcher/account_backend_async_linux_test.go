// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package launcher

import (
	"context"
	"testing"
	"time"

	"github.com/nerv-base/Oddward/internal/launcher/state"
)

type blockingAccountBackend struct {
	started chan struct{}
	ctxDone chan struct{}
}

func (b *blockingAccountBackend) SaveAccountStorage(context.Context, string) error { return nil }
func (b *blockingAccountBackend) DetectAccountStorage(ctx context.Context) (state.AccountBackendStatus, error) {
	close(b.started)
	<-ctx.Done()
	close(b.ctxDone)
	return state.AccountBackendStatus{}, ctx.Err()
}

func TestAccountBackendProbeDoesNotBlockDispatchAndSaveCancelsIt(t *testing.T) {
	m := state.InitialNormal()
	m.Page, m.SettingsSection = state.LauncherSettings, state.SettingsProton
	shell := NewShell(m)
	t.Cleanup(shell.Dispose)
	backend := &blockingAccountBackend{started: make(chan struct{}), ctxDone: make(chan struct{})}
	shell.AccountStorageBackend = backend
	start := time.Now()
	shell.Dispatch(state.Event{Kind: state.AccountBackendDetect})
	if time.Since(start) > 200*time.Millisecond {
		t.Fatal("starting an account backend probe blocked the UI thread")
	}
	select {
	case <-backend.started:
	case <-time.After(2 * time.Second):
		t.Fatal("probe did not start asynchronously")
	}
	if !shell.Model.Proton.Account.Detecting {
		t.Fatal("detect state not set")
	}
	// Saving a new choice must cancel the old probe and invalidate its token.
	shell.Dispatch(state.Event{Kind: state.AccountBackendApply, AccountBackend: "bitwarden"})
	select {
	case <-backend.ctxDone:
	case <-time.After(2 * time.Second):
		t.Fatal("save did not cancel in-flight probe context")
	}
	if shell.Model.Proton.Account.Detecting || shell.Model.Proton.Account.DetectRequest == 0 {
		t.Fatalf("save did not invalidate detect state: %+v", shell.Model.Proton.Account)
	}
}

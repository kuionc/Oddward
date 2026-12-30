// SPDX-License-Identifier: GPL-3.0-or-later

package launcher

import (
	"context"
	"runtime"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nerv-base/Oddward/internal/launcher/state"
)

func TestHomeAccountsReloadDiscardsStaleRead(t *testing.T) {
	shell := NewShell(state.InitialNormal())
	t.Cleanup(shell.Dispose)
	firstStarted := make(chan struct{})
	firstReturned := make(chan struct{})
	releaseFirst := make(chan struct{})
	var calls atomic.Int32
	shell.HomeAccounts = func(context.Context, uint64) ([]state.SavedAccount, string, error) {
		if calls.Add(1) == 1 {
			close(firstStarted)
			<-releaseFirst
			close(firstReturned)
			return []state.SavedAccount{{ID: "stale", Label: "旧账号"}}, "stale", nil
		}
		return []state.SavedAccount{{ID: "fresh", Label: "新账号"}}, "fresh", nil
	}
	shell.Dispatch(state.Event{Kind: state.HomeAccountsLoad})
	<-firstStarted
	shell.Dispatch(state.Event{Kind: state.HomeAccountsLoad})
	waitFor := func() {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for {
			shell.syncHomeAccounts()
			if shell.Model.HomeAccounts.Count == 1 && shell.Model.HomeAccounts.Current == "fresh" {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("fresh home accounts not delivered: %+v", shell.Model.HomeAccounts)
			}
			runtime.Gosched()
			time.Sleep(time.Millisecond)
		}
	}
	waitFor()

	close(releaseFirst)
	<-firstReturned
	deadline := time.Now().Add(2 * time.Second)
	for len(shell.accountOut) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("stale home account read was not delivered to the UI queue")
		}
		runtime.Gosched()
		time.Sleep(time.Millisecond)
	}
	shell.syncHomeAccounts()
	if shell.Model.HomeAccounts.Count != 1 || shell.Model.HomeAccounts.Current != "fresh" ||
		shell.Model.HomeAccounts.Accounts[0].ID != "fresh" {
		t.Fatalf("stale home account read overwrote fresh list: %+v", shell.Model.HomeAccounts)
	}
}

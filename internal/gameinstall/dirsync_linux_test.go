//go:build linux

// SPDX-License-Identifier: GPL-3.0-or-later

package gameinstall

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nerv-base/Oddward/internal/database/dbtest"
)

func withSyncDirHook(t *testing.T, hook func(string) error) {
	t.Helper()
	prev := testSyncDirHook
	testSyncDirHook = hook
	t.Cleanup(func() { testSyncDirHook = prev })
}

func TestStateWriteSyncsDirectoryEntryAndPropagatesFailure(t *testing.T) {
	s := newStore(t, dbtest.Open(t), t.TempDir())
	fail := errors.New("synthetic dir sync failure")
	var synced []string
	withSyncDirHook(t, func(rel string) error {
		synced = append(synced, rel)
		if rel == "install-key" {
			return fail
		}
		return nil
	})
	if err := s.stateWrite("install-key/state.json", map[string]string{"v": "1"}, nil); !errors.Is(err, fail) {
		t.Fatalf("stateWrite error = %v, want dir sync failure", err)
	}
	found := false
	for _, rel := range synced {
		if rel == "install-key" {
			found = true
		}
	}
	if !found {
		t.Fatalf("stateWrite did not sync target directory: %v", synced)
	}
	// The file may already have been renamed before its directory sync failed;
	// a retry without the injected failure must succeed.
	testSyncDirHook = nil
	if err := s.stateWrite("install-key/state.json", map[string]string{"v": "2"}, nil); err != nil {
		t.Fatalf("stateWrite retry failed: %v", err)
	}
}

func TestTxnCommitJournalSyncFailureLeavesInstallUntouched(t *testing.T) {
	s, in, old := txnFixture(t)
	fail := errors.New("synthetic journal dir sync failure")
	failed := false
	withSyncDirHook(t, func(rel string) error {
		if !failed && strings.HasSuffix(rel, "/txn") {
			failed = true
			return fail
		}
		return nil
	})
	if _, err := s.Commit(context.Background(), in); !errors.Is(err, fail) {
		t.Fatalf("Commit error = %v, want journal dir sync failure", err)
	}
	if !failed {
		t.Fatal("journal directory sync was not invoked")
	}
	txnAssertOld(t, in.Root)
	record, err := s.ReadInstall(in.Root)
	if err != nil || record.Version != old.Version {
		t.Fatalf("install record changed before journal durability: %+v %v", record, err)
	}
}

func TestTxnCommitInstallSyncFailureRecoversBeforePublish(t *testing.T) {
	s, in, old := txnFixture(t)
	fail := errors.New("synthetic install parent sync failure")
	failed := false
	withSyncDirHook(t, func(rel string) error {
		if !failed && strings.HasSuffix(rel, "Client/WindowsNoEditor") {
			failed = true
			return fail
		}
		return nil
	})
	if _, err := s.Commit(context.Background(), in); !errors.Is(err, fail) {
		t.Fatalf("Commit error = %v, want install parent sync failure", err)
	}
	if !failed {
		t.Fatal("install parent directory sync was not invoked")
	}
	record, err := s.ReadInstall(in.Root)
	if err != nil || record.Version != old.Version || record.TxnID != old.TxnID {
		t.Fatalf("install record published before directory sync: %+v %v", record, err)
	}
	testSyncDirHook = nil
	status, err := s.Recover(context.Background(), in.Root, in.WorkRoot, in.Guard)
	if err != nil || status.LaunchBlocked {
		t.Fatalf("Recover after sync failure = %+v %v", status, err)
	}
	txnAssertOld(t, in.Root)
}

func TestTxnCommitBackupSyncFailureRecovers(t *testing.T) {
	s, in, old := txnFixture(t)
	fail := errors.New("synthetic backup dir sync failure")
	failed := false
	withSyncDirHook(t, func(rel string) error {
		if !failed && strings.HasSuffix(rel, "/backup") {
			failed = true
			return fail
		}
		return nil
	})
	if _, err := s.Commit(context.Background(), in); !errors.Is(err, fail) {
		t.Fatalf("Commit error = %v, want backup dir sync failure", err)
	}
	if !failed {
		t.Fatal("backup directory sync was not invoked")
	}
	record, err := s.ReadInstall(in.Root)
	if err != nil || record.Version != old.Version {
		t.Fatalf("install record published despite backup sync failure: %+v %v", record, err)
	}
	testSyncDirHook = nil
	if status, err := s.Recover(context.Background(), in.Root, in.WorkRoot, in.Guard); err != nil || status.LaunchBlocked {
		t.Fatalf("Recover after backup sync failure = %+v %v", status, err)
	}
	txnAssertOld(t, in.Root)
}

func txnFixtureWithExpiredSubdir(t *testing.T) (*Store, TxnInput, InstallRecord, string, string) {
	t.Helper()
	s, in, old := txnFixture(t)
	const expired = "Client/WindowsNoEditor/HT/Content/Paks/expired-only/expired.pak"
	txnPut(t, in.Root, expired, "old-expired")
	old.Targets = append(old.Targets, txnTarget(expired, "old-expired"))
	old.VerifiedTargets = len(old.Targets)
	if err := s.writeInstall(context.Background(), old); err != nil {
		t.Fatal(err)
	}
	return s, in, old, "Client/WindowsNoEditor/HT/Content/Paks/expired-only", expired
}

func TestTxnCommitSyncsPruneOnlyParentBeforePublish(t *testing.T) {
	s, in, _, parent, expired := txnFixtureWithExpiredSubdir(t)
	var synced []string
	withSyncDirHook(t, func(rel string) error {
		synced = append(synced, rel)
		return nil
	})
	if _, err := s.Commit(context.Background(), in); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, rel := range synced {
		if rel == parent {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("prune-only parent %q was not synced before publish: %v", parent, synced)
	}
	if _, err := os.Stat(filepath.Join(in.Root, filepath.FromSlash(expired))); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expired file survived commit: %v", err)
	}
}

func TestTxnCommitPruneParentSyncFailureKeepsRecordUnpublished(t *testing.T) {
	s, in, old, parent, expired := txnFixtureWithExpiredSubdir(t)
	fail := errors.New("synthetic prune parent sync failure")
	failed := false
	withSyncDirHook(t, func(rel string) error {
		if !failed && rel == parent {
			failed = true
			return fail
		}
		return nil
	})
	if _, err := s.Commit(context.Background(), in); !errors.Is(err, fail) {
		t.Fatalf("Commit error = %v, want prune parent sync failure", err)
	}
	if !failed {
		t.Fatalf("prune-only parent %q sync was not invoked", parent)
	}
	record, err := s.ReadInstall(in.Root)
	if err != nil || record.Version != old.Version || record.TxnID != old.TxnID {
		t.Fatalf("install record published before prune parent sync: %+v %v", record, err)
	}
	if got := txnRead(t, in.Root, expired); got != "old-expired" {
		t.Fatalf("expired file not restored after sync failure: %q", got)
	}
}

func TestTxnRecoverRollbackSyncFailureKeepsJournalForRetry(t *testing.T) {
	s, in, old := txnFixture(t)
	crash := errors.New("synthetic abrupt stop")
	in.Checkpoint = func(point string) error {
		if point == "after-first-placement" {
			return crash
		}
		return nil
	}
	if _, err := s.Commit(context.Background(), in); !errors.Is(err, crash) {
		t.Fatalf("Commit error = %v, want crash checkpoint", err)
	}
	fail := errors.New("synthetic rollback install sync failure")
	failed := false
	withSyncDirHook(t, func(rel string) error {
		if !failed && rel == "Client/WindowsNoEditor" {
			failed = true
			return fail
		}
		return nil
	})
	status, err := s.Recover(context.Background(), in.Root, in.WorkRoot, in.Guard)
	if !errors.Is(err, fail) {
		t.Fatalf("Recover error = %v, want rollback install sync failure", err)
	}
	if !failed {
		t.Fatal("rollback install parent sync was not invoked")
	}
	if !status.LaunchBlocked || status.Action == "rolled_back" {
		t.Fatalf("sync failure reported rollback success: %+v", status)
	}
	journals, readErr := s.txnReadActive(in.Root, in.WorkRoot)
	if readErr != nil || len(journals) != 1 {
		t.Fatalf("journal not retained after rollback sync failure: len=%d err=%v", len(journals), readErr)
	}
	status, statusErr := s.TransactionStatus(context.Background(), in.Root, in.WorkRoot)
	if statusErr != nil || !status.LaunchBlocked {
		t.Fatalf("TransactionStatus after rollback sync failure = %+v %v", status, statusErr)
	}
	testSyncDirHook = nil
	status, err = s.Recover(context.Background(), in.Root, in.WorkRoot, in.Guard)
	if err != nil || status.LaunchBlocked || status.Action != "rolled_back" {
		t.Fatalf("Recover retry after sync failure = %+v %v", status, err)
	}
	record, err := s.ReadInstall(in.Root)
	if err != nil || record.TxnID != old.TxnID || record.Version != old.Version {
		t.Fatalf("rollback changed install record: %+v %v", record, err)
	}
	txnAssertOld(t, in.Root)
}

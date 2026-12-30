//go:build linux

// SPDX-License-Identifier: GPL-3.0-or-later
package gameinstall

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestTxnResumeJournalSaveFailurePreservesMetadataPlan(t *testing.T) {
	s, in, old := txnFixture(t)
	in.Checkpoint = func(point string) error {
		if point == "after-staged" {
			return errors.New("synthetic stop after staging")
		}
		return nil
	}
	if _, err := s.Commit(context.Background(), in); err == nil {
		t.Fatal("commit did not stop after staging")
	}
	plan := filepath.Join(in.WorkRoot, "txn", in.TxnID, "official-metadata.json")
	if _, err := os.Stat(plan); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("plan unexpectedly present before resume metadata write: %v", err)
	}
	key, err := InstallKey(in.Root)
	if err != nil {
		t.Fatal(err)
	}
	fail := errors.New("synthetic resume journal dir sync failure")
	failed := false
	withSyncDirHook(t, func(rel string) error {
		if !failed && rel == key+"/txn" {
			failed = true
			return fail
		}
		return nil
	})
	in.Checkpoint = nil
	in.OfficialMetadata = txnSmallMetadata(in)
	if _, err := s.Commit(context.Background(), in); !errors.Is(err, fail) {
		t.Fatalf("resume Commit error = %v, want journal sync failure", err)
	}
	if !failed {
		t.Fatal("resume journal directory sync was not invoked")
	}
	if _, err := os.Stat(plan); err != nil {
		t.Fatalf("plan referenced by journal was removed after journal save failure: %v", err)
	}
	testSyncDirHook = nil
	status, err := s.ResumeCommit(context.Background(), in.Root, in.WorkRoot, in.Guard, in.FreeBytes, in.RequiredFreeBytes)
	if err != nil || !status.Published || status.LaunchBlocked {
		t.Fatalf("resume after journal save failure = %+v, %v", status, err)
	}
	txnAssertNew(t, in.Root)
	rec, err := s.ReadInstall(in.Root)
	if err != nil || rec.Version == old.Version {
		t.Fatalf("install not published after retry: %+v, %v", rec, err)
	}
}

func TestTxnInitialMetadataPlanSyncFailureCleansUnreferencedPlan(t *testing.T) {
	s, in, _ := txnFixture(t)
	in.OfficialMetadata = txnSmallMetadata(in)
	fail := errors.New("synthetic plan dir sync failure")
	failed := false
	withSyncDirHook(t, func(rel string) error {
		if !failed && rel == "txn/"+in.TxnID {
			failed = true
			return fail
		}
		return nil
	})
	if _, err := s.Commit(context.Background(), in); !errors.Is(err, fail) {
		t.Fatalf("initial Commit error = %v, want plan dir sync failure", err)
	}
	if !failed {
		t.Fatal("metadata plan directory sync was not invoked")
	}
	txnAssertOld(t, in.Root)
	if _, err := os.Stat(filepath.Join(in.WorkRoot, "txn", in.TxnID)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unreferenced plan or transaction dir survived failed initial write: %v", err)
	}
	key, err := InstallKey(in.Root)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(s.stateRoot, key, "txn", in.TxnID+".json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("journal written despite metadata plan write failure: %v", err)
	}
	testSyncDirHook = nil
	if _, err := s.Commit(context.Background(), in); err != nil {
		t.Fatalf("retry after failed initial metadata plan write: %v", err)
	}
	txnAssertNew(t, in.Root)
}

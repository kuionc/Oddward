// SPDX-License-Identifier: GPL-3.0-or-later
package gameinstall

import (
	"context"
	"crypto/md5"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nerv-base/Oddward/internal/database/dbtest"
	"github.com/nerv-base/Oddward/internal/gamelayout"
	"github.com/nerv-base/Oddward/internal/gameres"
)

func txnRewriteJournalSchema(t *testing.T, s *Store, in TxnInput, mutate func(map[string]any)) {
	t.Helper()
	key, err := InstallKey(in.Root)
	if err != nil {
		t.Fatal(err)
	}
	name := filepath.Join(s.stateRoot, key, "txn", in.TxnID+".json")
	data, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	mutate(doc)
	data, err = json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, data, 0600); err != nil {
		t.Fatal(err)
	}
}

func txnSmallMetadata(in TxnInput) *OfficialMetadataUpdate {
	return &OfficialMetadataUpdate{
		Layout:   gamelayout.Flat,
		Branch:   in.Candidate.Branch,
		Config:   gameres.Config{ResVersion: in.Candidate.Version, ListHash: in.Candidate.ListHash},
		Manifest: gameres.ResList{Version: in.Candidate.Version},
	}
}

func TestTxnLegacyStagedUpdateJournalRollsBackInsteadOfResume(t *testing.T) {
	for _, action := range []string{"resume", "recover"} {
		t.Run(action, func(t *testing.T) {
			s, in, old := txnFixture(t)
			in.OfficialMetadata = txnSmallMetadata(in)
			in.Checkpoint = func(point string) error {
				if point == "after-staged" {
					return errors.New("synthetic stop after staging")
				}
				return nil
			}
			if _, err := s.Commit(context.Background(), in); err == nil {
				t.Fatal("commit did not stop after staging")
			}
			txnRewriteJournalSchema(t, s, in, func(doc map[string]any) { doc["schema"] = 2 })
			var status RecoveryStatus
			var err error
			if action == "resume" {
				status, err = s.ResumeCommit(context.Background(), in.Root, in.WorkRoot, in.Guard, in.FreeBytes, in.RequiredFreeBytes)
			} else {
				status, err = s.Recover(context.Background(), in.Root, in.WorkRoot, in.Guard)
			}
			if err != nil || status.LaunchBlocked || status.Action != "rolled_back" {
				t.Fatalf("%s legacy journal = %+v, %v; want rolled_back and unblocked", action, status, err)
			}
			txnAssertOld(t, in.Root)
			rec, err := s.ReadInstall(in.Root)
			if err != nil || rec.Version != old.Version || rec.TxnID != old.TxnID {
				t.Fatalf("install after legacy rollback = %+v, %v; want %+v", rec, err, old)
			}
			if _, err := os.Stat(filepath.Join(in.WorkRoot, "txn", in.TxnID)); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("legacy transaction directory survived rollback: %v", err)
			}
			st, err := s.TransactionStatus(context.Background(), in.Root, in.WorkRoot)
			if err != nil || st.LaunchBlocked {
				t.Fatalf("status after legacy rollback = %+v, %v", st, err)
			}
		})
	}
}

func TestTxnLegacyStagedCrossLayoutJournalRollsBack(t *testing.T) {
	for _, action := range []string{"resume", "recover"} {
		t.Run(action, func(t *testing.T) {
			s, in, obsolete := txnCrossLayoutFixture(t, "fhd", "hd")
			in.Checkpoint = func(point string) error {
				if point == "after-staged" {
					return errors.New("synthetic stop after staging")
				}
				return nil
			}
			if _, err := s.Commit(context.Background(), in); err == nil {
				t.Fatal("cross-layout commit did not stop after staging")
			}
			txnRewriteJournalSchema(t, s, in, func(doc map[string]any) { doc["schema"] = 2 })
			var status RecoveryStatus
			var err error
			if action == "resume" {
				status, err = s.ResumeCommit(context.Background(), in.Root, in.WorkRoot, in.Guard, in.FreeBytes, in.RequiredFreeBytes)
			} else {
				status, err = s.Recover(context.Background(), in.Root, in.WorkRoot, in.Guard)
			}
			if err != nil || status.LaunchBlocked || status.Action != "rolled_back" {
				t.Fatalf("%s legacy cross-layout journal = %+v, %v; want rolled_back and unblocked", action, status, err)
			}
			for _, check := range []struct{ path, want string }{
				{crossLayoutTarget("fhd", "main.pak", "").Path, "old-fhd-main"},
				{crossLayoutTarget("hd", "main.pak", "").Path, "old-hd-main"},
				{obsolete.Path, "old-hd-obsolete"},
			} {
				data, err := os.ReadFile(filepath.Join(in.Root, filepath.FromSlash(check.path)))
				if err != nil || string(data) != check.want {
					t.Fatalf("%s = %q, %v; want %q", check.path, data, err, check.want)
				}
			}
			rec, err := s.ReadInstall(in.Root)
			if err != nil || rec.Branch != "PC_160_FHD" || rec.Version != "1.6.10" {
				t.Fatalf("record after legacy cross-layout rollback = %+v, %v", rec, err)
			}
			st, err := s.TransactionStatus(context.Background(), in.Root, in.WorkRoot)
			if err != nil || st.LaunchBlocked {
				t.Fatalf("status after legacy cross-layout rollback = %+v, %v", st, err)
			}
		})
	}
}

func TestTxnLargeOfficialMetadataFailsBeforeStagingAndLeavesNoOrphans(t *testing.T) {
	s, in, _ := txnFixture(t)
	started := false
	in.OnCommitStart = func() error {
		started = true
		return nil
	}
	meta := txnSmallMetadata(in)
	meta.XML = gameres.ManifestXML{ResList: []byte(strings.Repeat("x", txnMetadataPlanMaxBytes/4*3+1))}
	in.OfficialMetadata = meta
	if _, err := s.Commit(context.Background(), in); !errors.Is(err, ErrInvalidState) {
		t.Fatalf("oversized metadata Commit = %v, want ErrInvalidState", err)
	}
	if started {
		t.Fatal("OnCommitStart ran before metadata size validation")
	}
	txnAssertOld(t, in.Root)
	for _, name := range []string{"a", "b", "c"} {
		if got := txnRead(t, in.WorkRoot, "cache/blobs/"+name); got != "new-"+name {
			t.Fatalf("cache blob %s moved or changed: %q", name, got)
		}
	}
	txnPath := filepath.Join(in.WorkRoot, "txn", in.TxnID)
	if _, err := os.Stat(txnPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("failed oversized metadata left transaction directory: %v", err)
	}
	key, err := InstallKey(in.Root)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(s.stateRoot, key, "txn", in.TxnID+".json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("failed oversized metadata left journal: %v", err)
	}
}

func TestTxnMetadataPlanAllowsPayloadBeyondJournalStateLimit(t *testing.T) {
	s, in, _ := txnFixture(t)
	meta := txnSmallMetadata(in)
	meta.XML = gameres.ManifestXML{ResList: []byte(strings.Repeat("x", stateMaxBytes))}
	in.OfficialMetadata = meta
	in.Checkpoint = func(point string) error {
		if point == "after-staged" {
			return errors.New("synthetic stop after staging")
		}
		return nil
	}
	if _, err := s.Commit(context.Background(), in); err == nil {
		t.Fatal("commit did not stop after staging")
	}
	in.Checkpoint = nil
	status, err := s.ResumeCommit(context.Background(), in.Root, in.WorkRoot, in.Guard, in.FreeBytes, in.RequiredFreeBytes)
	if err != nil || !status.Published || status.LaunchBlocked {
		t.Fatalf("resume metadata plan larger than state limit = %+v, %v", status, err)
	}
	txnAssertNew(t, in.Root)
	if _, err := os.Stat(filepath.Join(in.WorkRoot, "txn", in.TxnID)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("transaction directory or metadata plan survived cleanup: %v", err)
	}
}

func TestTxnMetadataPlanMissingOrCorruptRollsBackOnResumeOrRecover(t *testing.T) {
	cases := []string{"missing", "corrupt", "journal-digest", "candidate-invalid"}
	for _, tc := range cases {
		for _, action := range []string{"resume", "recover"} {
			t.Run(tc+"/"+action, func(t *testing.T) {
				s, in, old := txnFixture(t)
				in.OfficialMetadata = txnSmallMetadata(in)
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
				data, err := os.ReadFile(plan)
				if err != nil {
					t.Fatalf("metadata plan missing after staged commit: %v", err)
				}
				switch tc {
				case "missing":
					if err := os.Remove(plan); err != nil {
						t.Fatal(err)
					}
				case "corrupt":
					if err := os.WriteFile(plan, []byte(`{"schema":1,"digest":"bad","update":{}}`), 0600); err != nil {
						t.Fatal(err)
					}
				case "journal-digest":
					if len(filepath.Base(plan)) == 0 || len(data) == 0 {
						t.Fatal("empty plan")
					}
					txnRewriteJournalSchema(t, s, in, func(doc map[string]any) {
						doc["officialMetadataDigest"] = strings.Repeat("0", 64)
					})
				case "candidate-invalid":
					workRoot, err := os.OpenRoot(in.WorkRoot)
					if err != nil {
						t.Fatal(err)
					}
					bad := txnSmallMetadata(in)
					bad.Branch = "PC_OTHER"
					digest, werr := txnWriteMetadataPlan(workRoot, &txnJournal{TxnID: in.TxnID}, bad)
					workRoot.Close()
					if werr != nil {
						t.Fatal(werr)
					}
					txnRewriteJournalSchema(t, s, in, func(doc map[string]any) {
						doc["officialMetadataDigest"] = digest
					})
				}
				var status RecoveryStatus
				if action == "resume" {
					status, err = s.ResumeCommit(context.Background(), in.Root, in.WorkRoot, in.Guard, in.FreeBytes, in.RequiredFreeBytes)
				} else {
					status, err = s.Recover(context.Background(), in.Root, in.WorkRoot, in.Guard)
				}
				if err != nil || status.LaunchBlocked || status.Action != "rolled_back" {
					t.Fatalf("%s with %s plan = %+v, %v; want rolled_back and unblocked", action, tc, status, err)
				}
				txnAssertOld(t, in.Root)
				rec, err := s.ReadInstall(in.Root)
				if err != nil || rec.Version != old.Version || rec.TxnID != old.TxnID {
					t.Fatalf("install changed after failed %s: %+v, %v", action, rec, err)
				}
				if _, err := os.Stat(filepath.Join(in.WorkRoot, "txn", in.TxnID)); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("transaction directory survived rollback: %v", err)
				}
				st, err := s.TransactionStatus(context.Background(), in.Root, in.WorkRoot)
				if err != nil || st.LaunchBlocked {
					t.Fatalf("status after rollback = %+v, %v; want unblocked", st, err)
				}
				if status, err := s.Recover(context.Background(), in.Root, in.WorkRoot, in.Guard); err != nil || status.LaunchBlocked {
					t.Fatalf("second recovery = %+v, %v; want unblocked no-op", status, err)
				}
				txnAssertOld(t, in.Root)
			})
		}
	}
}

func TestTxnFreshInstallRejectsOfficialMetadataWithoutBootstrap(t *testing.T) {
	root := filepath.Join(t.TempDir(), "fresh")
	work := filepath.Join(root, ".oddward")
	if err := os.MkdirAll(work, 0700); err != nil {
		t.Fatal(err)
	}
	s := newStore(t, dbtest.Open(t), t.TempDir())
	key, err := InstallKey(root)
	if err != nil {
		t.Fatal(err)
	}
	target := txnTarget("data.bin", "new-data")
	candidate := InstallRecord{Schema: 2, Root: root, InstallKey: key, Mode: "fresh", State: "installing", Branch: "PC_150", Version: "1.0", ListHash: fmt.Sprintf("%x", md5.Sum([]byte("list"))), VerifyCoverage: "none", CreatedAt: time.Now().UTC(), Targets: []InstallTarget{target}}
	txnPut(t, work, "cache/data", "new-data")
	in := TxnInput{
		Root: root, WorkRoot: work, TxnID: "fresh-transaction", Candidate: candidate,
		Files:     []TxnFile{{Path: target.Path, MD5: target.MD5, Size: target.Size, Source: "cache/data"}},
		Guard:     func(context.Context) error { return nil },
		FreeBytes: func(context.Context) (int64, error) { return 1 << 20, nil },
	}
	in.OfficialMetadata = txnSmallMetadata(in)
	if _, err := s.Commit(context.Background(), in); !errors.Is(err, ErrInvalidState) {
		t.Fatalf("fresh install with OfficialMetadata = %v, want ErrInvalidState", err)
	}
	if _, err := os.Stat(filepath.Join(root, "data.bin")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("rejected fresh install wrote target file: %v", err)
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() != ".oddward" {
			t.Fatalf("fresh rejected commit left file %q", e.Name())
		}
	}
	if _, err := os.Stat(work); err != nil {
		t.Fatalf("work root damaged: %v", err)
	}
}

func TestTxnMetadataPlanPrepareFailureLeavesNoJournalOrPlan(t *testing.T) {
	s, in, old := txnFixture(t)
	in.OfficialMetadata = txnSmallMetadata(in)
	txnPut(t, in.WorkRoot, "cache/blobs/a", "tampered-a")
	if _, err := s.Commit(context.Background(), in); err == nil {
		t.Fatal("commit with tampered candidate succeeded")
	}
	txnAssertOld(t, in.Root)
	if _, err := os.Stat(filepath.Join(in.WorkRoot, "txn", in.TxnID)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("failed prepare left transaction directory: %v", err)
	}
	key, err := InstallKey(in.Root)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(s.stateRoot, key, "txn", in.TxnID+".json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("failed prepare left journal: %v", err)
	}
	txnPut(t, in.WorkRoot, "cache/blobs/a", "new-a")
	if _, err := s.Commit(context.Background(), in); err != nil {
		t.Fatalf("retry after prepare failure: %v", err)
	}
	txnAssertNew(t, in.Root)
	rec, err := s.ReadInstall(in.Root)
	if err != nil || rec.Version == old.Version {
		t.Fatalf("retry did not publish: %+v, %v", rec, err)
	}
}

func TestTxnMetadataPlanResumeAppliesAndCleanupRemovesPlan(t *testing.T) {
	s, in, _ := txnFixture(t)
	in.OfficialMetadata = txnSmallMetadata(in)
	in.Checkpoint = func(point string) error {
		if point == "after-staged" {
			return errors.New("synthetic stop after staging")
		}
		return nil
	}
	if _, err := s.Commit(context.Background(), in); err == nil {
		t.Fatal("commit did not stop after staging")
	}
	in.Checkpoint = nil
	status, err := s.ResumeCommit(context.Background(), in.Root, in.WorkRoot, in.Guard, in.FreeBytes, in.RequiredFreeBytes)
	if err != nil || !status.Published || status.LaunchBlocked {
		t.Fatalf("resume staged metadata plan = %+v, %v", status, err)
	}
	txnAssertNew(t, in.Root)
	if _, err := os.Stat(filepath.Join(in.WorkRoot, "txn", in.TxnID)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("transaction directory or metadata plan survived cleanup: %v", err)
	}
}

// SPDX-License-Identifier: GPL-3.0-or-later
package gameinstall

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestTxnRollbackCleanupFailureCanRecoverAgain(t *testing.T) {
	for _, allReuse := range []bool{false, true} {
		name := "staged"
		if allReuse {
			name = "all-reuse"
		}
		t.Run(name, func(t *testing.T) {
			s, in, old := txnFixture(t)
			metaRel := "NTELauncher/ResFilesM/1289/PatcherConfig/PatcherConfig.json"
			oldMeta := `{"branchName":"old"}`
			newMeta := `{"branchName":"new"}`
			txnPut(t, in.Root, metaRel, oldMeta)
			if allReuse {
				in.Files = nil
				in.Candidate.Targets = append([]InstallTarget(nil), old.Targets...)
				for _, target := range old.Targets {
					in.Files = append(in.Files, TxnFile{Path: target.Path, MD5: target.MD5, Size: target.Size})
				}
			}
			in.SnapshotOfficialMetadata = true
			in.BeforePublish = func(context.Context) error {
				txnPut(t, in.Root, metaRel, newMeta)
				return nil
			}
			crash := errors.New("synthetic stop")
			hit := false
			in.Checkpoint = func(point string) error {
				if point == "before-install-rename" {
					hit = true
					return crash
				}
				return nil
			}
			if _, err := s.Commit(context.Background(), in); !errors.Is(err, crash) || !hit {
				t.Fatalf("Commit = %v hit=%v, want checkpoint stop", err, hit)
			}
			if got := txnRead(t, in.Root, metaRel); got != newMeta {
				t.Fatalf("metadata before rollback = %q, want %q", got, newMeta)
			}
			txnDirPath := filepath.Join(in.WorkRoot, "txn", in.TxnID)
			release := blockPathForRemoval(t, txnDirPath)
			status, err := s.Recover(context.Background(), in.Root, in.WorkRoot, in.Guard)
			if err == nil || !status.LaunchBlocked {
				release()
				t.Fatalf("first rollback with blocked final cleanup = %+v, %v; want blocked error", status, err)
			}
			if _, statErr := os.Stat(filepath.Join(txnDirPath, "metadata")); !errors.Is(statErr, os.ErrNotExist) {
				release()
				t.Fatalf("metadata backup should already be gone before final cleanup failure: %v", statErr)
			}
			release()
			status, err = s.Recover(context.Background(), in.Root, in.WorkRoot, in.Guard)
			if err != nil || status.LaunchBlocked {
				t.Fatalf("second rollback cleanup = %+v, %v; want unblocked", status, err)
			}
			if got := txnRead(t, in.Root, metaRel); got != oldMeta {
				t.Fatalf("metadata after rollback = %q, want %q", got, oldMeta)
			}
			rec, err := s.ReadInstall(in.Root)
			if err != nil || rec.Version != old.Version || rec.TxnID != old.TxnID {
				t.Fatalf("install record after rollback = %+v, %v; want %+v", rec, err, old)
			}
			txnAssertOld(t, in.Root)
		})
	}
}

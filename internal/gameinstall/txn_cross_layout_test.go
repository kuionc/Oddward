// SPDX-License-Identifier: GPL-3.0-or-later
package gameinstall

import (
	"context"
	"crypto/md5"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/nerv-base/Oddward/internal/database/dbtest"
)

func crossLayoutTarget(layout, name, data string) InstallTarget {
	path := layout + "/Client/WindowsNoEditor/HT/Content/Paks/" + name
	return InstallTarget{Path: path, MD5: fmt.Sprintf("%x", md5.Sum([]byte(data))), Size: int64(len(data))}
}

func crossLayoutPut(t *testing.T, root, rel, data string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
}

func txnCrossLayoutFixture(t *testing.T, from, to string) (*Store, TxnInput, InstallTarget) {
	t.Helper()
	root := filepath.Join(t.TempDir(), "game")
	work := filepath.Join(root, ".oddward")
	if err := os.MkdirAll(work, 0700); err != nil {
		t.Fatal(err)
	}
	s := newStore(t, dbtest.Open(t), t.TempDir())
	key, err := InstallKey(root)
	if err != nil {
		t.Fatal(err)
	}
	fromBranch := map[string]string{"fhd": "PC_160_FHD", "hd": "PC_160_HD"}[from]
	toBranch := map[string]string{"fhd": "PC_160_FHD", "hd": "PC_160_HD"}[to]
	baseMain := crossLayoutTarget(from, "main.pak", "old-"+from+"-main")
	oldTargetMain := crossLayoutTarget(to, "main.pak", "old-"+to+"-main")
	obsolete := crossLayoutTarget(to, "obsolete.pak", "old-"+to+"-obsolete")
	crossLayoutPut(t, root, baseMain.Path, "old-"+from+"-main")
	crossLayoutPut(t, root, oldTargetMain.Path, "old-"+to+"-main")
	crossLayoutPut(t, root, obsolete.Path, "old-"+to+"-obsolete")

	base := InstallRecord{
		Schema: 2, Root: root, InstallKey: key, Mode: "adopted", State: "ready",
		Branch: fromBranch, Version: "1.6.10",
		ListHash: fmt.Sprintf("%x", md5.Sum([]byte("base list"))), ManifestDigest: fmt.Sprintf("%x", md5.Sum([]byte("base list"))),
		TxnID: "base-transaction", VerifyCoverage: "full", VerifiedTargets: 1, CreatedAt: time.Now().UTC(),
		Targets: []InstallTarget{baseMain},
	}
	if err := s.writeInstall(context.Background(), base); err != nil {
		t.Fatal(err)
	}
	base, err = s.ReadInstall(root)
	if err != nil {
		t.Fatal(err)
	}
	newTarget := crossLayoutTarget(to, "main.pak", "new-"+to+"-main")
	crossLayoutPut(t, work, "cache/blobs/main", "new-"+to+"-main")
	candidate := base
	candidate.Branch = toBranch
	candidate.Version = "1.6.11"
	candidate.ListHash = fmt.Sprintf("%x", md5.Sum([]byte("candidate list")))
	candidate.ManifestDigest = candidate.ListHash
	candidate.Targets = []InstallTarget{newTarget}
	in := TxnInput{
		Root: root, WorkRoot: work, TxnID: "switch-transaction", Candidate: candidate,
		TargetBaseline: []InstallTarget{oldTargetMain, obsolete},
		Files:          []TxnFile{{Path: newTarget.Path, MD5: newTarget.MD5, Size: newTarget.Size, Source: "cache/blobs/main", Origin: "full"}},
		Guard:          func(context.Context) error { return nil },
		FreeBytes:      func(context.Context) (int64, error) { return 1 << 30, nil },
	}
	return s, in, obsolete
}

func TestTxnCrossLayoutPruneInterruptRecovers(t *testing.T) {
	for _, pair := range [][2]string{{"fhd", "hd"}, {"hd", "fhd"}} {
		t.Run(pair[0]+"-to-"+pair[1], func(t *testing.T) {
			s, in, obsolete := txnCrossLayoutFixture(t, pair[0], pair[1])
			crash := errors.New("synthetic abrupt stop")
			hit := false
			in.Checkpoint = func(point string) error {
				if point == "after-prune-rename" {
					hit = true
					return crash
				}
				return nil
			}
			if _, err := s.Commit(context.Background(), in); !errors.Is(err, crash) || !hit {
				t.Fatalf("commit did not stop at after-prune-rename: hit=%v err=%v", hit, err)
			}
			status, err := s.TransactionStatus(context.Background(), in.Root, in.WorkRoot)
			if err != nil {
				t.Fatalf("TransactionStatus after interrupted cross-layout prune: %v", err)
			}
			if !status.LaunchBlocked {
				t.Fatalf("interrupted cross-layout prune not launch blocked: %+v", status)
			}
			status, err = s.Recover(context.Background(), in.Root, in.WorkRoot, in.Guard)
			if err != nil {
				t.Fatalf("Recover after interrupted cross-layout prune: %v", err)
			}
			if status.Action != "rolled_back" || status.LaunchBlocked {
				t.Fatalf("recovery status = %+v", status)
			}
			for _, check := range []struct{ path, want string }{
				{crossLayoutTarget(pair[0], "main.pak", "").Path, "old-" + pair[0] + "-main"},
				{crossLayoutTarget(pair[1], "main.pak", "").Path, "old-" + pair[1] + "-main"},
				{obsolete.Path, "old-" + pair[1] + "-obsolete"},
			} {
				data, err := os.ReadFile(filepath.Join(in.Root, filepath.FromSlash(check.path)))
				if err != nil {
					t.Fatalf("rollback did not preserve %s: %v", check.path, err)
				}
				if got := string(data); got != check.want {
					t.Fatalf("%s = %q, want %q", check.path, got, check.want)
				}
			}
			record, err := s.ReadInstall(in.Root)
			if err != nil {
				t.Fatal(err)
			}
			wantBranch := map[string]string{"fhd": "PC_160_FHD", "hd": "PC_160_HD"}[pair[0]]
			if record.Branch != wantBranch || record.Version != "1.6.10" {
				t.Fatalf("rollback changed install record: %+v", record)
			}
		})
	}
}

func TestTxnCrossLayoutPruneCommitPreservesSourceLayout(t *testing.T) {
	for _, pair := range [][2]string{{"fhd", "hd"}, {"hd", "fhd"}} {
		t.Run(pair[0]+"-to-"+pair[1], func(t *testing.T) {
			s, in, obsolete := txnCrossLayoutFixture(t, pair[0], pair[1])
			if _, err := s.Commit(context.Background(), in); err != nil {
				t.Fatalf("cross-layout commit: %v", err)
			}
			if data, err := os.ReadFile(filepath.Join(in.Root, filepath.FromSlash(obsolete.Path))); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("obsolete target file survived commit: %v %q", err, data)
			}
			for _, check := range []struct{ path, want string }{
				{crossLayoutTarget(pair[0], "main.pak", "").Path, "old-" + pair[0] + "-main"},
				{crossLayoutTarget(pair[1], "main.pak", "").Path, "new-" + pair[1] + "-main"},
			} {
				data, err := os.ReadFile(filepath.Join(in.Root, filepath.FromSlash(check.path)))
				if err != nil {
					t.Fatalf("commit missing %s: %v", check.path, err)
				}
				if got := string(data); got != check.want {
					t.Fatalf("%s = %q, want %q", check.path, got, check.want)
				}
			}
			record, err := s.ReadInstall(in.Root)
			if err != nil {
				t.Fatal(err)
			}
			wantBranch := map[string]string{"fhd": "PC_160_FHD", "hd": "PC_160_HD"}[pair[1]]
			if record.Branch != wantBranch || record.Version != "1.6.11" {
				t.Fatalf("commit did not publish target layout: %+v", record)
			}
		})
	}
}

func TestTxnCrossLayoutPruneRecoveryAtCheckpoints(t *testing.T) {
	for _, pair := range [][2]string{{"fhd", "hd"}, {"hd", "fhd"}} {
		for _, point := range []string{"after-prune-rename", "after-all-backups", "after-all-placements"} {
			t.Run(pair[0]+"-to-"+pair[1]+"/"+point, func(t *testing.T) {
				s, in, obsolete := txnCrossLayoutFixture(t, pair[0], pair[1])
				crash := errors.New("synthetic abrupt stop")
				in.Checkpoint = func(p string) error {
					if p == point {
						return crash
					}
					return nil
				}
				if _, err := s.Commit(context.Background(), in); !errors.Is(err, crash) {
					t.Fatalf("Commit error = %v, want crash", err)
				}
				status, err := s.TransactionStatus(context.Background(), in.Root, in.WorkRoot)
				if err != nil || !status.LaunchBlocked {
					t.Fatalf("TransactionStatus = %+v %v", status, err)
				}
				status, err = s.Recover(context.Background(), in.Root, in.WorkRoot, in.Guard)
				if err != nil || status.LaunchBlocked || status.Action != "rolled_back" {
					t.Fatalf("Recover = %+v %v", status, err)
				}
				for _, check := range []struct{ path, want string }{
					{crossLayoutTarget(pair[0], "main.pak", "").Path, "old-" + pair[0] + "-main"},
					{crossLayoutTarget(pair[1], "main.pak", "").Path, "old-" + pair[1] + "-main"},
					{obsolete.Path, "old-" + pair[1] + "-obsolete"},
				} {
					data, err := os.ReadFile(filepath.Join(in.Root, filepath.FromSlash(check.path)))
					if err != nil || string(data) != check.want {
						t.Fatalf("%s = %q %v, want %q", check.path, data, err, check.want)
					}
				}
			})
		}
		t.Run(pair[0]+"-to-"+pair[1]+"/published", func(t *testing.T) {
			s, in, obsolete := txnCrossLayoutFixture(t, pair[0], pair[1])
			crash := errors.New("synthetic abrupt stop")
			in.Checkpoint = func(p string) error {
				if p == "after-install-rename" {
					return crash
				}
				return nil
			}
			if _, err := s.Commit(context.Background(), in); !errors.Is(err, crash) {
				t.Fatalf("Commit error = %v, want crash", err)
			}
			if _, err := s.Recover(context.Background(), in.Root, in.WorkRoot, in.Guard); err != nil {
				t.Fatalf("Recover published cross-layout transaction: %v", err)
			}
			if _, err := os.Stat(filepath.Join(in.Root, filepath.FromSlash(obsolete.Path))); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("obsolete file survived published recovery: %v", err)
			}
			wantBranch := map[string]string{"fhd": "PC_160_FHD", "hd": "PC_160_HD"}[pair[1]]
			record, err := s.ReadInstall(in.Root)
			if err != nil || record.Branch != wantBranch || record.Version != "1.6.11" {
				t.Fatalf("published record = %+v %v", record, err)
			}
		})
	}
}

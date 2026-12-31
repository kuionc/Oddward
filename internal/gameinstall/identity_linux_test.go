// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package gameinstall

import (
	"context"
	"crypto/md5"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
)

func linuxTestIDParts(t *testing.T, id string) (uint64, uint64) {
	t.Helper()
	var dev, ino uint64
	if _, err := fmt.Sscanf(id, "%016x:%016x", &dev, &ino); err != nil || len(id) != 33 || id[16] != ':' {
		t.Fatalf("unexpected linux file ID %q: %v", id, err)
	}
	return dev, ino
}

func setInstallRootFileID(t *testing.T, s *Store, key, id string) {
	t.Helper()
	if err := s.db.Tx(context.Background(), func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE install_records SET root_file_id = ? WHERE install_key = ?`, id, key)
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

func TestPersistedFileIDMatchLinux(t *testing.T) {
	const dev, ino = 0x37, 0x1416d4e
	same := formatLinuxFileID(dev, ino)
	for _, tc := range []struct {
		name            string
		stored, current string
		want            bool
	}{
		{"identical", same, same, true},
		{"device renumbered", formatLinuxFileID(dev, ino), formatLinuxFileID(dev+2, ino), true},
		{"same device different inode", same, formatLinuxFileID(dev, ino+1), false},
		{"different device and inode", same, formatLinuxFileID(dev+1, ino+1), false},
		{"empty stored", "", same, false},
		{"empty current", same, "", false},
		{"unknown both", "unknown", "unknown", false},
		{"malformed stored", "37:1416d4e", same, false},
		{"malformed current", same, "not-a-file-id", false},
		{"non hex", strings.Repeat("z", 16) + ":" + strings.Repeat("0", 15) + "1", same, false},
		{"zero inode", same, formatLinuxFileID(dev, 0), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := persistedFileIDMatch(tc.stored, tc.current); got != tc.want {
				t.Fatalf("persistedFileIDMatch(%q, %q) = %v, want %v", tc.stored, tc.current, got, tc.want)
			}
		})
	}
}

func TestReadInstallAcceptsBtrfsDeviceRenumbering(t *testing.T) {
	root, _ := adoptFixture(t)
	s := adoptStore(t)
	ctx := context.Background()
	if _, err := s.AdoptQuick(ctx, root, nil); err != nil {
		t.Fatal(err)
	}
	record, err := s.ReadInstall(root)
	if err != nil {
		t.Fatal(err)
	}
	dev, ino := linuxTestIDParts(t, record.RootFileID)

	// A record saved before a reboot keeps the inode but its anonymous Btrfs
	// device number differs from the currently mounted filesystem.
	oldDev := formatLinuxFileID(dev+1, ino)
	setInstallRootFileID(t, s, record.InstallKey, oldDev)
	got, err := s.ReadInstall(root)
	if err != nil {
		t.Fatalf("same inode with different device rejected: %v", err)
	}
	if got.RootFileID != oldDev {
		t.Fatalf("root file ID = %q, want stored %q", got.RootFileID, oldDev)
	}

	// A different inode is a different directory and must still fail closed.
	setInstallRootFileID(t, s, record.InstallKey, formatLinuxFileID(dev, ino+1))
	if _, err := s.ReadInstall(root); !errors.Is(err, ErrStaleState) {
		t.Fatalf("different inode: got %v, want ErrStaleState", err)
	}

	// Malformed persisted identities must not match either. Empty and "unknown"
	// stay on the legacy path that skips the root identity check.
	for _, id := range []string{"not-a-file-id", strings.Repeat("0", 16) + ":"} {
		setInstallRootFileID(t, s, record.InstallKey, id)
		if _, err := s.ReadInstall(root); !errors.Is(err, ErrStaleState) {
			t.Fatalf("malformed root ID %q: got %v, want ErrStaleState", id, err)
		}
	}
}

func TestVerifyEntryAcceptsBtrfsDeviceRenumbering(t *testing.T) {
	root, _ := adoptFixture(t)
	r, err := os.OpenRoot(root)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	target := InstallTarget{
		Path: "Client/WindowsNoEditor/HT/Content/Paks/a.pak",
		MD5:  fmt.Sprintf("%x", md5.Sum([]byte("correct first"))),
		Size: int64(len("correct first")),
	}
	f, err := r.Open(target.Path)
	if err != nil {
		t.Fatal(err)
	}
	size, mtime, id, err := verifyFingerprint(f)
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	if size != target.Size {
		t.Fatalf("fixture size = %d", size)
	}
	entry := verifyEntry{Path: target.Path, MD5: target.MD5, Size: size, Mtime: mtime, FileID: id, Source: "verify"}
	dev, ino := linuxTestIDParts(t, id)

	entry.FileID = formatLinuxFileID(dev+1, ino)
	if !verifyMatches(r, target, entry) {
		t.Fatal("verify entry rejected after device renumbering")
	}
	entry.FileID = formatLinuxFileID(dev, ino+1)
	if verifyMatches(r, target, entry) {
		t.Fatal("verify entry matched a different inode")
	}
	for _, bad := range []string{"", "unknown", "garbage"} {
		entry.FileID = bad
		if verifyMatches(r, target, entry) {
			t.Fatalf("verify entry matched malformed file ID %q", bad)
		}
	}
}

func TestTxnSeedVerifyLedgerAcceptsBtrfsDeviceRenumbering(t *testing.T) {
	root, _ := adoptFixture(t)
	s := adoptStore(t)
	ctx := context.Background()
	if _, err := s.AdoptQuick(ctx, root, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.VerifyInstallation(ctx, root, nil); err != nil {
		t.Fatal(err)
	}
	record, err := s.ReadInstall(root)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := s.verifyRead(record)
	if err != nil {
		t.Fatal(err)
	}
	path := "Client/WindowsNoEditor/HT/Content/Paks/a.pak"
	var stored verifyEntry
	for _, e := range doc.Entries {
		if e.Path == path {
			stored = e
			break
		}
	}
	if stored.FileID == "" {
		t.Fatal("missing verify entry for fixture file")
	}
	dev, ino := linuxTestIDParts(t, stored.FileID)

	doc.Entries = []verifyEntry{stored}
	doc.Entries[0].FileID = formatLinuxFileID(dev+1, ino)
	if err := s.stateWrite(record.InstallKey+"/verify.json", doc, nil); err != nil {
		t.Fatal(err)
	}
	ir, err := os.OpenRoot(root)
	if err != nil {
		t.Fatal(err)
	}
	defer ir.Close()
	ledger := s.txnSeedVerifyLedger(ir, record)
	st, err := txnStatStamp(ir, path)
	if err != nil {
		t.Fatal(err)
	}
	if md5Hex, ok := ledger.get(st); !ok || md5Hex != stored.MD5 {
		t.Fatalf("verify ledger did not reuse entry across device renumbering: ok=%v md5=%q", ok, md5Hex)
	}

	doc.Entries[0].FileID = formatLinuxFileID(dev, ino+1)
	if err := s.stateWrite(record.InstallKey+"/verify.json", doc, nil); err != nil {
		t.Fatal(err)
	}
	ledger = s.txnSeedVerifyLedger(ir, record)
	if md5Hex, ok := ledger.get(st); ok {
		t.Fatalf("verify ledger accepted different inode: md5=%q", md5Hex)
	}
}

// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package accounts

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/nerv-base/Oddward/internal/database/dbtest"
)

func TestLinuxAccountFilesAreOwnerOnly(t *testing.T) {
	s, dir, _ := newTestStore(t)
	info, err := os.Lstat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o700 {
		t.Fatalf("account directory mode = %o, want 700", info.Mode().Perm())
	}
	a := mustSave(t, s, "A", sampleSecret(1))
	for _, path := range []string{recordPath(dir, a.ID), filepath.Join(dir, "last.json"), filepath.Join(dir, "mirrors.json")} {
		info, err := os.Lstat(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Fatalf("%s mode = %o, want 600", path, info.Mode().Perm())
		}
	}
}

func TestLinuxAccountsRejectSymlinkedDirectoryAndHardLinkedRecord(t *testing.T) {
	db := dbtest.Open(t)
	base := t.TempDir()
	outside := filepath.Join(base, "outside")
	if err := os.Mkdir(outside, 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(base, "accounts")
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(db, link, newFakeProtector(t)); !errors.Is(err, ErrUnsafePath) {
		t.Fatalf("Open(symlink) = %v, want ErrUnsafePath", err)
	}

	s, dir, _ := newTestStore(t)
	a := mustSave(t, s, "A", sampleSecret(2))
	record := recordPath(dir, a.ID)
	extra := record + ".link"
	if err := os.Link(record, extra); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Unlock(a.ID); err != nil {
		// Unlock reads the database row, not the mirror.
		t.Logf("Unlock with hard-linked mirror: %v", err)
	}
	var st syscall.Stat_t
	if err := syscall.Stat(record, &st); err != nil {
		t.Fatal(err)
	}
	if st.Nlink != 2 {
		t.Fatalf("test fixture link count = %d", st.Nlink)
	}
	if _, _, err := s.List(); err != nil {
		t.Fatalf("List with hard-linked mirror: %v", err)
	}
	// ImportLegacy reads mirrors through openRegular and must refuse the hard
	// link rather than trusting a file another path can mutate.
	if err := s.ImportLegacy(t.Context()); err == nil {
		t.Fatal("ImportLegacy accepted a hard-linked mirror")
	}
	if err := s.Remove(a.ID); !errors.Is(err, ErrUnsafePath) {
		t.Fatalf("Remove with hard-linked mirror = %v, want ErrUnsafePath", err)
	}
}

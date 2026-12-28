// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package database_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/nerv-base/Oddward/internal/database"
)

func TestOpenLinuxCreatesPrivateDirectoryAndFiles(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "private")
	path := filepath.Join(dir, database.FileName)
	db, err := database.Open(context.Background(), database.Options{Path: path, NoBackup: true})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(context.Background(), "INSERT INTO app_meta(key, value) VALUES('k', 'v')"); err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o700 || !info.IsDir() {
		t.Fatalf("database directory mode = %o, want 700", info.Mode().Perm())
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) == 0 {
		t.Fatal("database directory is empty")
	}
	for _, entry := range entries {
		info, err := os.Lstat(filepath.Join(dir, entry.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Fatalf("%s mode = %o, want 600", entry.Name(), info.Mode().Perm())
		}
	}
}

func TestOpenLinuxRejectsSymlinkAncestorAndHardLinkedDatabase(t *testing.T) {
	base := t.TempDir()
	real := filepath.Join(base, "real")
	if err := os.Mkdir(real, 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(base, "link")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	if _, err := database.Open(context.Background(), database.Options{Path: filepath.Join(link, database.FileName), NoBackup: true}); !errors.Is(err, database.ErrUnsafePath) {
		t.Fatalf("symlinked ancestor = %v, want ErrUnsafePath", err)
	}
	if _, err := os.Stat(filepath.Join(real, database.FileName)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("database was created through symlink: %v", err)
	}

	dir := filepath.Join(base, "hard")
	db, err := database.Open(context.Background(), database.Options{Path: filepath.Join(dir, database.FileName), NoBackup: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(filepath.Join(dir, database.FileName), filepath.Join(dir, "other.db")); err != nil {
		t.Fatal(err)
	}
	if _, err := database.Open(context.Background(), database.Options{Path: filepath.Join(dir, database.FileName), NoBackup: true}); !errors.Is(err, database.ErrUnsafePath) {
		t.Fatalf("hard-linked database = %v, want ErrUnsafePath", err)
	}
}

func TestLinuxLockIsPrivateAndRejectsSymlink(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "locks")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "upgrade.lock")
	lock, err := database.AcquireLock(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("lock mode = %o, want 600", info.Mode().Perm())
	}
	if err := lock.Release(); err != nil {
		t.Fatal(err)
	}
	real := filepath.Join(dir, "real.lock")
	if err := os.WriteFile(real, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link.lock")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	if _, err := database.AcquireLock(context.Background(), link); !errors.Is(err, database.ErrUnsafePath) {
		t.Fatalf("symlinked lock = %v, want ErrUnsafePath", err)
	}
}

func TestWriteMirrorLinuxRejectsUnsafeTargets(t *testing.T) {
	dir := t.TempDir()
	data := []byte(`{"version":6}`)

	symlink := filepath.Join(dir, "symlink.json")
	target := filepath.Join(dir, "target.json")
	if err := os.WriteFile(target, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, symlink); err != nil {
		t.Fatal(err)
	}
	if err := database.WriteMirror(symlink, data); !errors.Is(err, database.ErrUnsafePath) {
		t.Fatalf("WriteMirror(symlink) = %v, want ErrUnsafePath", err)
	}
	if got, _ := os.ReadFile(target); string(got) != "keep" {
		t.Fatalf("symlink target was modified: %q", got)
	}

	hard := filepath.Join(dir, "hard.json")
	source := filepath.Join(dir, "source.json")
	if err := os.WriteFile(source, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(source, hard); err != nil {
		t.Fatal(err)
	}
	if err := database.WriteMirror(hard, data); !errors.Is(err, database.ErrUnsafePath) {
		t.Fatalf("WriteMirror(hard link) = %v, want ErrUnsafePath", err)
	}

	readOnly := filepath.Join(dir, "readonly.json")
	if err := os.WriteFile(readOnly, data, 0o400); err != nil {
		t.Fatal(err)
	}
	if err := database.WriteMirror(readOnly, []byte(`{"version":7}`)); !errors.Is(err, os.ErrPermission) {
		t.Fatalf("WriteMirror(read-only) = %v, want ErrPermission", err)
	}
	if got, _ := os.ReadFile(readOnly); string(got) != string(data) {
		t.Fatalf("read-only mirror was modified: %q", got)
	}
}

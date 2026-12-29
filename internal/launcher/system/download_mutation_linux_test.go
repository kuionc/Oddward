//go:build linux

// SPDX-License-Identifier: GPL-3.0-or-later

package system

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/nerv-base/Oddward/internal/gameinstall"
)

func isolateMutationLockEnv(t *testing.T) string {
	t.Helper()
	state := t.TempDir()
	t.Setenv("XDG_RUNTIME_DIR", "")
	t.Setenv("XDG_STATE_HOME", state)
	return state
}

func TestDownloadMutationLockIgnoresTMPDIR(t *testing.T) {
	state := isolateMutationLockEnv(t)
	tmpA := filepath.Join(t.TempDir(), "tmp-a")
	tmpB := filepath.Join(t.TempDir(), "tmp-b")
	for _, dir := range []string{tmpA, tmpB} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("TMPDIR", tmpA)
	root := t.TempDir()
	lock, err := acquireDownloadMutation(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", tmpB)
	if second, err := acquireDownloadMutation(root); !errors.Is(err, errDownloadMutation) {
		_ = second.Close()
		t.Fatalf("lock acquired with different TMPDIR: %v", err)
	}
	otherRoot := t.TempDir()
	other, err := acquireDownloadMutation(otherRoot)
	if err != nil {
		t.Fatalf("distinct root lock failed: %v", err)
	}
	_ = other.Close()
	if err := lock.Close(); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", tmpA)
	again, err := acquireDownloadMutation(root)
	if err != nil {
		t.Fatalf("reacquire after release failed: %v", err)
	}
	_ = again.Close()
	entriesA, _ := os.ReadDir(tmpA)
	entriesB, _ := os.ReadDir(tmpB)
	if len(entriesA) != 0 || len(entriesB) != 0 {
		t.Fatalf("mutation lock leaked into TMPDIR: %v %v", entriesA, entriesB)
	}
	key, err := gameinstall.InstallKey(root)
	if err != nil {
		t.Fatal(err)
	}
	lockPath := filepath.Join(state, "oddward", "locks", "mutation-"+itoaUID()+"-"+key+".lock")
	if _, err := os.Stat(lockPath); err != nil {
		t.Fatalf("expected stable lock file %s: %v", lockPath, err)
	}
}

func itoaUID() string {
	return strconv.Itoa(os.Getuid())
}

func TestDownloadMutationLockRejectsSymlinkDirectoryAndFile(t *testing.T) {
	base := t.TempDir()
	if err := os.MkdirAll(filepath.Join(base, "oddward"), 0o700); err != nil {
		t.Fatal(err)
	}
	real := t.TempDir()
	if err := os.Symlink(real, filepath.Join(base, "oddward", "locks")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_RUNTIME_DIR", "")
	t.Setenv("XDG_STATE_HOME", base)
	if lock, err := acquireDownloadMutation(t.TempDir()); !errors.Is(err, errDownloadMutation) {
		_ = lock.Close()
		t.Fatalf("symlink lock directory accepted: %v", err)
	}

	base2 := t.TempDir()
	lockDir := filepath.Join(base2, "oddward", "locks")
	if err := os.MkdirAll(lockDir, 0o700); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	key, err := gameinstall.InstallKey(root)
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "target")
	if err := os.WriteFile(target, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(lockDir, "mutation-"+itoaUID()+"-"+key+".lock")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_STATE_HOME", base2)
	if lock, err := acquireDownloadMutation(root); !errors.Is(err, errDownloadMutation) {
		_ = lock.Close()
		t.Fatalf("symlink lock file accepted: %v", err)
	}
}

func TestDownloadMutationLockFailsClosedWithoutStableDirectory(t *testing.T) {
	tmp := t.TempDir()
	link := filepath.Join(t.TempDir(), "runtime-link")
	if err := os.Symlink(tmp, link); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", t.TempDir())
	t.Setenv("XDG_RUNTIME_DIR", link)
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	if lock, err := acquireDownloadMutation(t.TempDir()); !errors.Is(err, errDownloadMutation) {
		_ = lock.Close()
		t.Fatalf("unsafe XDG_RUNTIME_DIR accepted: %v", err)
	}
	entries, _ := os.ReadDir(tmp)
	if len(entries) != 0 {
		t.Fatalf("unexpected lock write in TMPDIR: %v", entries)
	}
}

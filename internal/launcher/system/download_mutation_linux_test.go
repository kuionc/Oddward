//go:build linux

// SPDX-License-Identifier: GPL-3.0-or-later

package system

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestDownloadMutationLockIgnoresProcessEnvironment(t *testing.T) {
	root := t.TempDir()
	other := t.TempDir()
	lock, err := acquireDownloadMutation(root)
	if err != nil {
		t.Fatal(err)
	}
	for i, env := range []map[string]string{
		{"XDG_STATE_HOME": t.TempDir(), "HOME": t.TempDir(), "XDG_RUNTIME_DIR": t.TempDir(), "TMPDIR": t.TempDir()},
		{"XDG_STATE_HOME": "", "HOME": "", "XDG_RUNTIME_DIR": "", "TMPDIR": ""},
		{"XDG_STATE_HOME": t.TempDir(), "HOME": t.TempDir(), "XDG_RUNTIME_DIR": "", "TMPDIR": other},
	} {
		for key, value := range env {
			t.Setenv(key, value)
		}
		if second, err := acquireDownloadMutation(root); !errors.Is(err, errDownloadMutation) {
			_ = second.Close()
			t.Fatalf("case %d acquired a second lock for the same install: %v", i, err)
		}
		distinct, err := acquireDownloadMutation(t.TempDir())
		if err != nil {
			t.Fatalf("case %d distinct install lock failed: %v", i, err)
		}
		_ = distinct.Close()
	}
	if err := lock.Close(); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	again, err := acquireDownloadMutation(root)
	if err != nil {
		t.Fatalf("reacquire after release failed: %v", err)
	}
	_ = again.Close()
}

func TestDownloadMutationLockAnchorsToCanonicalRoot(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "real")
	if err := os.Mkdir(root, 0o700); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(base, "alias")
	if err := os.Symlink(root, alias); err != nil {
		t.Fatal(err)
	}
	lock, err := acquireDownloadMutation(root)
	if err != nil {
		t.Fatal(err)
	}
	second, err := acquireDownloadMutation(alias)
	if !errors.Is(err, errDownloadMutation) {
		_ = second.Close()
		t.Fatalf("symlink alias acquired a second lock: %v", err)
	}
	_ = lock.Close()
	aliasLock, err := acquireDownloadMutation(alias)
	if err != nil {
		t.Fatalf("alias could not acquire after release: %v", err)
	}
	_ = aliasLock.Close()
	entries, _ := os.ReadDir(root)
	if len(entries) != 0 {
		t.Fatalf("directory lock created files inside install root: %v", entries)
	}
}

func TestDownloadMutationLockFailsClosedWithoutUsableRoot(t *testing.T) {
	if lock, err := acquireDownloadMutation(filepath.Join(t.TempDir(), "missing")); !errors.Is(err, errDownloadMutation) {
		_ = lock.Close()
		t.Fatalf("missing root accepted: %v", err)
	}
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if lock, err := acquireDownloadMutation(file); !errors.Is(err, errDownloadMutation) {
		_ = lock.Close()
		t.Fatalf("regular file root accepted: %v", err)
	}
}

//go:build linux

// SPDX-License-Identifier: GPL-3.0-or-later

package gameinstall

import (
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// testSyncDirHook injects directory fsync failures from Linux durability tests.
var testSyncDirHook func(rel string) error

// syncRootDirectory flushes the directory entry table for rel (relative to
// root, slash separated; "." is the root itself). Windows keeps its existing
// Win32 durability semantics and uses a no-op implementation.
func syncRootDirectory(root *os.Root, rel string) error {
	rel = filepath.ToSlash(filepath.Clean(filepath.FromSlash(rel)))
	if rel == "" {
		rel = "."
	}
	if rel != "." {
		if err := txnSafe(root, rel, false); err != nil {
			return err
		}
	}
	if testSyncDirHook != nil {
		if err := testSyncDirHook(rel); err != nil {
			return err
		}
	}
	f, err := root.Open(rel)
	if err != nil {
		return err
	}
	info, statErr := f.Stat()
	if statErr != nil {
		_ = f.Close()
		return statErr
	}
	if !info.IsDir() {
		_ = f.Close()
		return ErrUnsafeTarget
	}
	return errors.Join(f.Sync(), f.Close())
}

func syncRootDirectories(root *os.Root, dirs map[string]bool) error {
	if len(dirs) == 0 {
		return nil
	}
	keys := make([]string, 0, len(dirs))
	for dir := range dirs {
		keys = append(keys, dir)
	}
	sort.Strings(keys)
	seen := map[string]bool{}
	for _, dir := range keys {
		dir = filepath.ToSlash(filepath.Clean(filepath.FromSlash(dir)))
		if dir == "" {
			dir = "."
		}
		if seen[dir] {
			continue
		}
		seen[dir] = true
		if err := syncRootDirectory(root, dir); err != nil {
			return err
		}
	}
	return nil
}

func addSyncDirAncestors(dirs map[string]bool, rel string) {
	rel = filepath.ToSlash(filepath.Clean(filepath.FromSlash(rel)))
	for {
		if rel == "" || rel == "." {
			dirs["."] = true
			return
		}
		dirs[rel] = true
		parent := filepath.ToSlash(filepath.Dir(rel))
		if parent == rel {
			dirs["."] = true
			return
		}
		rel = parent
	}
}

func addSyncDirParent(dirs map[string]bool, rel string) {
	rel = filepath.ToSlash(filepath.Clean(filepath.FromSlash(rel)))
	if rel == "" || rel == "." {
		dirs["."] = true
		return
	}
	parent := filepath.ToSlash(filepath.Dir(rel))
	if parent == "" || parent == "." {
		dirs["."] = true
		return
	}
	dirs[parent] = true
}

// syncInstallParents flushes every directory containing placed or pruned files
// and created parent directories before the SQLite ready record is published or
// a rolled-back journal is cleared.
func syncInstallParents(root *os.Root, j *txnJournal) error {
	dirs := map[string]bool{}
	for _, e := range j.Files {
		if e.Reuse {
			continue
		}
		addSyncDirParent(dirs, e.Path)
	}
	for _, created := range j.CreatedDirs {
		if strings.TrimSpace(created) == "" {
			continue
		}
		addSyncDirAncestors(dirs, created)
		addSyncDirParent(dirs, created)
	}
	// Rollback removes CreatedDirs before syncing, so compute the set from the
	// directories that actually exist now. This keeps repeated recovery
	// idempotent instead of failing on parents that the rollback itself removed.
	existing := make(map[string]bool, len(dirs))
	for dir := range dirs {
		clean := filepath.ToSlash(filepath.Clean(filepath.FromSlash(dir)))
		if clean == "" {
			clean = "."
		}
		if clean != "." {
			if err := txnSafe(root, clean, false); err != nil {
				if errors.Is(err, os.ErrNotExist) {
					continue
				}
				return err
			}
		}
		info, err := root.Stat(clean)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil || !info.IsDir() {
			return ErrUnsafeTarget
		}
		existing[clean] = true
	}
	return syncRootDirectories(root, existing)
}

// syncTxnBackupDirs flushes backup/pruned directory entries before new files
// are placed or the installation record is published.
func syncTxnBackupDirs(work *os.Root, j *txnJournal) error {
	dirs := map[string]bool{}
	addSyncDirAncestors(dirs, txnDir(j)+"/backup")
	addSyncDirAncestors(dirs, txnDir(j)+"/pruned")
	// Syncing txn/<id>/backup is sufficient for file entries; include parents
	// up to the txn directory but not the entire work root.
	delete(dirs, ".")
	return syncRootDirectories(work, dirs)
}

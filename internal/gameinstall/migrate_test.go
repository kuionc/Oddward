//go:build windows

// SPDX-License-Identifier: GPL-3.0-or-later
package gameinstall

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestMigrationInterruptedPublication(t *testing.T) {
	for _, damage := range []bool{false, true} {
		t.Run(map[bool]string{true: "damaged", false: "resume"}[damage], func(t *testing.T) {
			store := adoptStore(t)
			source, _ := adoptFixture(t)
			target := t.TempDir()
			if err := store.BeginMigration(source, target); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(filepath.Join(target, ".oddward"), 0700); err != nil {
				t.Fatal(err)
			}
			space := func(string) (int64, error) { return 1 << 30, nil }
			stop := errors.New("发布前中断")
			if err := store.CopyMigration(t.Context(), source, target, space, nil, func() error { return stop }); !errors.Is(err, stop) {
				t.Fatal(err)
			}
			j, err := store.migrationJournal(source, target)
			if err != nil {
				t.Fatal(err)
			}
			j.Publishing = true
			if err := store.stateWrite(migrationName(target), j, nil); err != nil {
				t.Fatal(err)
			}
			stage := filepath.Join(target, ".oddward", "migrate-"+j.Token)
			if err := os.Rename(filepath.Join(stage, "NTELauncher"), filepath.Join(target, "NTELauncher")); err != nil {
				t.Fatal(err)
			}
			pak := "Client/WindowsNoEditor/HT/Content/Paks/a.pak"
			if damage {
				adoptPut(t, stage, pak, []byte("corrupt first"))
			}
			restarted := newStore(t, store.db, store.stateRoot)
			err = restarted.CopyMigration(t.Context(), source, target, space, nil, func() error { return nil })
			if damage {
				if !errors.Is(err, ErrStaleState) {
					t.Fatalf("损坏副本 %v", err)
				}
				if _, err := os.Stat(filepath.Join(target, "Client")); !errors.Is(err, os.ErrNotExist) {
					t.Fatal("损坏副本已发布")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			old, err := os.Stat(filepath.Join(source, pak))
			if err != nil {
				t.Fatal(err)
			}
			copied, err := os.Stat(filepath.Join(target, pak))
			if err != nil || os.SameFile(old, copied) {
				t.Fatalf("独立副本 %v", err)
			}
		})
	}
}

func TestMigrationRejectsNestedRoots(t *testing.T) {
	source, target, storage := t.TempDir(), t.TempDir(), t.TempDir()
	if err := CheckMigrationRoots(source, target, storage); err != nil {
		t.Fatal(err)
	}
	for _, child := range []string{source, filepath.Join(source, "new"), filepath.Join(storage, "new")} {
		// 目录选择器只返回已存在的目录。
		if err := os.MkdirAll(child, 0700); err != nil {
			t.Fatal(err)
		}
		if err := CheckMigrationRoots(source, child, storage); !errors.Is(err, ErrUnsafeTarget) {
			t.Fatalf("未阻止目录重叠 %s: %v", child, err)
		}
	}
}

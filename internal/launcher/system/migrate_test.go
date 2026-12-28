// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package system

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/nerv-base/Oddward/internal/database"
	"github.com/nerv-base/Oddward/internal/launchsettings"
)

func migrationFixture(t *testing.T) (*GameDownloadBackend, string, string) {
	t.Helper()
	dir := t.TempDir()
	db, err := database.Open(t.Context(), database.Options{Path: filepath.Join(dir, "oddward.db"), NoBackup: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	settings, err := launchsettings.NewStore(db, filepath.Join(dir, "launcher-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	b := &GameDownloadBackend{DB: db, StateRoot: dir, Settings: settings, processes: func(context.Context) (downloadProcesses, error) { return downloadProcesses{}, nil }}
	source := preloadSystemBase(t, b)
	if err := settings.Update(t.Context(), func(s *launchsettings.Settings) { s.GameRoot = source }); err != nil {
		t.Fatal(err)
	}
	return b, source, t.TempDir()
}

func TestMigrateGame(t *testing.T) {
	b, source, target := migrationFixture(t)
	preloadSystemPut(t, source, ".oddward/cache/tmp/skip.part", []byte("skip"))
	var done, total int64
	err := b.MigrateGame(t.Context(), source, target, func(d, n int64) { done, total = d, n })
	if err != nil {
		t.Fatal(err)
	}
	if done == 0 || done != total {
		t.Fatalf("进度 %d/%d", done, total)
	}
	settings, err := b.Settings.Load(t.Context())
	if err != nil || settings.GameRoot != target {
		t.Fatalf("路径 %q %v", settings.GameRoot, err)
	}
	store, err := b.installStore()
	if err != nil {
		t.Fatal(err)
	}
	for _, root := range []string{source, target} {
		r, err := store.ReadInstall(root)
		if err != nil || r.Root != root || r.Version != "1.0.0" {
			t.Fatalf("安装记录 %+v %v", r, err)
		}
	}
	if _, err := os.Stat(filepath.Join(target, ".oddward/cache")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("缓存 %v", err)
	}
}

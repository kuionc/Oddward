// SPDX-License-Identifier: GPL-3.0-or-later

package system

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/nerv-base/Oddward/internal/gamedl"
	"github.com/nerv-base/Oddward/internal/gameinstall"
	"github.com/nerv-base/Oddward/internal/launcherfiles"
	"github.com/nerv-base/Oddward/internal/launchsettings"
)

func TestMigrateGameRejectsUnsafeOrBusy(t *testing.T) {
	for _, kind := range []string{"space", "game", "official", "plan", "paused", "work", "occupied", "overlap", "missing", "hardlink", "checksum", "foreign", "symlink"} {
		t.Run(kind, func(t *testing.T) {
			b, source, target := migrationFixture(t)
			pak := filepath.Join(source, "Client/WindowsNoEditor/HT/Content/Paks/a.pak")
			switch kind {
			case "space":
				b.free = func(string) (int64, error) { return 1, nil }
			case "game", "official":
				b.processes = func(context.Context) (downloadProcesses, error) {
					return downloadProcesses{game: kind == "game", official: kind == "official"}, nil
				}
			case "plan":
				b.putPlan(source, &downloadPlan{})
			case "paused":
				key, err := gameinstall.InstallKey(source)
				if err != nil {
					t.Fatal(err)
				}
				tasks, err := gamedl.NewStore(b.DB, b.taskRoot(key))
				if err != nil {
					t.Fatal(err)
				}
				defer tasks.Close()
				if err := tasks.Save(t.Context(), gamedl.Task{ID: "migration-paused", InstallKey: key, Purpose: "game-resources", ListHash: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", Kind: gamedl.TaskUpdateFiles, State: gamedl.StatePaused}); err != nil {
					t.Fatal(err)
				}
			case "work":
				lease, err := acquireDownloadWork(source)
				if err != nil {
					t.Fatal(err)
				}
				defer lease.Close()
			case "occupied":
				preloadSystemPut(t, target, "keep", []byte("user"))
			case "overlap":
				target = filepath.Join(source, "empty")
				if err := os.Mkdir(target, 0700); err != nil {
					t.Fatal(err)
				}
			case "missing":
				target = filepath.Join(target, "missing")
			case "hardlink":
				if err := os.Link(pak, filepath.Join(t.TempDir(), "alias")); err != nil {
					t.Fatal(err)
				}
			case "checksum":
				if err := os.WriteFile(pak, []byte("bad"), 0600); err != nil {
					t.Fatal(err)
				}
			case "foreign":
				preloadSystemPut(t, source, "Client/WindowsNoEditor/PatcherConfig/Patch_Windows.json", []byte(`{"appId":"1289","branchName":"Global"}`))
			case "symlink":
				if err := os.Symlink(t.TempDir(), filepath.Join(source, "Client", "alias")); err != nil {
					t.Skip(err)
				}
			}
			if err := b.MigrateGame(t.Context(), source, target, nil); err == nil {
				t.Fatal("应拒绝迁移")
			}
			settings, err := b.Settings.Load(t.Context())
			if err != nil || settings.GameRoot != source {
				t.Fatalf("原路径 %q %v", settings.GameRoot, err)
			}
			if kind == "occupied" {
				data, err := os.ReadFile(filepath.Join(target, "keep"))
				if err != nil || string(data) != "user" {
					t.Fatal("目标文件被修改")
				}
			}
		})
	}
}

func TestMigrationIgnoresTasksForOlderInstalledVersions(t *testing.T) {
	b, source, target := migrationFixture(t)
	key, err := gameinstall.InstallKey(source)
	if err != nil {
		t.Fatal(err)
	}
	tasks, err := gamedl.NewStore(b.DB, b.taskRoot(key))
	if err != nil {
		t.Fatal(err)
	}
	defer tasks.Close()
	if err := tasks.Save(t.Context(), gamedl.Task{
		ID: "superseded-old-download", InstallKey: key, Purpose: "game-resources",
		Branch: "PC_150", TargetVersion: "0.9.0", ListHash: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		Kind: gamedl.TaskUpdateFiles, State: gamedl.StatePaused,
	}); err != nil {
		t.Fatal(err)
	}
	if err := b.MigrateGame(t.Context(), source, target, nil); err != nil {
		t.Fatalf("older-version historical task blocked migration: %v", err)
	}
}

func TestMigrateGameResume(t *testing.T) {
	for _, kind := range []string{"cancel", "process", "settings"} {
		t.Run(kind, func(t *testing.T) {
			b, source, target := migrationFixture(t)
			pointer := "Client/WindowsNoEditor/HT/Binaries/Win64/GameLauncher.config"
			bridge := "NTELauncher/WPGameClientSDK_64.dll"
			preloadSystemPut(t, source, pointer, []byte(filepath.ToSlash(filepath.Join(source, bridge))))
			preloadSystemPut(t, source, bridge, []byte("bridge"))
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			previous := source
			err := b.MigrateGame(ctx, source, target, func(done, total int64) {
				if done != total {
					return
				}
				switch kind {
				case "cancel":
					cancel()
				case "process":
					b.processes = func(context.Context) (downloadProcesses, error) { return downloadProcesses{game: true}, nil }
				case "settings":
					previous = t.TempDir()
					if err := b.Settings.Update(t.Context(), func(s *launchsettings.Settings) { s.GameRoot = previous }); err != nil {
						t.Fatal(err)
					}
				}
			})
			if err == nil || kind == "cancel" && !errors.Is(err, context.Canceled) {
				t.Fatalf("中断结果 %v", err)
			}
			saved, err := b.Settings.Load(t.Context())
			if err != nil || saved.GameRoot != previous {
				t.Fatalf("意外切换 %q %v", saved.GameRoot, err)
			}
			b.processes = func(context.Context) (downloadProcesses, error) { return downloadProcesses{}, nil }
			if err := b.Settings.Update(t.Context(), func(s *launchsettings.Settings) { s.GameRoot = source }); err != nil {
				t.Fatal(err)
			}
			if err := b.MigrateGame(t.Context(), source, target, nil); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(filepath.Join(target, pointer))
			if err != nil || string(data) != launcherfiles.BridgePointer(target) {
				t.Fatalf("目标指针 %q %v", data, err)
			}
		})
	}
}

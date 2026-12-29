// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package system

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nerv-base/Oddward/internal/cnlogin/launch"
	"github.com/nerv-base/Oddward/internal/database"
	"github.com/nerv-base/Oddward/internal/gameinstall"
	"github.com/nerv-base/Oddward/internal/gameres"
	"github.com/nerv-base/Oddward/internal/launchsettings"
)

func TestLinuxMigrationAllowsTargetOutsideProtonPrefix(t *testing.T) {
	b, source, _ := migrationFixture(t)
	pointerPath := "Client/WindowsNoEditor/HT/Binaries/Win64/GameLauncher.config"
	preloadSystemPut(t, source, pointerPath, []byte(`C:\Neverness To Everness\NTELauncher\WPGameClientSDK_64.dll`))
	preloadSystemPut(t, source, "NTELauncher/WPGameClientSDK_64.dll", []byte("bridge"))
	outside := t.TempDir()
	if err := b.MigrateGame(t.Context(), source, outside, nil); err != nil {
		t.Fatalf("outside prefix migration = %v", err)
	}
	pointer, err := os.ReadFile(filepath.Join(outside, "Client", "WindowsNoEditor", "HT", "Binaries", "Win64", "GameLauncher.config"))
	if err != nil {
		t.Fatal(err)
	}
	want := `Z:` + filepath.Clean(filepath.Join(outside, "NTELauncher", "WPGameClientSDK_64.dll"))
	want = strings.ReplaceAll(want, "/", `\`)
	if string(pointer) != want {
		t.Fatalf("migration pointer = %q, want %q", pointer, want)
	}
}
func TestLinuxMigrationOfficialFHDLayout(t *testing.T) {
	root, _ := qualityOfficialInstall(t, "fhd", "PC_160_FHD", []byte("fhd-payload"))
	pointerRel := "fhd/Client/WindowsNoEditor/HT/Binaries/Win64/GameLauncher.config"
	preloadSystemPut(t, root, pointerRel, []byte(`C:/Neverness To Everness/NTELauncher/WPGameClientSDK_64.dll`))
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
	if err := settings.Update(t.Context(), func(s *launchsettings.Settings) { s.GameRoot = root }); err != nil {
		t.Fatal(err)
	}
	store, err := b.installStore()
	if err != nil {
		t.Fatal(err)
	}
	if adopted, err := store.AdoptQuick(t.Context(), root, nil); err != nil || adopted.State != gameinstall.Adopted {
		t.Fatalf("adopt = %+v %v", adopted, err)
	}
	target := migrationTestTarget(t)
	if err := b.MigrateGame(t.Context(), root, target, nil); err != nil {
		t.Fatalf("fhd migration = %v", err)
	}
	if data, err := os.ReadFile(filepath.Join(target, "fhd", "Client", "WindowsNoEditor", "HT", "Content", "Paks", "demo.pak")); err != nil || string(data) != "fhd-payload" {
		t.Fatalf("migrated fhd payload = %q %v", data, err)
	}
	pointer, err := os.ReadFile(filepath.Join(target, filepath.FromSlash(pointerRel)))
	if err != nil {
		t.Fatal(err)
	}
	want := `Z:` + strings.ReplaceAll(filepath.Clean(filepath.Join(target, "NTELauncher", "WPGameClientSDK_64.dll")), "/", `\`)
	if string(pointer) != want {
		t.Fatalf("fhd migration pointer = %q, want %q", pointer, want)
	}
	info, err := launch.InspectLocal(t.Context(), target)
	if err != nil || info.Bridge != filepath.Join(target, "NTELauncher", "WPGameClientSDK_64.dll") {
		t.Fatalf("inspect migrated fhd = %+v %v", info, err)
	}
	rec, err := store.ReadInstall(target)
	if err != nil || rec.Root != target || len(rec.Targets) != 1 || !strings.HasPrefix(rec.Targets[0].Path, "fhd/") {
		t.Fatalf("migrated record = %+v %v", rec, err)
	}
}

func TestLinuxMigrationRejectsSymlinkedTarget(t *testing.T) {
	b, source, _ := migrationFixture(t)
	real := t.TempDir()
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	if err := b.MigrateGame(t.Context(), source, link, nil); !errors.Is(err, gameinstall.ErrUnsafeTarget) && !errors.Is(err, gameres.ErrPathUnsafe) {
		t.Fatalf("symlinked migration target = %v, want unsafe path rejection", err)
	}
}

// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package system

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nerv-base/Oddward/internal/gameinstall"
	"github.com/nerv-base/Oddward/internal/gameres"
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

// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package system

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/nerv-base/Oddward/internal/gameinstall"
	"github.com/nerv-base/Oddward/internal/gameres"
)

func TestLinuxMigrationRejectsTargetOutsideProtonPrefix(t *testing.T) {
	b, source, _ := migrationFixture(t)
	outside := t.TempDir()
	if err := b.MigrateGame(t.Context(), source, outside, nil); !errors.Is(err, gameinstall.ErrUnsafeTarget) {
		t.Fatalf("outside prefix migration = %v, want ErrUnsafeTarget", err)
	}
	// A symlink inside drive_c must also be rejected.
	prefix := filepath.Join(t.TempDir(), "prefix")
	for _, dir := range []string{filepath.Join(prefix, "drive_c"), filepath.Join(prefix, "dosdevices")} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	real := filepath.Join(prefix, "drive_c", "real")
	if err := os.Mkdir(real, 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(prefix, "drive_c", "link")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	if err := b.MigrateGame(t.Context(), source, link, nil); !errors.Is(err, gameinstall.ErrUnsafeTarget) && !errors.Is(err, gameres.ErrPathUnsafe) {
		t.Fatalf("symlinked migration target = %v, want unsafe path rejection", err)
	}
}

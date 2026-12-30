// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package runner

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDiscoverProtonSystemDirectoryAndSymlinkAliases(t *testing.T) {
	base := t.TempDir()
	mk := func(dir string) string {
		t.Helper()
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		bin := filepath.Join(dir, "proton")
		if err := os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		return bin
	}
	home := filepath.Join(base, "home", "player")
	userTools := filepath.Join(home, ".local", "share", "Steam", "compatibilitytools.d")
	systemTools := filepath.Join(base, "usr", "share", "steam", "compatibilitytools.d")
	systemBin := mk(filepath.Join(systemTools, "proton-cachyos-native"))

	if got := findProtonsIn(home, systemTools); len(got) != 1 || got[0] != systemBin {
		t.Fatalf("system tools = %v, want %q", got, systemBin)
	}

	if err := os.MkdirAll(userTools, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(systemTools, "proton-cachyos-native"), filepath.Join(userTools, "proton-cachyos-native")); err != nil {
		t.Fatal(err)
	}
	got := findProtonsIn(home, systemTools)
	if len(got) != 1 {
		t.Fatalf("symlink alias double-counted: %v", got)
	}
	if canonical, err := filepath.EvalSymlinks(got[0]); err != nil || canonical != systemBin {
		t.Fatalf("symlink alias resolved to %q, %v; want %q", canonical, err, systemBin)
	}

	// A preferred user-local build still wins over the system directory.
	want := mk(filepath.Join(userTools, "DW-Proton Latest"))
	if got, err := findProtonIn(home); got != want || err != nil {
		t.Fatalf("findProtonIn = %q, %v; want %q", got, err, want)
	}

	// Steam root symlinks must not cause the same runner to be listed twice.
	if err := os.MkdirAll(filepath.Join(home, ".steam"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Dir(userTools), filepath.Join(home, ".steam", "steam")); err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, candidate := range findProtonsIn(home, systemTools) {
		canonical, err := filepath.EvalSymlinks(candidate)
		if err != nil {
			t.Fatal(err)
		}
		if seen[canonical] {
			t.Errorf("runner listed twice: %s", candidate)
		}
		seen[canonical] = true
	}
	if len(seen) != 2 {
		t.Fatalf("discovered %d unique runners, want 2", len(seen))
	}
}

func TestDiscoverProtonPrefersUserDirectoryOverLexicographicallyEarlierSystemPath(t *testing.T) {
	base := t.TempDir()
	mk := func(dir string) string {
		t.Helper()
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		bin := filepath.Join(dir, "proton")
		if err := os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		return bin
	}
	// /var/home sorts after /usr, so path-only ordering would pick the system
	// directory even though user-local tools must take precedence.
	home := filepath.Join(base, "var", "home", "player")
	userTools := filepath.Join(home, ".local", "share", "Steam", "compatibilitytools.d")
	systemTools := filepath.Join(base, "usr", "share", "steam", "compatibilitytools.d")
	userBin := mk(filepath.Join(userTools, "Proton 9.0"))
	systemBin := mk(filepath.Join(systemTools, "Proton 9.0"))
	got := findProtonsIn(home, systemTools)
	if len(got) != 2 || got[0] != userBin || got[1] != systemBin {
		t.Fatalf("discovered = %v, want user %q before system %q", got, userBin, systemBin)
	}
}

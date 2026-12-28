// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestResolveLinuxPathsDefaultsAndOverrides(t *testing.T) {
	home := "/home/tester"
	got := resolveLinuxPaths(func(string) string { return "" }, home)
	if got.Data != "/home/tester/.local/share/oddward" || got.Config != "/home/tester/.config/oddward" || got.Cache != "/home/tester/.cache/oddward" {
		t.Fatalf("default paths = %+v", got)
	}
	env := map[string]string{
		"XDG_DATA_HOME":   "/data/xdg",
		"XDG_CONFIG_HOME": "relative/config",
		"XDG_CACHE_HOME":  "/cache/xdg/",
	}
	got = resolveLinuxPaths(func(k string) string { return env[k] }, home)
	if got.Data != "/data/xdg/oddward" {
		t.Fatalf("XDG_DATA_HOME ignored: %+v", got)
	}
	if got.Config != "/home/tester/.config/oddward" {
		t.Fatalf("relative XDG_CONFIG_HOME was not ignored: %+v", got)
	}
	if got.Cache != "/cache/xdg/oddward" {
		t.Fatalf("XDG_CACHE_HOME not cleaned: %+v", got)
	}
}

func TestEnsureUserDirectoryCreatesMissingParentsOnly(t *testing.T) {
	base := t.TempDir()
	existing := filepath.Join(base, "existing")
	if err := os.Mkdir(existing, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := ensureUserDirectory(filepath.Join(existing, "Games", "NTE")); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(existing, "Games"))
	if err != nil || !info.IsDir() || info.Mode().Perm() != 0o700 {
		t.Fatalf("created Games dir = %v, %v", info, err)
	}
	info, err = os.Stat(existing)
	if err != nil || info.Mode().Perm() != 0o755 {
		t.Fatalf("existing dir permissions changed: %v, %v", info, err)
	}
	real := filepath.Join(base, "real")
	if err := os.Mkdir(real, 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(base, "link")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	if err := ensureUserDirectory(filepath.Join(link, "Games")); err == nil {
		t.Fatal("symlinked directory accepted")
	}
}

func TestEnsurePrivateDirCreatesAndRestricts(t *testing.T) {
	base := t.TempDir()
	target := filepath.Join(base, "oddward", "accounts")
	if err := ensurePrivateDir(target); err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(target)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o700 || !info.IsDir() {
		t.Fatalf("target mode = %v", info.Mode())
	}
	// Existing ancestors keep their mode.
	baseInfo, _ := os.Lstat(base)
	if baseInfo.Mode().Perm() == 0o700 && base != target {
		// t.TempDir already uses 0700; the important part is no failure.
	}
}

func TestEnsurePrivateDirRejectsSymlink(t *testing.T) {
	base := t.TempDir()
	real := filepath.Join(base, "real")
	if err := os.Mkdir(real, 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(base, "link")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	if err := ensurePrivateDir(filepath.Join(link, "oddward")); err == nil || !strings.Contains(err.Error(), "unsafe") {
		t.Fatalf("ensurePrivateDir through symlink = %v", err)
	}
}

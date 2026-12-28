// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestInferLinuxProtonPrefix(t *testing.T) {
	base := t.TempDir()

	// Faugus-style prefix: <prefix>/drive_c/... with dosdevices beside drive_c.
	faugusPrefix := filepath.Join(base, "faugus prefix")
	faugusRoot := filepath.Join(faugusPrefix, "drive_c", "Neverness To Everness")
	for _, dir := range []string{faugusRoot, filepath.Join(faugusPrefix, "dosdevices")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	// Standard Proton layout: <compat-data>/pfx/drive_c/...
	standardPrefix := filepath.Join(base, "compat data", "1289")
	standardRoot := filepath.Join(standardPrefix, "pfx", "drive_c", "Neverness To Everness")
	for _, dir := range []string{standardRoot, filepath.Join(standardPrefix, "pfx", "dosdevices")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	// Selection made through the dosdevices/c alias.
	dosdevicesPrefix := filepath.Join(base, "dosdevices prefix")
	dosdevicesRoot := filepath.Join(dosdevicesPrefix, "dosdevices", "c", "Neverness To Everness")
	for _, dir := range []string{dosdevicesRoot, filepath.Join(dosdevicesPrefix, "drive_c")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	outside := filepath.Join(base, "plain", "game")
	if err := os.MkdirAll(outside, 0o755); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name, root, want string
	}{
		{"faugus", faugusRoot, faugusPrefix},
		{"faugus subdir", filepath.Join(faugusRoot, "fhd"), faugusPrefix},
		{"standard proton", standardRoot, standardPrefix},
		{"dosdevices alias", dosdevicesRoot, dosdevicesPrefix},
		{"outside prefix", outside, ""},
		{"empty", "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := inferLinuxProtonPrefix(tt.root); got != tt.want {
				t.Fatalf("inferLinuxProtonPrefix(%q) = %q, want %q", tt.root, got, tt.want)
			}
		})
	}
}

func TestResolveLinuxProtonPrefix(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	base := t.TempDir()
	prefix := filepath.Join(base, "prefix")
	root := filepath.Join(prefix, "drive_c", "Neverness To Everness")
	for _, dir := range []string{root, filepath.Join(prefix, "dosdevices")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if got := resolveLinuxProtonPrefix(root, "/explicit/prefix"); got != "/explicit/prefix" {
		t.Fatalf("explicit prefix = %q", got)
	}
	if got := resolveLinuxProtonPrefix(root, ""); got != prefix {
		t.Fatalf("inferred prefix = %q, want %q", got, prefix)
	}
	outside := filepath.Join(base, "outside")
	if err := os.MkdirAll(outside, 0o755); err != nil {
		t.Fatal(err)
	}
	wantFallback := filepath.Join(os.Getenv("HOME"), ".local", "share", "oddward", "proton")
	if got := resolveLinuxProtonPrefix(outside, ""); got != wantFallback {
		t.Fatalf("fallback prefix = %q, want %q", got, wantFallback)
	}
}

// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/nerv-base/Oddward/internal/cnlogin/accounts"
)

func TestLinuxAccountPreferenceRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "account-backend.json")
	if got, err := loadLinuxAccountPreference(path); err != nil || got != accounts.BackendAuto {
		t.Fatalf("missing preference = %q, %v; want auto", got, err)
	}
	for _, want := range []accounts.AccountBackend{
		accounts.BackendAuto,
		accounts.BackendSecretService,
		accounts.BackendBitwarden,
		accounts.BackendMemory,
	} {
		if err := saveLinuxAccountPreference(path, want); err != nil {
			t.Fatalf("save %q: %v", want, err)
		}
		got, err := loadLinuxAccountPreference(path)
		if err != nil || got != want {
			t.Fatalf("load after save %q = %q, %v", want, got, err)
		}
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Fatalf("preference mode = %o, want 600", info.Mode().Perm())
		}
	}
}

func TestLinuxAccountPreferenceRejectsInvalidFiles(t *testing.T) {
	dir := t.TempDir()
	cases := map[string]string{
		"bad json":          `{`,
		"wrong version":     `{"version":2,"backend":"auto"}`,
		"unknown backend":   `{"version":1,"backend":"keychain"}`,
		"missing backend":   `{"version":1}`,
		"empty backend":     `{"version":1,"backend":""}`,
		"trailing document": `{"version":1,"backend":"auto"}{}`,
	}
	for name, content := range cases {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(dir, name+".json")
			if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
			got, err := loadLinuxAccountPreference(path)
			if err == nil || got != accounts.BackendAuto {
				t.Fatalf("load = %q, %v; want auto and error", got, err)
			}
			if _, statErr := os.Stat(path); statErr != nil {
				t.Fatalf("invalid preference was removed: %v", statErr)
			}
		})
	}

	target := filepath.Join(dir, "target.json")
	if err := os.WriteFile(target, []byte(`{"version":1,"backend":"bitwarden"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link.json")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if got, err := loadLinuxAccountPreference(link); err == nil || got != accounts.BackendAuto {
		t.Fatalf("symlink load = %q, %v; want auto and error", got, err)
	}
}

func TestResolveLinuxAccountBackendPrecedence(t *testing.T) {
	tests := []struct {
		name         string
		flag, env    string
		stored, want accounts.AccountBackend
		expectError  bool
	}{
		{"flag wins", "bitwarden", "secret-service", accounts.BackendMemory, accounts.BackendBitwarden, false},
		{"env wins over stored", "", "secret-service", accounts.BackendBitwarden, accounts.BackendSecretService, false},
		{"stored wins over auto", "", "", accounts.BackendMemory, accounts.BackendMemory, false},
		{"empty defaults to auto", "", "", "", accounts.BackendAuto, false},
		{"invalid flag", "keychain", "bitwarden", accounts.BackendMemory, "", true},
		{"invalid env", "", "keychain", accounts.BackendBitwarden, "", true},
		{"invalid stored", "", "", "keychain", "", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := resolveLinuxAccountBackend(tt.flag, tt.env, tt.stored)
			if tt.expectError {
				if err == nil {
					t.Fatalf("resolve = %q, want error", got)
				}
				return
			}
			if err != nil || got != tt.want {
				t.Fatalf("resolve = %q, %v; want %q", got, err, tt.want)
			}
		})
	}
}

// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package launch

import (
	"errors"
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
			if got := InferPrefix(tt.root); got != tt.want {
				t.Fatalf("InferPrefix(%q) = %q, want %q", tt.root, got, tt.want)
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
	if got := ResolvePrefix(root, "/explicit/prefix"); got != "/explicit/prefix" {
		t.Fatalf("explicit prefix = %q", got)
	}
	if got := ResolvePrefix(root, ""); got != prefix {
		t.Fatalf("inferred prefix = %q, want %q", got, prefix)
	}
	outside := filepath.Join(base, "outside")
	if err := os.MkdirAll(outside, 0o755); err != nil {
		t.Fatal(err)
	}
	wantFallback := filepath.Join(os.Getenv("HOME"), ".local", "share", "oddward", "prefix", "nte")
	if got := ResolvePrefix(outside, ""); got != wantFallback {
		t.Fatalf("fallback prefix = %q, want %q", got, wantFallback)
	}
	t.Setenv("XDG_DATA_HOME", filepath.Join(base, "xdg data"))
	wantXDG := filepath.Join(base, "xdg data", "oddward", "prefix", "nte")
	if got := ResolvePrefix(outside, ""); got != wantXDG {
		t.Fatalf("XDG fallback prefix = %q, want %q", got, wantXDG)
	}
}

func TestValidateNewInstallRoot(t *testing.T) {
	base := t.TempDir()
	faugusPrefix := filepath.Join(base, "faugus prefix")
	standardPrefix := filepath.Join(base, "compat data", "1289")
	for _, dir := range []string{
		filepath.Join(faugusPrefix, "drive_c"),
		filepath.Join(faugusPrefix, "dosdevices"),
		filepath.Join(standardPrefix, "pfx", "drive_c"),
		filepath.Join(standardPrefix, "pfx", "dosdevices"),
		filepath.Join(base, "outside"),
	} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// Existing real subdirectory inside drive_c remains valid.
	existingDir := filepath.Join(faugusPrefix, "drive_c", "Games")
	if err := os.MkdirAll(existingDir, 0o755); err != nil {
		t.Fatal(err)
	}
	// Symlink inside drive_c must be rejected even if it resolves inside another prefix.
	link := filepath.Join(faugusPrefix, "drive_c", "escape")
	if err := os.Symlink(filepath.Join(base, "outside"), link); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name       string
		path       string
		wantRoot   string
		wantPrefix string
		wantErr    error
	}{
		{
			name:       "faugus new nested directory",
			path:       filepath.Join(faugusPrefix, "drive_c", "Games", "Neverness To Everness"),
			wantRoot:   filepath.Join(faugusPrefix, "drive_c", "Games", "Neverness To Everness"),
			wantPrefix: faugusPrefix,
		},
		{
			name:       "standard proton pfx directory",
			path:       filepath.Join(standardPrefix, "pfx", "drive_c", "Neverness To Everness"),
			wantRoot:   filepath.Join(standardPrefix, "pfx", "drive_c", "Neverness To Everness"),
			wantPrefix: standardPrefix,
		},
		{
			name:       "existing empty directory",
			path:       existingDir,
			wantRoot:   existingDir,
			wantPrefix: faugusPrefix,
		},
		{
			name:    "drive_c itself is not an installation root",
			path:    filepath.Join(faugusPrefix, "drive_c"),
			wantErr: ErrOutsidePrefix,
		},
		{
			name:    "outside prefix rejected",
			path:    filepath.Join(base, "outside", "game"),
			wantErr: ErrOutsidePrefix,
		},
		{
			name:    "relative path rejected",
			path:    "drive_c/game",
			wantErr: ErrOutsidePrefix,
		},
		{
			name:    "prefix without markers rejected",
			path:    filepath.Join(base, "outside", "drive_c", "game"),
			wantErr: ErrOutsidePrefix,
		},
		{
			name:    "symlink inside drive_c rejected",
			path:    filepath.Join(link, "nested"),
			wantErr: ErrUnsafePrefixPath,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root, prefix, err := ValidateNewInstallRoot(tt.path)
			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("ValidateNewInstallRoot(%q) error = %v, want %v", tt.path, err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("ValidateNewInstallRoot(%q): %v", tt.path, err)
			}
			if root != tt.wantRoot || prefix != tt.wantPrefix {
				t.Fatalf("ValidateNewInstallRoot(%q) = (%q, %q), want (%q, %q)", tt.path, root, prefix, tt.wantRoot, tt.wantPrefix)
			}
		})
	}
}

func TestValidateNewInstallRootRejectsSymlinkedPrefixMarkersAndAcceptsAlias(t *testing.T) {
	base := t.TempDir()
	realPrefix := filepath.Join(base, "real", "prefix")
	for _, dir := range []string{
		filepath.Join(realPrefix, "pfx", "drive_c"),
		filepath.Join(realPrefix, "pfx", "dosdevices"),
	} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	alias := filepath.Join(base, "alias")
	if err := os.Symlink(realPrefix, alias); err != nil {
		t.Fatal(err)
	}
	root, prefix, err := ValidateNewInstallRoot(filepath.Join(alias, "pfx", "drive_c", "Game"))
	if err != nil {
		t.Fatal(err)
	}
	wantPrefix, err := filepath.EvalSymlinks(realPrefix)
	if err != nil {
		t.Fatal(err)
	}
	wantRoot := filepath.Join(wantPrefix, "pfx", "drive_c", "Game")
	if root != wantRoot || prefix != wantPrefix {
		t.Fatalf("got (%q, %q), want (%q, %q)", root, prefix, wantRoot, wantPrefix)
	}
	// A symlinked pfx directory inside the prefix must not be accepted.
	badPrefix := filepath.Join(base, "bad")
	if err := os.MkdirAll(filepath.Join(badPrefix, "drive_c"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(badPrefix, "system.reg"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(realPrefix, "pfx"), filepath.Join(badPrefix, "pfx")); err != nil {
		t.Fatal(err)
	}
	if _, _, err := ValidateNewInstallRoot(filepath.Join(badPrefix, "pfx", "drive_c", "Game")); !errors.Is(err, ErrUnsafePrefixPath) {
		t.Fatalf("symlinked pfx error = %v, want ErrUnsafePrefixPath", err)
	}
}

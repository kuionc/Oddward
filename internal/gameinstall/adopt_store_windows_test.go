//go:build windows

// SPDX-License-Identifier: GPL-3.0-or-later
package gameinstall

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestAdoptInstallKeyUsesWindowsOrdinalCase(t *testing.T) {
	root := filepath.Join(t.TempDir(), "σ")
	a, err := InstallKey(root)
	if err != nil {
		t.Fatal(err)
	}
	b, err := InstallKey(filepath.Join(filepath.Dir(root), "ς"))
	if err != nil || a != b {
		t.Fatalf("Windows alias has different keys: %q %q %v", a, b, err)
	}
}

func TestAdoptInstallKeyUsesWindowsCanonicalCaseAndTrailingSeparator(t *testing.T) {
	root, _ := adoptFixture(t)
	key, err := InstallKey(root)
	if err != nil {
		t.Fatal(err)
	}
	other, err := InstallKey(strings.ToUpper(root) + string(filepath.Separator))
	if err != nil || key != other || len(key) != 16 {
		t.Fatalf("canonical key: %q %q %v", key, other, err)
	}
}

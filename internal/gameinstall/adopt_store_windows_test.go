//go:build windows

// SPDX-License-Identifier: GPL-3.0-or-later
package gameinstall

import (
	"path/filepath"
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

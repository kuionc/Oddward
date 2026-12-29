// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package launcherfiles

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPointerWriteAndMatchUseRemappedZMapping(t *testing.T) {
	base := t.TempDir()
	prefix := filepath.Join(base, "prefix")
	mapped := filepath.Join(base, "mapped")
	dosdevices := filepath.Join(prefix, "dosdevices")
	for _, dir := range []string{filepath.Join(prefix, "drive_c"), dosdevices, mapped} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(mapped, filepath.Join(dosdevices, "z:")); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(mapped, "Games", "NTE")
	if err := os.MkdirAll(filepath.Join(root, "fhd", "Client", "WindowsNoEditor", "HT", "Binaries", "Win64"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "NTELauncher"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "NTELauncher", "WPGameClientSDK_64.dll"), []byte("bridge"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := WritePointerWithPrefix(root, prefix); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(pointerPath(root))
	if err != nil {
		t.Fatal(err)
	}
	want := `Z:\Games\NTE\NTELauncher\WPGameClientSDK_64.dll`
	if string(data) != want {
		t.Fatalf("pointer = %q, want %q", data, want)
	}
	if !pointerMatches(root, prefix) {
		t.Fatal("remapped pointer did not match")
	}
	if pointerMatches(root, "") {
		t.Fatal("default mapping unexpectedly matched remapped pointer")
	}
}

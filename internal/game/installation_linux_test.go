// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package game

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestInspectRejectsEscapingSymlinks(t *testing.T) {
	t.Run("config file", func(t *testing.T) {
		r := fixture(t)
		other := fixture(t)
		config := filepath.Join(r, "PatcherConfig", "Patch_Windows.json")
		if err := os.Remove(config); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Join(other, "PatcherConfig", "Patch_Windows.json"), config); err != nil {
			t.Fatal(err)
		}
		if _, err := Inspect(context.Background(), r); !errors.Is(err, ErrNotInstallation) {
			t.Fatalf("escaping config symlink accepted: %v", err)
		}
	})

	t.Run("content directory", func(t *testing.T) {
		r := fixture(t)
		outside := t.TempDir()
		if err := os.MkdirAll(filepath.Join(outside, "Paks"), 0o700); err != nil {
			t.Fatal(err)
		}
		paks := filepath.Join(r, "HT", "Content", "Paks")
		if err := os.Remove(paks); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Join(outside, "Paks"), paks); err != nil {
			t.Fatal(err)
		}
		if _, err := Inspect(context.Background(), r); !errors.Is(err, ErrNotInstallation) {
			t.Fatalf("escaping content directory symlink accepted: %v", err)
		}
	})

	t.Run("executable directory", func(t *testing.T) {
		r := fixture(t)
		outside := t.TempDir()
		image, _ := syntheticPE(t)
		writeBytes(t, filepath.Join(outside, "HTGame.exe"), image)
		dir := filepath.Join(r, "HT", "Binaries", "Win64")
		if err := os.RemoveAll(dir); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, dir); err != nil {
			t.Fatal(err)
		}
		if _, err := Inspect(context.Background(), r); !errors.Is(err, ErrNotInstallation) {
			t.Fatalf("escaping executable directory symlink accepted: %v", err)
		}
	})

	t.Run("selected root alias", func(t *testing.T) {
		r := fixture(t)
		link := filepath.Join(t.TempDir(), "linked-root")
		if err := os.Symlink(r, link); err != nil {
			t.Fatal(err)
		}
		if _, err := Inspect(context.Background(), link); !errors.Is(err, ErrNotInstallation) {
			t.Fatalf("symlinked selected root accepted: %v", err)
		}
	})
}

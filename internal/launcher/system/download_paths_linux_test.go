// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package system

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/nerv-base/Oddward/internal/gameres"
)

func TestLinuxDownloadDirectoryRejectsLinksAndUnsafeForms(t *testing.T) {
	base := t.TempDir()
	real := filepath.Join(base, "real")
	if err := os.Mkdir(real, 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(base, "link")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{
		link,
		filepath.Join(link, "child"),
		"relative/game",
		"/",
		"/tmp//oddward",
		"/tmp/\x00game",
		"//server/share/game",
	} {
		if _, err := downloadDirectory(path, true); !errors.Is(err, gameres.ErrPathUnsafe) {
			t.Errorf("downloadDirectory(%q) = %v, want ErrPathUnsafe", path, err)
		}
	}
	missing := filepath.Join(base, "new")
	if got, err := freshDownloadRoot(missing); err != nil || got != missing {
		t.Fatalf("freshDownloadRoot(%q) = %q, %v", missing, got, err)
	}
	if _, err := os.Stat(missing); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("picker validation created %q: %v", missing, err)
	}
	if err := os.WriteFile(filepath.Join(base, "used"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := freshDownloadRoot(base); err == nil {
		t.Fatal("accepted non-empty directory")
	}
}

func TestLinuxDownloadDiskSpaceAndLocalClassification(t *testing.T) {
	dir := t.TempDir()
	free, err := downloadFree(dir)
	if err != nil || free <= 0 {
		t.Fatalf("downloadFree(%q) = %d, %v", dir, free, err)
	}
	if err := downloadValidatePath(filepath.Join(dir, "missing", "child")); err != nil {
		t.Fatalf("missing path on local filesystem rejected: %v", err)
	}
	missingFree, err := downloadFree(filepath.Join(dir, "missing", "child"))
	if err != nil || missingFree <= 0 {
		t.Fatalf("downloadFree on missing leaf = %d, %v", missingFree, err)
	}
	if linuxNetworkFilesystem(0x6969) == false || linuxNetworkFilesystem(0x01021994) == true {
		t.Fatal("network filesystem classifier mismatch")
	}
}

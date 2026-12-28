// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package game

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// makeJunction creates a directory junction with cmd's mklink, which needs no
// symlink privilege on ordinary NTFS, so a missing capability is a test failure
// rather than a skip.
func makeJunction(t *testing.T, link, target string) {
	t.Helper()
	out, err := exec.Command("cmd", "/d", "/c", "mklink", "/J", link, target).CombinedOutput()
	if err != nil {
		t.Fatalf("mklink /J %q -> %q failed: %v: %s", link, target, err, strings.TrimSpace(string(out)))
	}
}

func TestInspectRejectsEscapingLink(t *testing.T) {
	r := fixture(t)
	other := fixture(t)
	p := filepath.Join(r, "PatcherConfig", "Patch_Windows.json")
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(other, "PatcherConfig", "Patch_Windows.json"), p); err != nil {
		// Fall back to a junction of the containing directory instead of skipping:
		// unprivileged processes can create junctions on ordinary NTFS.
		dir := filepath.Join(r, "PatcherConfig")
		if err := os.RemoveAll(dir); err != nil {
			t.Fatal(err)
		}
		makeJunction(t, dir, filepath.Join(other, "PatcherConfig"))
	}
	if _, err := Inspect(context.Background(), r); !errors.Is(err, ErrNotInstallation) {
		t.Fatalf("escaping link accepted: %v", err)
	}
}

func TestInspectRejectsJunctionEscape(t *testing.T) {
	for _, tc := range []struct {
		name  string
		build func(t *testing.T, r string) // replaces a required path with an escaping junction
	}{
		{"content directory", func(t *testing.T, r string) {
			outside := t.TempDir()
			if err := os.MkdirAll(filepath.Join(outside, "Paks"), 0700); err != nil {
				t.Fatal(err)
			}
			paks := filepath.Join(r, "HT", "Content", "Paks")
			if err := os.Remove(paks); err != nil {
				t.Fatal(err)
			}
			makeJunction(t, paks, filepath.Join(outside, "Paks"))
		}},
		{"executable directory", func(t *testing.T, r string) {
			outside := t.TempDir()
			image, _ := syntheticPE(t)
			writeBytes(t, filepath.Join(outside, "HTGame.exe"), image)
			dir := filepath.Join(r, "HT", "Binaries", "Win64")
			if err := os.RemoveAll(dir); err != nil {
				t.Fatal(err)
			}
			makeJunction(t, dir, outside)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := fixture(t)
			tc.build(t, r)
			if _, err := Inspect(context.Background(), r); !errors.Is(err, ErrNotInstallation) {
				t.Fatalf("junction escape accepted: %v", err)
			}
		})
	}
}

func TestRejectUnsupportedPathForm(t *testing.T) {
	for _, p := range []string{
		`\\server\share\Client\WindowsNoEditor`,
		`//server/share/Client/WindowsNoEditor`,
		`\\?\C:\game`,
		`\\.\C:\game`,
		`\\?\UNC\server\share`,
		`C:game`,
		`c:..\game`,
		`\game`,
		`/game`,
		"",
		"bad\x00path",
	} {
		if err := rejectUnsupportedPathForm(p); err == nil {
			t.Errorf("rejectUnsupportedPathForm(%q) = nil; want rejection", p)
		}
	}
	for _, p := range []string{`C:\game`, `c:\game\Client`, `Z:/game`, `Client`, `.\Client`, `..\Client`} {
		if err := rejectUnsupportedPathForm(p); err != nil {
			t.Errorf("rejectUnsupportedPathForm(%q) = %v; want nil", p, err)
		}
	}
}

func TestClassifyDriveType(t *testing.T) {
	for _, tc := range []struct {
		name string
		kind uint32
		ok   bool
	}{
		{"unknown", driveUnknown, false},
		{"no root directory", driveNoRootDir, false},
		{"removable", driveRemovable, true},
		{"fixed", driveFixed, true},
		{"remote", driveRemote, false},
		{"cdrom", driveCDROM, false},
		{"ramdisk", driveRAMDisk, false},
		{"unrecognized", 99, false},
		{"unrecognized high bit", 0x80000003, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := classifyDriveType(tc.kind)
			if tc.ok && err != nil {
				t.Fatalf("classifyDriveType(%d) = %v; want accepted", tc.kind, err)
			}
			if !tc.ok && err == nil {
				t.Fatalf("classifyDriveType(%d) = nil; want rejection", tc.kind)
			}
		})
	}
	if err := classifyDriveType(driveRemote); err == nil || !strings.Contains(err.Error(), "network") {
		t.Fatalf("remote volume rejection lacks a diagnostic: %v", err)
	}
}

func TestVolumeRoot(t *testing.T) {
	for _, tc := range []struct{ path, want string }{
		{`C:\game\x`, `C:\`},
		{`d:/game/x`, `d:\`},
		{`Z:\`, `Z:\`},
	} {
		if got, err := volumeRoot(tc.path); err != nil || got != tc.want {
			t.Errorf("volumeRoot(%q) = %q, %v; want %q", tc.path, got, err, tc.want)
		}
	}
	for _, p := range []string{`\\server\share`, `C:game`, `\game`, `game`, ``, `C`} {
		if _, err := volumeRoot(p); err == nil {
			t.Errorf("volumeRoot(%q) = nil error; want rejection", p)
		}
	}
}

// TestCheckLocalVolumeAcceptsLocalTestVolume is the positive side of the volume
// classifier: the test fixture lives on a real local volume, so the probe must accept it.
func TestCheckLocalVolumeAcceptsLocalTestVolume(t *testing.T) {
	dir := t.TempDir()
	if err := checkLocalVolume(dir); err != nil {
		t.Fatalf("local temporary directory rejected: %v", err)
	}
	if err := checkLocalVolume(strings.ToLower(dir)); err != nil {
		t.Fatalf("lower-case drive letter rejected: %v", err)
	}
	if err := checkLocalVolume(fixture(t)); err != nil {
		t.Fatalf("local installation fixture rejected: %v", err)
	}
}

// TestInspectRejectsUnsupportedPathForms rejects UNC, device/extended-namespace,
// drive-relative and root-relative selections syntactically: the diagnostic comes from
// the path-form check, and no filesystem or network access is attempted for them.
func TestInspectRejectsUnsupportedPathForms(t *testing.T) {
	for _, p := range []string{
		`\\oddward-no-such-host\share\Client\WindowsNoEditor`,
		`//oddward-no-such-host/share/Client/WindowsNoEditor`,
		`\\?\C:\game`,
		`\\.\C:\game`,
		`C:relative\game`,
		`\game`,
	} {
		_, err := Inspect(context.Background(), p)
		if !errors.Is(err, ErrNotInstallation) {
			t.Fatalf("Inspect(%q) = %v; want ErrNotInstallation", p, err)
		}
		if !strings.Contains(err.Error(), "unsupported path form") {
			t.Fatalf("Inspect(%q) was not rejected syntactically: %v", p, err)
		}
	}
}

// SPDX-License-Identifier: GPL-3.0-or-later

package gamelayout

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPathsAndHelpers(t *testing.T) {
	if EditionDir("PC_160_FHD") != FHD || EditionDir("PC_160_HD") != HD || EditionDir("PC_150") != Flat {
		t.Fatal("edition mapping")
	}
	if got := ExecutableRel(FHD); got != "fhd/Client/WindowsNoEditor/HT/Binaries/Win64/HTGame.exe" {
		t.Fatalf("executable = %q", got)
	}
	if got := PointerRel(HD); got != "hd/Client/WindowsNoEditor/HT/Binaries/Win64/GameLauncher.config" {
		t.Fatalf("pointer = %q", got)
	}
	if got := PatcherSDKRel(HD); got != "NTELauncher/UserData/Patcher/hd/PatcherSDK" {
		t.Fatalf("sdk = %q", got)
	}
	if got := PatcherConfigDirRel(FHD); got != "NTELauncher/ResFilesM/1289/PatcherConfig/fhd" {
		t.Fatalf("patcher config = %q", got)
	}
	if !IsPointerRel(PointerRel(FHD)) || !IsPointerRel(PointerRel(Flat)) || IsPointerRel("fhd/Client/other") {
		t.Fatal("pointer matching")
	}
	if got := Join(FHD, "Client/WindowsNoEditor/a"); got != "fhd/Client/WindowsNoEditor/a" {
		t.Fatalf("join = %q", got)
	}
	if got := Trim(FHD, "fhd/Client/WindowsNoEditor/a"); got != "Client/WindowsNoEditor/a" {
		t.Fatalf("trim = %q", got)
	}
}

func TestDetectLayouts(t *testing.T) {
	root := t.TempDir()
	if got := Detect(root, "PC_160_FHD"); got != Flat {
		t.Fatalf("empty root detect = %q", got)
	}
	for _, layout := range []string{FHD, HD} {
		if err := os.MkdirAll(filepath.Join(root, layout, "Client", "WindowsNoEditor", "HT"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if got := Detect(root, "PC_160_HD"); got != HD {
		t.Fatalf("branch HD detect = %q", got)
	}
	if got := Detect(root, "PC_160_FHD"); got != FHD {
		t.Fatalf("branch FHD detect = %q", got)
	}
	if got := Detect(root, ""); got != FHD {
		t.Fatalf("default detect = %q", got)
	}
	top := filepath.Join(root, "NTELauncher", "ResFilesM", "1289", "PatcherConfig")
	if err := os.MkdirAll(top, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(top, "PatcherConfig.json"), []byte(`{"branchName":"PC_160_HD"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := Detect(root, ""); got != HD {
		t.Fatalf("top branch detect = %q", got)
	}
}

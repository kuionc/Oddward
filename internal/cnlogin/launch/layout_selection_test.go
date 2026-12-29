// SPDX-License-Identifier: GPL-3.0-or-later

package launch

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/nerv-base/Oddward/internal/gamelayout"
)

func TestResolveGameLayoutIgnoresResidualEmptyFHD(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "fhd", "Client", "WindowsNoEditor"), 0o700); err != nil {
		t.Fatal(err)
	}
	hdExe := filepath.Join(root, "hd", "Client", "WindowsNoEditor", "HT", "Binaries", "Win64", "HTGame.exe")
	writeLayoutFile(t, hdExe, "game-placeholder")
	patcherDir := filepath.Join(root, "NTELauncher", "ResFilesM", "1289", "PatcherConfig")
	writeLayoutFile(t, filepath.Join(patcherDir, "PatcherPath.json"), "{}")
	writeLayoutFile(t, filepath.Join(patcherDir, "hd", "PatcherConfig.json"), `{"appId":1289}`)
	if err := os.MkdirAll(filepath.Join(root, "NTELauncher", "UserData"), 0o755); err != nil {
		t.Fatal(err)
	}
	sdkCfg := filepath.Join(root, filepath.FromSlash(gamelayout.PatcherSDKRel("hd")), "config.xml")
	writeLayoutFile(t, sdkCfg, "<config><ResVersion>1.6.10</ResVersion></config>")

	resolved, ok := resolveGameLayout(root)
	if !ok || resolved.layout != "hd" || resolved.executable != hdExe || resolved.directory != filepath.Join(root, "hd") || resolved.savedDirSuffix != "Hd" {
		t.Fatalf("resolved layout = %+v, ok=%v", resolved, ok)
	}
	patcher := readPatcherForLayout(root, resolved.layout)
	wantPatcher := PatcherPaths{
		Res:      filepath.Join(root, "hd"),
		SDK:      filepath.Join(root, filepath.FromSlash(gamelayout.PatcherSDKRel("hd"))),
		Config:   filepath.Join(patcherDir, "hd"),
		UserData: filepath.Join(root, "NTELauncher", "UserData"),
		Log:      filepath.Join(root, "NTELauncher", "UserData", "Log"),
	}
	if patcher != wantPatcher {
		t.Fatalf("patcher = %+v, want %+v", patcher, wantPatcher)
	}
	if wrapper := readPatcher(root); wrapper != wantPatcher {
		t.Fatalf("readPatcher(root) = %+v, want %+v", wrapper, wantPatcher)
	}
	if version := readInstalledVersionForLayout(root, resolved.layout); version != "1.6.10" {
		t.Fatalf("installed version = %q", version)
	}
	if version := readInstalledVersion(root); version != "1.6.10" {
		t.Fatalf("readInstalledVersion(root) = %q", version)
	}
	image, dir, suffix, ok := gamePathsForRoot(root, resolved.layout)
	if !ok || image != hdExe || dir != filepath.Join(root, "hd") || suffix != "Hd" {
		t.Fatalf("gamePathsForRoot = %q %q %q %v", image, dir, suffix, ok)
	}
}

func writeLayoutFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// SPDX-License-Identifier: GPL-3.0-or-later
package launch

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func patcherFixturePaths(root, layout string) PatcherPaths {
	user := filepath.Join(root, "NTELauncher", "UserData")
	sdk := filepath.Join(root, filepath.FromSlash(patcherSDKRelForTest(layout)))
	configDir := filepath.Join(root, "NTELauncher", "ResFilesM", "1289", "PatcherConfig")
	log := filepath.Join(user, "Log")
	if layout == "" {
		configDir += string(filepath.Separator)
		user += string(filepath.Separator)
		log = filepath.Join(root, "NTELauncher", "UserData", "Log", "Patcher", "log", "Game")
	} else {
		configDir = filepath.Join(configDir, layout)
	}
	return PatcherPaths{Res: filepath.Join(root, layout), SDK: sdk, Config: configDir, UserData: user, Log: log}
}

func patcherSDKRelForTest(layout string) string {
	if layout == "" {
		return "NTELauncher/UserData/Patcher/PatcherSDK"
	}
	return "NTELauncher/UserData/Patcher/" + layout + "/PatcherSDK"
}

func TestEnsurePatcherRuntimeDirs(t *testing.T) {
	for _, layout := range []string{"", "fhd", "hd"} {
		t.Run("layout="+layout, func(t *testing.T) {
			root := t.TempDir()
			paths := patcherFixturePaths(root, layout)
			if err := ensurePatcherRuntimeDirs(Info{Root: root, Layout: layout, Patcher: paths}); err != nil {
				t.Fatal(err)
			}
			for _, dir := range []string{paths.UserData, paths.SDK, paths.Log} {
				info, err := os.Stat(dir)
				if err != nil || !info.IsDir() {
					t.Fatalf("runtime dir %q = %v, %v", dir, info, err)
				}
			}
			existing := filepath.Join(paths.SDK, "existing.txt")
			if err := os.WriteFile(existing, []byte("keep"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := ensurePatcherRuntimeDirs(Info{Root: root, Layout: layout, Patcher: paths}); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(existing)
			if err != nil || string(data) != "keep" {
				t.Fatalf("existing content changed: %q %v", data, err)
			}
		})
	}
}

func TestEnsurePatcherRuntimeDirsRejectsUnsafePaths(t *testing.T) {
	root := t.TempDir()
	if err := ensurePatcherRuntimeDirs(Info{Root: root, Patcher: PatcherPaths{SDK: filepath.Join(root, "sdk")}}); !errors.Is(err, ErrPatcherConfig) {
		t.Fatalf("incomplete patcher error = %v, want ErrPatcherConfig", err)
	}

	outside := t.TempDir()
	paths := patcherFixturePaths(root, "fhd")
	paths.SDK = filepath.Join(outside, "PatcherSDK")
	if err := ensurePatcherRuntimeDirs(Info{Root: root, Layout: "fhd", Patcher: paths}); !errors.Is(err, ErrPatcherRuntime) {
		t.Fatalf("outside path error = %v, want ErrPatcherRuntime", err)
	}
	if _, err := os.Stat(filepath.Join(outside, "PatcherSDK")); !os.IsNotExist(err) {
		t.Fatalf("outside directory was created: %v", err)
	}

	root2 := t.TempDir()
	if err := os.WriteFile(filepath.Join(root2, "NTELauncher"), []byte("not a dir"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := ensurePatcherRuntimeDirs(Info{Root: root2, Layout: "fhd", Patcher: patcherFixturePaths(root2, "fhd")}); !errors.Is(err, ErrPatcherRuntime) {
		t.Fatalf("file component error = %v, want ErrPatcherRuntime", err)
	}

	root3 := t.TempDir()
	outside3 := t.TempDir()
	if err := os.Symlink(outside3, filepath.Join(root3, "NTELauncher")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if err := ensurePatcherRuntimeDirs(Info{Root: root3, Layout: "fhd", Patcher: patcherFixturePaths(root3, "fhd")}); !errors.Is(err, ErrPatcherRuntime) {
		t.Fatalf("symlink component error = %v, want ErrPatcherRuntime", err)
	}
	if _, err := os.Stat(filepath.Join(outside3, "UserData")); !os.IsNotExist(err) {
		t.Fatalf("symlink target was modified: %v", err)
	}
}

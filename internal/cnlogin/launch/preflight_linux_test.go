// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !windows

package launch

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type linuxInstall struct {
	prefix, root, game, pointer, bridge, version string
}

func newLinuxInstall(t *testing.T) linuxInstall {
	t.Helper()
	prefix := filepath.Join(t.TempDir(), "prefix 空格")
	root := filepath.Join(prefix, "drive_c", "Neverness To Everness")
	client := filepath.Join(root, "fhd", "Client")
	bin := filepath.Join(client, "WindowsNoEditor", "HT", "Binaries", "Win64")
	f := linuxInstall{
		prefix:  prefix,
		root:    root,
		game:    filepath.Join(bin, "HTGame.exe"),
		pointer: filepath.Join(bin, "GameLauncher.config"),
		bridge:  filepath.Join(root, "NTELauncher", "WPGameClientSDK_64.dll"),
		version: filepath.Join(root, "NTELauncher", "UserData", "Patcher", "fhd", "PatcherSDK", "config.xml"),
	}
	writeLinuxTestFile(t, f.game, "game-placeholder")
	writeLinuxTestFile(t, filepath.Join(root, "NTELauncher", "NTEGame.exe"), "launcher-placeholder")
	writeLinuxTestFile(t, filepath.Join(root, "NTELauncher", "Config", "Config.ini"), "[General]\nOneAppId=1289\n")
	writeLinuxTestFile(t, f.bridge, "bridge-placeholder")
	writeLinuxTestFile(t, f.pointer, "C:/Neverness To Everness/NTELauncher/WPGameClientSDK_64.dll\r\n")
	writeLinuxTestFile(t, f.version, "<config><ResVersion>1.6.9</ResVersion></config>")
	patcherConfig := filepath.Join(root, "NTELauncher", "ResFilesM", "1289", "PatcherConfig")
	writeLinuxTestFile(t, filepath.Join(patcherConfig, "PatcherPath.json"), "{}")
	writeLinuxTestFile(t, filepath.Join(patcherConfig, "fhd", "PatcherConfig.json"), `{"appId":"1289"}`)
	return f
}

func writeLinuxTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestInspectLinuxFHDLayoutAndPointer(t *testing.T) {
	f := newLinuxInstall(t)
	got, err := InspectLocal(context.Background(), f.root)
	if err != nil {
		t.Fatal(err)
	}
	if got.Root != f.root || got.GameExecutable != f.game || got.Bridge != f.bridge {
		t.Fatalf("layout mismatch: %+v", got)
	}
	if got.InstalledVersion != "1.6.9" {
		t.Fatalf("installed version = %q, want 1.6.9", got.InstalledVersion)
	}
	if got.Profile.LauncherSHA256 == "" || got.Profile.BridgeSHA256 == "" {
		t.Fatalf("missing profile hashes: %+v", got.Profile)
	}
	if VerifiedProfile(got.Profile) && got.Profile.LauncherSHA256 != sha256LinuxFile(t, filepath.Join(f.root, "NTELauncher", "NTEGame.exe")) {
		t.Fatal("built-in profile does not match fixture hashes")
	}
	wantPatcher := PatcherPaths{
		Res:      filepath.Join(f.root, "fhd"),
		SDK:      filepath.Join(f.root, "NTELauncher", "UserData", "Patcher", "fhd", "PatcherSDK"),
		Config:   filepath.Join(f.root, "NTELauncher", "ResFilesM", "1289", "PatcherConfig", "fhd"),
		UserData: filepath.Join(f.root, "NTELauncher", "UserData"),
		Log:      filepath.Join(f.root, "NTELauncher", "UserData", "Log"),
	}
	if got.Patcher != wantPatcher {
		t.Fatalf("patcher = %+v, want %+v", got.Patcher, wantPatcher)
	}
}

func newLinuxPatcherLayout(t *testing.T, layout string) (root, bridge string) {
	t.Helper()
	root = filepath.Join(t.TempDir(), "game root")
	client := "Client"
	if layout != "" {
		client = layout + "/Client"
	}
	bin := filepath.Join(root, filepath.FromSlash(client+"/WindowsNoEditor/HT/Binaries/Win64"))
	bridge = filepath.Join(root, "NTELauncher", "WPGameClientSDK_64.dll")
	writeLinuxTestFile(t, filepath.Join(bin, "HTGame.exe"), "game-placeholder")
	writeLinuxTestFile(t, filepath.Join(root, "NTELauncher", "NTEGame.exe"), "launcher-placeholder")
	writeLinuxTestFile(t, filepath.Join(root, "NTELauncher", "Config", "Config.ini"), "[General]\nOneAppId=1289\n")
	writeLinuxTestFile(t, bridge, "bridge-placeholder")
	writeLinuxTestFile(t, filepath.Join(bin, "GameLauncher.config"), `Z:`+strings.ReplaceAll(filepath.Clean(bridge), "/", `\`)+"\n")
	patcherConfig := filepath.Join(root, "NTELauncher", "ResFilesM", "1289", "PatcherConfig")
	writeLinuxTestFile(t, filepath.Join(patcherConfig, "PatcherPath.json"), "{}")
	config := "PatcherConfig.json"
	if layout != "" {
		config = layout + "/PatcherConfig.json"
	}
	writeLinuxTestFile(t, filepath.Join(patcherConfig, filepath.FromSlash(config)), `{"appId":"1289"}`)
	return root, bridge
}

func TestInspectLinuxPatcherPathsWithoutUserData(t *testing.T) {
	for _, layout := range []string{"", "fhd", "hd"} {
		t.Run("layout="+layout, func(t *testing.T) {
			root, bridge := newLinuxPatcherLayout(t, layout)
			if _, err := os.Stat(filepath.Join(root, "NTELauncher", "UserData")); !os.IsNotExist(err) {
				t.Fatalf("fixture unexpectedly has UserData: %v", err)
			}
			info, err := InspectLocal(context.Background(), root)
			if err != nil {
				t.Fatal(err)
			}
			if info.Layout != layout || info.GameExecutable != filepath.Join(root, filepath.FromSlash(func() string {
				if layout == "" {
					return "Client"
				}
				return layout + "/Client"
			}()), "WindowsNoEditor", "HT", "Binaries", "Win64", "HTGame.exe") {
				t.Fatalf("inspect = %+v", info)
			}
			if !info.Patcher.Complete() {
				t.Fatalf("patcher paths incomplete without UserData: %+v", info.Patcher)
			}
			want := patcherFixturePaths(root, layout)
			if layout == "" {
				// Flat paths preserve the historical mixed separator contract.
				want.Config = filepath.Join(root, "NTELauncher", "ResFilesM", "1289", "PatcherConfig") + string(filepath.Separator)
				want.UserData = filepath.Join(root, "NTELauncher", "UserData") + string(filepath.Separator)
				want.SDK = filepath.Join(root, "NTELauncher") + `\UserData/Patcher/PatcherSDK`
				want.Log = filepath.Join(root, "NTELauncher", "UserData", "Log", "Patcher", "log", "Game")
			} else {
				want.Res = filepath.Join(root, layout)
				want.Config = filepath.Join(root, "NTELauncher", "ResFilesM", "1289", "PatcherConfig", layout)
			}
			if info.Patcher != want {
				t.Fatalf("patcher = %+v, want %+v", info.Patcher, want)
			}
			plan, err := BuildPlan(BuildOptions{
				Root: root, Bridge: bridge, PipeName: `\\.\pipe\Collapse.NTE.Login.test`,
				LogDirectory: filepath.Join(t.TempDir(), "logs"), Layout: layout,
				Patcher: info.Patcher, RequirePatcher: true,
			})
			if err != nil {
				t.Fatal(err)
			}
			env := map[string]string{}
			for _, entry := range plan.Environment {
				key, value, ok := splitEnvironment(entry)
				if !ok {
					t.Fatalf("bad env %q", entry)
				}
				env[strings.ToUpper(key)] = value
			}
			for _, key := range []string{"_PATCHER_RES_PATH_", "_PATCHER_SDK_PATH_", "_PATCHER_CONFIG_PATH_", "_PATCHER_USERDATA_PATH_", "_PATCHER_LOG_PATH_"} {
				if env[key] == "" {
					t.Fatalf("missing %s in %+v", key, env)
				}
			}
		})
	}
}

func TestInspectLinuxResolvesWineZBridgePointer(t *testing.T) {
	f := newLinuxInstall(t)
	pointer := `Z:` + strings.ReplaceAll(filepath.Clean(f.bridge), "/", `\`)
	writeLinuxTestFile(t, f.pointer, pointer)
	got, err := InspectLocal(context.Background(), f.root)
	if err != nil {
		t.Fatalf("inspect with Z: pointer: %v", err)
	}
	if got.Bridge != f.bridge {
		t.Fatalf("bridge = %q, want %q", got.Bridge, f.bridge)
	}
}

func sha256LinuxFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(data)
	return strings.ToUpper(hex.EncodeToString(sum[:]))
}

func TestBuildPlanLinuxFHDLayout(t *testing.T) {
	f := newLinuxInstall(t)
	info, err := InspectLocal(context.Background(), f.root)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := BuildPlan(BuildOptions{
		Root:         f.root,
		Bridge:       f.bridge,
		PipeName:     `\\.\pipe\Collapse.NTE.Login.test`,
		LogDirectory: filepath.Join(t.TempDir(), "logs"),
		Patcher:      info.Patcher,
	})
	if err != nil {
		t.Fatal(err)
	}
	if plan.Image != f.game {
		t.Fatalf("image = %q, want %q", plan.Image, f.game)
	}
	if plan.Directory != filepath.Join(f.root, "fhd") {
		t.Fatalf("directory = %q", plan.Directory)
	}
	if plan.CommandLine != RequiredArguments+" --saveddirsuffix=Fhd" {
		t.Fatalf("command line = %q", plan.CommandLine)
	}
	env := map[string]string{}
	for _, entry := range plan.Environment {
		key, value, ok := splitEnvironment(entry)
		if !ok {
			t.Fatalf("bad environment entry %q", entry)
		}
		env[strings.ToUpper(key)] = value
	}
	want := map[string]string{
		"_PATCHER_RES_PATH_":      filepath.Join(f.root, "fhd"),
		"_PATCHER_SDK_PATH_":      filepath.Join(f.root, "NTELauncher", "UserData", "Patcher", "fhd", "PatcherSDK"),
		"_PATCHER_CONFIG_PATH_":   filepath.Join(f.root, "NTELauncher", "ResFilesM", "1289", "PatcherConfig", "fhd"),
		"_PATCHER_USERDATA_PATH_": filepath.Join(f.root, "NTELauncher", "UserData"),
		"_PATCHER_LOG_PATH_":      filepath.Join(f.root, "NTELauncher", "UserData", "Log"),
	}
	for key, value := range want {
		if env[key] != value {
			t.Fatalf("%s = %q, want %q", key, env[key], value)
		}
	}
}

func TestInspectLinuxHDLayoutAndBuildPlan(t *testing.T) {
	root := filepath.Join(t.TempDir(), "hd install")
	bin := filepath.Join(root, "hd", "Client", "WindowsNoEditor", "HT", "Binaries", "Win64")
	game := filepath.Join(bin, "HTGame.exe")
	bridge := filepath.Join(root, "NTELauncher", "WPGameClientSDK_64.dll")
	writeLinuxTestFile(t, game, "game-placeholder")
	writeLinuxTestFile(t, filepath.Join(root, "NTELauncher", "NTEGame.exe"), "launcher-placeholder")
	writeLinuxTestFile(t, filepath.Join(root, "NTELauncher", "Config", "Config.ini"), "[General]\nOneAppId=1289\n")
	writeLinuxTestFile(t, bridge, "bridge-placeholder")
	writeLinuxTestFile(t, filepath.Join(bin, "GameLauncher.config"), bridge)
	writeLinuxTestFile(t, filepath.Join(root, "NTELauncher", "UserData", "Patcher", "hd", "PatcherSDK", "config.xml"), "<config><ResVersion>1.6.10</ResVersion></config>")
	patcherConfig := filepath.Join(root, "NTELauncher", "ResFilesM", "1289", "PatcherConfig")
	writeLinuxTestFile(t, filepath.Join(patcherConfig, "PatcherPath.json"), "{}")
	writeLinuxTestFile(t, filepath.Join(patcherConfig, "hd", "PatcherConfig.json"), `{"appId":"1289"}`)
	// Residual empty FHD tree must not override the working HD layout.
	if err := os.MkdirAll(filepath.Join(root, "fhd", "Client", "WindowsNoEditor"), 0o700); err != nil {
		t.Fatal(err)
	}
	info, err := InspectLocal(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	if info.GameExecutable != game || info.InstalledVersion != "1.6.10" || info.Layout != "hd" {
		t.Fatalf("hd inspect = %+v", info)
	}
	wantPatcher := PatcherPaths{
		Res: filepath.Join(root, "hd"), SDK: filepath.Join(root, "NTELauncher", "UserData", "Patcher", "hd", "PatcherSDK"),
		Config: filepath.Join(patcherConfig, "hd"), UserData: filepath.Join(root, "NTELauncher", "UserData"), Log: filepath.Join(root, "NTELauncher", "UserData", "Log"),
	}
	if info.Patcher != wantPatcher {
		t.Fatalf("hd patcher = %+v, want %+v", info.Patcher, wantPatcher)
	}
	if got, err := ResolveInstallRoot(filepath.Join(root, "hd", "Client")); err != nil || got != root {
		t.Fatalf("resolve hd client = %q %v", got, err)
	}
	plan, err := BuildPlan(BuildOptions{Root: root, Bridge: bridge, PipeName: `\\.\pipe\test`, LogDirectory: filepath.Join(t.TempDir(), "logs"), Layout: info.Layout, Patcher: info.Patcher})
	if err != nil {
		t.Fatal(err)
	}
	if plan.Image != game || plan.Directory != filepath.Join(root, "hd") || plan.CommandLine != RequiredArguments+" --saveddirsuffix=Hd" {
		t.Fatalf("hd plan = %+v", plan)
	}
}

func TestReadPatcherFHDDoesNotFallBackToLegacyConfig(t *testing.T) {
	f := newLinuxInstall(t)
	dir := filepath.Join(f.root, "NTELauncher", "ResFilesM", "1289", "PatcherConfig")
	writeLinuxTestFile(t, filepath.Join(dir, "PatcherConfig.json"), `{"appId":"1289"}`)
	if err := os.Remove(filepath.Join(dir, "fhd", "PatcherConfig.json")); err != nil {
		t.Fatal(err)
	}
	if p := readPatcher(f.root); p != (PatcherPaths{}) {
		t.Fatalf("FHD layout fell back to legacy patcher config: %+v", p)
	}
}

func TestBuildPlanLinuxLegacyLayoutHasNoSavedDirSuffix(t *testing.T) {
	f := newLinuxInstall(t)
	legacyBin := filepath.Join(f.root, "Client", "WindowsNoEditor", "HT", "Binaries", "Win64")
	writeLinuxTestFile(t, filepath.Join(legacyBin, "HTGame.exe"), "legacy-game-placeholder")
	writeLinuxTestFile(t, filepath.Join(legacyBin, "GameLauncher.config"), "C:/Neverness To Everness/NTELauncher/WPGameClientSDK_64.dll\r\n")
	if err := os.Remove(f.game); err != nil {
		t.Fatal(err)
	}
	plan, err := BuildPlan(BuildOptions{
		Root:                f.root,
		Bridge:              f.bridge,
		PipeName:            `\\.\pipe\Collapse.NTE.Login.test`,
		LogDirectory:        filepath.Join(t.TempDir(), "logs"),
		AdditionalArguments: "-dx12",
	})
	if err != nil {
		t.Fatal(err)
	}
	if plan.Image != filepath.Join(legacyBin, "HTGame.exe") || plan.Directory != filepath.Join(f.root, "Client") {
		t.Fatalf("legacy layout: %+v", plan)
	}
	if plan.CommandLine != RequiredArguments+" -dx12" {
		t.Fatalf("command line = %q", plan.CommandLine)
	}
}

func TestResolveBridgePathRejectsTraversalAndEscapes(t *testing.T) {
	f := newLinuxInstall(t)
	// Lexical traversal out of the game root.
	writeLinuxTestFile(t, f.pointer, "C:/Neverness To Everness/../outside/WPGameClientSDK_64.dll\n")
	if _, err := InspectLocal(context.Background(), f.root); !errors.Is(err, ErrFilesMissing) {
		t.Fatalf("traversal error = %v, want ErrFilesMissing", err)
	}

	// Wrong basename is always rejected.
	writeLinuxTestFile(t, f.pointer, "C:/Neverness To Everness/NTELauncher/other.dll\n")
	if _, err := InspectLocal(context.Background(), f.root); !errors.Is(err, ErrFilesMissing) {
		t.Fatalf("wrong DLL error = %v, want ErrFilesMissing", err)
	}

	// A symlink inside the root pointing outside must not be hashed.
	writeLinuxTestFile(t, f.pointer, "C:/Neverness To Everness/NTELauncher/WPGameClientSDK_64.dll\n")
	outside := filepath.Join(t.TempDir(), "WPGameClientSDK_64.dll")
	writeLinuxTestFile(t, outside, "outside-placeholder")
	if err := os.Remove(f.bridge); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, f.bridge); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if _, err := InspectLocal(context.Background(), f.root); !errors.Is(err, ErrFilesMissing) {
		t.Fatalf("symlink escape error = %v, want ErrFilesMissing", err)
	}
}

func TestResolveBridgePathRequiresDriveCUnderRoot(t *testing.T) {
	f := newLinuxInstall(t)
	outsideRoot := filepath.Join(t.TempDir(), "Neverness To Everness")
	if err := os.Rename(f.root, outsideRoot); err != nil {
		t.Fatal(err)
	}
	// root is no longer below a drive_c component, so C: cannot be mapped safely.
	if _, err := InspectLocal(context.Background(), outsideRoot); !errors.Is(err, ErrFilesMissing) {
		t.Fatalf("missing drive_c error = %v, want ErrFilesMissing", err)
	}
}

func TestResolveInstallRootAcceptsSupportedFHDSelections(t *testing.T) {
	f := newLinuxInstall(t)
	selections := []string{
		f.root,
		filepath.Join(f.root, "fhd"),
		filepath.Join(f.root, "fhd", "Client"),
		filepath.Join(f.root, "fhd", "Client", "WindowsNoEditor"),
		f.game,
		filepath.Join(f.root, "NTELauncher"),
		filepath.Join(f.root, "NTELauncher", "NTEGame.exe"),
	}
	for _, selected := range selections {
		root, err := ResolveInstallRoot(selected)
		if err != nil {
			t.Fatalf("ResolveInstallRoot(%q) error: %v", selected, err)
		}
		if root != f.root {
			t.Fatalf("ResolveInstallRoot(%q) = %q, want %q", selected, root, f.root)
		}
		info, err := InspectLocal(context.Background(), root)
		if err != nil || info.Root != f.root {
			t.Fatalf("InspectLocal(%q) = %+v, %v", root, info, err)
		}
	}
}

func TestResolveInstallRootAcceptsLegacyClientSelections(t *testing.T) {
	f := newLinuxInstall(t)
	legacyBin := filepath.Join(f.root, "Client", "WindowsNoEditor", "HT", "Binaries", "Win64")
	writeLinuxTestFile(t, filepath.Join(legacyBin, "HTGame.exe"), "legacy-game-placeholder")
	writeLinuxTestFile(t, filepath.Join(legacyBin, "GameLauncher.config"), "C:/Neverness To Everness/NTELauncher/WPGameClientSDK_64.dll\r\n")
	if err := os.Remove(f.game); err != nil {
		t.Fatal(err)
	}
	selections := []string{
		f.root,
		filepath.Join(f.root, "Client"),
		filepath.Join(f.root, "Client", "WindowsNoEditor"),
		filepath.Join(legacyBin, "HTGame.exe"),
	}
	for _, selected := range selections {
		root, err := ResolveInstallRoot(selected)
		if err != nil || root != f.root {
			t.Fatalf("ResolveInstallRoot(%q) = %q, %v; want %q", selected, root, err, f.root)
		}
		if _, err := InspectLocal(context.Background(), root); err != nil {
			t.Fatalf("InspectLocal(%q) error: %v", root, err)
		}
	}
}

func TestResolveInstallRootRejectsUnsupportedSelections(t *testing.T) {
	if _, err := ResolveInstallRoot("relative/game"); !errors.Is(err, ErrFilesMissing) {
		t.Fatalf("relative path error = %v, want ErrFilesMissing", err)
	}
	if _, err := ResolveInstallRoot(filepath.Join(t.TempDir(), "HTGame.exe")); !errors.Is(err, ErrFilesMissing) {
		t.Fatalf("stray executable error = %v, want ErrFilesMissing", err)
	}
}

func TestExplicitPrefixPreflightDoesNotFallBackToInferredPrefix(t *testing.T) {
	f := newLinuxInstall(t)
	prefixB := filepath.Join(t.TempDir(), "prefixB")
	writeLinuxTestFile(t, filepath.Join(prefixB, "drive_c", "placeholder"), "not the game")
	if _, err := InspectLocalWithPrefix(context.Background(), f.root, prefixB); !errors.Is(err, ErrFilesMissing) {
		t.Fatalf("InspectLocalWithPrefix with explicit empty prefix B error = %v, want ErrFilesMissing", err)
	}
	if err := ValidateLayoutLaunchWithPrefix(f.root, "fhd", prefixB); !errors.Is(err, ErrFilesMissing) {
		t.Fatalf("ValidateLayoutLaunchWithPrefix with explicit empty prefix B error = %v, want ErrFilesMissing", err)
	}
	if _, err := InspectLocalWithPrefix(context.Background(), f.root, ""); err != nil {
		t.Fatalf("unspecified prefix should still infer the enclosing prefix: %v", err)
	}
}

func TestBrokenDosdevicesMappingIsWindowsRootMismatch(t *testing.T) {
	f := newLinuxInstall(t)
	if err := os.MkdirAll(filepath.Join(f.prefix, "dosdevices"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(t.TempDir(), "missing-target"), filepath.Join(f.prefix, "dosdevices", "c:")); err != nil {
		t.Fatal(err)
	}
	if _, err := InspectLocalWithPrefix(context.Background(), f.root, f.prefix); !errors.Is(err, ErrWindowsRootMismatch) || errors.Is(err, ErrFilesMissing) {
		t.Fatalf("InspectLocalWithPrefix broken dosdevices error = %v, want ErrWindowsRootMismatch only", err)
	}
	if err := ValidateLayoutLaunchWithPrefix(f.root, "fhd", f.prefix); !errors.Is(err, ErrWindowsRootMismatch) || errors.Is(err, ErrFilesMissing) {
		t.Fatalf("ValidateLayoutLaunchWithPrefix broken dosdevices error = %v, want ErrWindowsRootMismatch only", err)
	}
	// An ordinary missing bridge/pointer remains ErrFilesMissing.
	f2 := newLinuxInstall(t)
	if err := os.Remove(f2.bridge); err != nil {
		t.Fatal(err)
	}
	if _, err := InspectLocalWithPrefix(context.Background(), f2.root, f2.prefix); !errors.Is(err, ErrFilesMissing) || errors.Is(err, ErrWindowsRootMismatch) {
		t.Fatalf("InspectLocalWithPrefix missing bridge error = %v, want ErrFilesMissing", err)
	}
}

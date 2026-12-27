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
	plan, err := BuildPlan(BuildOptions{
		Root:         f.root,
		Bridge:       f.bridge,
		PipeName:     `\\.\pipe\Collapse.NTE.Login.test`,
		LogDirectory: filepath.Join(t.TempDir(), "logs"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if plan.Image != f.game {
		t.Fatalf("image = %q, want %q", plan.Image, f.game)
	}
	if plan.Directory != filepath.Join(f.root, "fhd", "Client") {
		t.Fatalf("directory = %q", plan.Directory)
	}
	if plan.CommandLine != RequiredArguments+" --saveddirsuffix=Fhd" {
		t.Fatalf("command line = %q", plan.CommandLine)
	}
}

func TestBuildPlanLinuxLegacyLayoutHasNoSavedDirSuffix(t *testing.T) {
	f := newLinuxInstall(t)
	legacyBin := filepath.Join(f.root, "Client", "WindowsNoEditor", "HT", "Binaries", "Win64")
	writeLinuxTestFile(t, filepath.Join(legacyBin, "HTGame.exe"), "legacy-game-placeholder")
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

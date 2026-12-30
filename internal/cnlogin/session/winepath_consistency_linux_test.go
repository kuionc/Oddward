//go:build linux

// SPDX-License-Identifier: GPL-3.0-or-later

package session

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/nerv-base/Oddward/internal/cnlogin/accounts"
	"github.com/nerv-base/Oddward/internal/cnlogin/launch"
	"github.com/nerv-base/Oddward/internal/cnlogin/runner"
)

func TestRemappedZPathsAgreeForRootHelperPointerAndPreflight(t *testing.T) {
	base := t.TempDir()
	prefix := filepath.Join(base, "prefix")
	prefixDriveC := filepath.Join(prefix, "drive_c")
	dosdevices := filepath.Join(prefix, "dosdevices")
	mapped := filepath.Join(base, "mapped")
	root := filepath.Join(mapped, "Games", "NTE")
	for _, dir := range []string{prefixDriveC, dosdevices, root} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(mapped, filepath.Join(dosdevices, "z:")); err != nil {
		t.Fatal(err)
	}
	helper := filepath.Join(mapped, "helper.exe")
	writeLinuxSessionFile(t, helper, "helper", 0o700)
	// Populate a minimal launchable install with a Z: bridge pointer.
	client := filepath.Join(root, "fhd", "Client")
	bin := filepath.Join(client, "WindowsNoEditor", "HT", "Binaries", "Win64")
	bridge := filepath.Join(root, "NTELauncher", "WPGameClientSDK_64.dll")
	writeLinuxSessionFile(t, filepath.Join(bin, "HTGame.exe"), "game", 0o644)
	writeLinuxSessionFile(t, filepath.Join(root, "NTELauncher", "NTEGame.exe"), "launcher", 0o644)
	writeLinuxSessionFile(t, filepath.Join(root, "NTELauncher", "Config", "Config.ini"), "[General]\nOneAppId=1289\n", 0o644)
	writeLinuxSessionFile(t, bridge, "bridge", 0o644)
	writeLinuxSessionFile(t, filepath.Join(bin, "GameLauncher.config"), `Z:\Games\NTE\NTELauncher\WPGameClientSDK_64.dll`+"\n", 0o644)
	writeLinuxSessionFile(t, filepath.Join(root, "NTELauncher", "UserData", "Patcher", "fhd", "PatcherSDK", "config.xml"), "<config><ResVersion>1.6.9</ResVersion></config>", 0o644)
	patcherConfig := filepath.Join(root, "NTELauncher", "ResFilesM", "1289", "PatcherConfig")
	writeLinuxSessionFile(t, filepath.Join(patcherConfig, "PatcherPath.json"), "{}", 0o644)
	writeLinuxSessionFile(t, filepath.Join(patcherConfig, "fhd", "PatcherConfig.json"), `{"appId":"1289"}`, 0o644)

	plan, err := Prepare(context.Background(), Config{
		Root: root, Accounts: accounts.NewMemoryStore(),
		Proton: &ProtonConfig{Path: "/tmp/proton", CompatData: prefix, HelperPath: helper},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer plan.Close()
	if plan.windowsRoot != `Z:\Games\NTE` {
		t.Fatalf("game root mapping = %q, want Z:\\Games\\NTE", plan.windowsRoot)
	}
	helperWin, err := runner.ToWindowsPath(prefix, helper)
	if err != nil || helperWin != `Z:\helper.exe` {
		t.Fatalf("helper mapping = %q, %v; want Z:\\helper.exe", helperWin, err)
	}
	info, err := launch.InspectLocalWithPrefix(context.Background(), root, prefix)
	if err != nil || info.Bridge != bridge {
		t.Fatalf("pointer preflight = %+v, %v", info, err)
	}

	// A helper or game root outside the remapped Z target has no Windows
	// path in this prefix and must fail closed.
	outside := filepath.Join(base, "outside")
	if err := os.MkdirAll(outside, 0o700); err != nil {
		t.Fatal(err)
	}
	outsideHelper := filepath.Join(outside, "helper.exe")
	writeLinuxSessionFile(t, outsideHelper, "helper", 0o700)
	if _, err := runner.ToWindowsPath(prefix, outsideHelper); err == nil {
		t.Fatal("helper outside remapped Z was accepted")
	}
	outsideRoot := filepath.Join(outside, "NTE")
	if err := os.MkdirAll(outsideRoot, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := launch.ResolveWindowsRoot(outsideRoot, prefix, ""); err == nil {
		t.Fatal("game root outside remapped Z was accepted")
	}
}

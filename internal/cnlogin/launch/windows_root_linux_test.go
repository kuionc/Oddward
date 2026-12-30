//go:build linux

// SPDX-License-Identifier: GPL-3.0-or-later

package launch

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nerv-base/Oddward/internal/cnlogin/winepath"
)

func windowsRootFixture(t *testing.T) (prefixA, prefixB, root string) {
	t.Helper()
	base := t.TempDir()
	prefixA = filepath.Join(base, "prefixA")
	prefixB = filepath.Join(base, "prefixB")
	if err := os.MkdirAll(filepath.Join(prefixA, "drive_c"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(prefixB, "drive_c"), 0o700); err != nil {
		t.Fatal(err)
	}
	root = filepath.Join(prefixA, "drive_c", "Neverness To Everness")
	if err := os.MkdirAll(root, 0o700); err != nil {
		t.Fatal(err)
	}
	return prefixA, prefixB, root
}

func TestResolveWindowsRootAutoMappingUsesSelectedPrefixOnly(t *testing.T) {
	prefixA, prefixB, root := windowsRootFixture(t)
	if got, err := ResolveWindowsRoot(root, prefixA, ""); err != nil || got != `C:\Neverness To Everness` {
		t.Fatalf("prefix A mapping = %q, %v", got, err)
	}
	got, err := ResolveWindowsRoot(root, prefixB, "")
	if err != nil || !strings.HasPrefix(got, `Z:\`) || !strings.HasSuffix(got, "Neverness To Everness") {
		t.Fatalf("prefix B mapping = %q, %v; want Z: fallback", got, err)
	}
	if _, err := ResolveWindowsRoot(root, prefixB, `C:\Neverness To Everness`); !errors.Is(err, ErrWindowsRootMismatch) {
		t.Fatalf("mismatched explicit C root = %v, want ErrWindowsRootMismatch", err)
	}
	if _, err := ResolveWindowsRoot(root, prefixA, `C:\Neverness To Everness`); err != nil {
		t.Fatalf("matching explicit C root failed: %v", err)
	}
}

func TestResolveWindowsRootStandardPFXAndExplicitZ(t *testing.T) {
	base := t.TempDir()
	prefix := filepath.Join(base, "steam-prefix")
	root := filepath.Join(prefix, "pfx", "drive_c", "Games", "NTE")
	if err := os.MkdirAll(root, 0o700); err != nil {
		t.Fatal(err)
	}
	if got, err := ResolveWindowsRoot(root, prefix, ""); err != nil || got != `C:\Games\NTE` {
		t.Fatalf("pfx mapping = %q, %v", got, err)
	}
	zpath := `Z:` + strings.ReplaceAll(root, "/", `\`)
	if got, err := ResolveWindowsRoot(root, prefix, zpath); err != nil || got != zpath {
		t.Fatalf("explicit Z mapping = %q, %v; want %q", got, err, zpath)
	}
	if _, err := ResolveWindowsRoot(root, prefix, `Z:\different\path`); !errors.Is(err, ErrWindowsRootMismatch) {
		t.Fatalf("mismatched Z root = %v, want ErrWindowsRootMismatch", err)
	}
	if _, err := ResolveWindowsRoot(root, prefix, "relative\\game"); !errors.Is(err, ErrWindowsRootMismatch) {
		t.Fatalf("relative explicit root = %v, want ErrWindowsRootMismatch", err)
	}
}

func TestResolveWindowsRootValidatesDosdevicesDrive(t *testing.T) {
	base := t.TempDir()
	prefix := filepath.Join(base, "prefix")
	if err := os.MkdirAll(filepath.Join(prefix, "drive_c"), 0o700); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(base, "other")
	root := filepath.Join(other, "NTE")
	if err := os.MkdirAll(root, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(prefix, "dosdevices"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(other, filepath.Join(prefix, "dosdevices", "d:")); err != nil {
		t.Fatal(err)
	}
	if got, err := ResolveWindowsRoot(root, prefix, `D:\NTE`); err != nil || got != `D:\NTE` {
		t.Fatalf("dosdevices D mapping = %q, %v", got, err)
	}
	if got, err := ResolveWindowsRoot(root, prefix, ""); err != nil || !strings.HasPrefix(got, `Z:\`) {
		t.Fatalf("outside prefix auto mapping = %q, %v; want Z:", got, err)
	}
}

func TestResolveWindowsRootUsesDosdevicesZMapping(t *testing.T) {
	for _, layout := range []string{"faugus", "pfx"} {
		t.Run(layout, func(t *testing.T) {
			base := t.TempDir()
			prefix := filepath.Join(base, "prefix")
			dosdevices := filepath.Join(prefix, "dosdevices")
			if layout == "pfx" {
				dosdevices = filepath.Join(prefix, "pfx", "dosdevices")
			}
			if err := os.MkdirAll(filepath.Join(prefix, "drive_c"), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(dosdevices, 0o700); err != nil {
				t.Fatal(err)
			}
			mapped := filepath.Join(base, "mapped")
			root := filepath.Join(mapped, "Games", "NTE")
			if err := os.MkdirAll(root, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(mapped, filepath.Join(dosdevices, "z:")); err != nil {
				t.Fatal(err)
			}
			if got, err := ResolveWindowsRoot(root, prefix, ""); err != nil || got != `Z:\Games\NTE` {
				t.Fatalf("auto remapped Z mapping = %q, %v; want Z:\\Games\\NTE", got, err)
			}
			if got, err := ResolveWindowsRoot(root, prefix, `Z:\Games\NTE`); err != nil || got != `Z:\Games\NTE` {
				t.Fatalf("explicit remapped Z mapping = %q, %v", got, err)
			}
			if _, err := ResolveWindowsRoot(root, prefix, `Z:\Other\NTE`); !errors.Is(err, ErrWindowsRootMismatch) {
				t.Fatalf("mismatched explicit remapped Z = %v, want ErrWindowsRootMismatch", err)
			}
			outside := filepath.Join(base, "outside", "NTE")
			if err := os.MkdirAll(outside, 0o700); err != nil {
				t.Fatal(err)
			}
			if _, err := ResolveWindowsRoot(outside, prefix, ""); !errors.Is(err, ErrWindowsRootMismatch) {
				t.Fatalf("outside remapped Z auto mapping = %v, want ErrWindowsRootMismatch", err)
			}
			if _, err := ResolveWindowsRoot(outside, prefix, `Z:\outside\NTE`); !errors.Is(err, ErrWindowsRootMismatch) {
				t.Fatalf("outside remapped Z explicit mapping = %v, want ErrWindowsRootMismatch", err)
			}
			if err := os.Remove(filepath.Join(dosdevices, "z:")); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(filepath.Join(base, "missing-target"), filepath.Join(dosdevices, "z:")); err != nil {
				t.Fatal(err)
			}
			if _, err := ResolveWindowsRoot(root, prefix, ""); !errors.Is(err, ErrWindowsRootMismatch) {
				t.Fatalf("broken Z mapping = %v, want ErrWindowsRootMismatch", err)
			}
		})
	}
}

func TestResolveWindowsRootAllowsUninitializedDefaultPrefix(t *testing.T) {
	base := t.TempDir()
	prefix := filepath.Join(base, "not-created-yet", "prefix")
	root := filepath.Join(base, "Games", "NTE")
	if err := os.MkdirAll(root, 0o700); err != nil {
		t.Fatal(err)
	}
	got, err := ResolveWindowsRoot(root, prefix, "")
	want := `Z:` + strings.ReplaceAll(root, "/", `\`)
	if err != nil || got != want {
		t.Fatalf("uninitialized prefix mapping = %q, %v; want %q", got, err, want)
	}
	client := filepath.Join(root, "fhd", "Client")
	bin := filepath.Join(client, "WindowsNoEditor", "HT", "Binaries", "Win64")
	f := linuxInstall{
		root: root, game: filepath.Join(bin, "HTGame.exe"),
		pointer: filepath.Join(bin, "GameLauncher.config"),
		bridge:  filepath.Join(root, "NTELauncher", "WPGameClientSDK_64.dll"),
		version: filepath.Join(root, "NTELauncher", "UserData", "Patcher", "fhd", "PatcherSDK", "config.xml"),
	}
	writeLinuxTestFile(t, f.game, "game-placeholder")
	writeLinuxTestFile(t, filepath.Join(root, "NTELauncher", "NTEGame.exe"), "launcher-placeholder")
	writeLinuxTestFile(t, filepath.Join(root, "NTELauncher", "Config", "Config.ini"), "[General]\nOneAppId=1289\n")
	writeLinuxTestFile(t, f.bridge, "bridge-placeholder")
	writeLinuxTestFile(t, f.pointer, `Z:`+strings.ReplaceAll(filepath.Clean(f.bridge), "/", `\`)+"\n")
	writeLinuxTestFile(t, f.version, "<config><ResVersion>1.6.9</ResVersion></config>")
	patcherConfig := filepath.Join(root, "NTELauncher", "ResFilesM", "1289", "PatcherConfig")
	writeLinuxTestFile(t, filepath.Join(patcherConfig, "PatcherPath.json"), "{}")
	writeLinuxTestFile(t, filepath.Join(patcherConfig, "fhd", "PatcherConfig.json"), `{"appId":"1289"}`)
	if info, err := InspectLocalWithPrefix(context.Background(), f.root, prefix); err != nil || info.Bridge != f.bridge {
		t.Fatalf("first launch preflight with uninitialized prefix = %+v, %v", info, err)
	}
}

func TestResolveWindowsRootAutoMappingUsesRemappedDRive(t *testing.T) {
	base := t.TempDir()
	prefix := filepath.Join(base, "prefix")
	if err := os.MkdirAll(filepath.Join(prefix, "drive_c"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(prefix, "dosdevices"), 0o700); err != nil {
		t.Fatal(err)
	}
	zTarget := filepath.Join(base, "z-target")
	if err := os.MkdirAll(zTarget, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(zTarget, filepath.Join(prefix, "dosdevices", "z:")); err != nil {
		t.Fatal(err)
	}
	installParent := filepath.Join(base, "d-drive")
	root := filepath.Join(installParent, "Games", "NTE")
	if err := os.MkdirAll(root, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(installParent, filepath.Join(prefix, "dosdevices", "d:")); err != nil {
		t.Fatal(err)
	}
	want := `D:\Games\NTE`
	if got, err := ResolveWindowsRoot(root, prefix, ""); err != nil || got != want {
		t.Fatalf("auto D: mapping = %q, %v; want %q", got, err, want)
	}
	if got, err := ResolveWindowsRoot(root, prefix, want); err != nil || got != want {
		t.Fatalf("explicit D: mapping = %q, %v; want %q", got, err, want)
	}
	if got, err := winepath.HostToWindows(prefix, root); err != nil || got != want {
		t.Fatalf("shared host mapping = %q, %v; want %q", got, err, want)
	}
}

func TestResolveWindowsRootAutoMappingStillRejectsBrokenMapping(t *testing.T) {
	base := t.TempDir()
	prefix := filepath.Join(base, "prefix")
	if err := os.MkdirAll(filepath.Join(prefix, "drive_c"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(prefix, "dosdevices"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(base, "missing"), filepath.Join(prefix, "dosdevices", "z:")); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(prefix, "dosdevices", "d:"), 0o700); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(base, "Games", "NTE")
	if err := os.MkdirAll(root, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := ResolveWindowsRoot(root, prefix, ""); !errors.Is(err, ErrWindowsRootMismatch) {
		t.Fatalf("broken Z mapping auto error = %v, want ErrWindowsRootMismatch", err)
	}
}

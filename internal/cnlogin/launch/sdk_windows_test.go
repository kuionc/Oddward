// SPDX-License-Identifier: GPL-3.0-or-later
package launch

import (
	"bytes"
	"context"
	"crypto/md5"
	"debug/pe"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nerv-base/Oddward/internal/cnlogin/cnproto"
	"github.com/nerv-base/Oddward/internal/launcherfiles"
)

const bridgeStrings = "\x002.0.9.0\x00\x00GIT_VERSION 2.0.9.0.abcdef1\x00\x002.0.9.0.abcdef1\x00"

func TestRegistrationVersionEvidence(t *testing.T) {
	for _, data := range []string{
		"", "2.0.9.0", strings.ReplaceAll(bridgeStrings, "2.0.9.0", "2.0.10.0"),
		strings.Replace(bridgeStrings, "2.0.9.0", "2.0.8.0", 1),
		strings.Replace(bridgeStrings, "abcdef1", "xxxxxxx", 1),
		bridgeStrings + "GIT_VERSION 2.0.8.0.1234567\x00",
		bridgeStrings + "\x002.0.8.0\x00",
		bridgeStrings + "\x002.0.10.0\x00",
		strings.TrimSuffix(bridgeStrings, "2.0.9.0.abcdef1\x00"),
	} {
		if got := registrationVersion([]byte(data)); got != "" {
			t.Errorf("accepted %q as %q", data, got)
		}
	}
	if got := registrationVersion([]byte(bridgeStrings)); got != "2.0.9.0" {
		t.Fatal(got)
	}
}

// A small non-executable PE fixture. Only tests supply a synthetic signer.
func bridgeImage(t *testing.T, data string) string {
	t.Helper()
	var b bytes.Buffer
	dos := make([]byte, 96)
	copy(dos, "MZ")
	dos[60] = 96
	b.Write(dos)
	b.WriteString("PE\x00\x00")
	h := pe.FileHeader{Machine: pe.IMAGE_FILE_MACHINE_AMD64, Characteristics: pe.IMAGE_FILE_DLL, NumberOfSections: 1}
	s := pe.SectionHeader32{PointerToRawData: 160, SizeOfRawData: uint32(len(data)), Characteristics: pe.IMAGE_SCN_MEM_READ}
	copy(s.Name[:], ".rdata")
	for _, v := range []any{h, s} {
		if err := binary.Write(&b, binary.LittleEndian, v); err != nil {
			t.Fatal(err)
		}
	}
	b.WriteString(data)
	return b.String()
}

func TestSDKDiscovery(t *testing.T) {
	f := newFakeInstall(t)
	dir := filepath.Dir(f.launcher)
	dll := filepath.Join(dir, "WPGameClientSDK_64.dll")
	writeFile(t, f.pointer, dll)
	const exe = "launcher-placeholder"
	entry := func(s string) launcherfiles.File {
		return launcherfiles.File{Size: int64(len(s)), MD5: fmt.Sprintf("%x", md5.Sum([]byte(s)))}
	}
	for _, name := range []string{"valid", "unsigned exe", "unsigned dll", "wrong exe", "wrong dll", "wrong size", "unavailable", "unknown protocol", "outside", "cancelled"} {
		t.Run(name, func(t *testing.T) {
			data := bridgeStrings
			if name == "unknown protocol" {
				data = strings.ReplaceAll(data, "2.0.9.0", "2.0.11.0")
			}
			image := bridgeImage(t, data)
			writeFile(t, dll, image)
			writeFile(t, f.pointer, dll)
			if name == "outside" {
				writeFile(t, f.bridge, image)
				writeFile(t, f.pointer, f.bridge)
			}
			pair := launcherfiles.SDKPair{Version: "1.0.7.9999_1", Launcher: entry(exe), Bridge: entry(image)}
			switch name {
			case "wrong exe":
				pair.Launcher.MD5 = strings.Repeat("1", 32)
			case "wrong dll":
				pair.Bridge.MD5 = strings.Repeat("2", 32)
			case "wrong size":
				pair.Bridge.Size++
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			calls, checks := 0, 0
			d := sdkDiscovery{verify: func(file *os.File) bool {
				checks++
				return !(name == "unsigned exe" && file.Name() == f.launcher || name == "unsigned dll" && file.Name() == dll)
			}, fetch: func(context.Context) (launcherfiles.SDKPair, error) {
				calls++
				if name == "unavailable" {
					return launcherfiles.SDKPair{}, context.DeadlineExceeded
				}
				if name == "cancelled" {
					cancel()
				}
				return pair, nil
			}}
			got, err := inspect(ctx, f.root, d.resolve)
			if name != "valid" {
				if err == nil {
					t.Fatal("accepted invalid discovery")
				}
				if (strings.HasPrefix(name, "unsigned") || name == "outside" || name == "unknown protocol") && calls != 0 {
					t.Fatal("unnecessary network request")
				}
				if d.verified(cnproto.Profile{LauncherSHA256: sha256Upper(exe), BridgeSHA256: sha256Upper(image), SDKVersion: "2.0.9.0", Name: "Auto-" + pair.Version}) {
					t.Fatal("failed discovery cached")
				}
				return
			}
			if err != nil || got.Profile.SDKVersion != "2.0.9.0" || !d.verified(got.Profile) {
				t.Fatalf("discovery: %+v %v", got.Profile, err)
			}
			forged := got.Profile
			forged.SDKVersion = "2.0.8.0"
			if d.verified(forged) || VerifiedProfile(got.Profile) {
				t.Fatal("unverified profile crossed trust boundary")
			}
			if _, err := inspect(ctx, f.root, d.resolve); err != nil || calls != 1 || checks != 2 {
				t.Fatalf("cache miss: %v calls=%d checks=%d", err, calls, checks)
			}
			writeFile(t, dll, image+"x")
			if _, err := inspect(ctx, f.root, d.resolve); err == nil {
				t.Fatal("accepted stale cache")
			}
		})
	}
}

func TestBuiltInSDKIsOffline(t *testing.T) {
	var d sdkDiscovery // no signer or network
	for _, p := range cnproto.KnownProfiles() {
		got, err := d.resolve(context.Background(), Info{}, p.LauncherSHA256, p.BridgeSHA256)
		if err != nil || got != p || !VerifiedProfile(got) {
			t.Fatalf("built-in profile: %+v %v", got, err)
		}
	}
}

func TestUnsignedComponentFailsBeforeFetch(t *testing.T) {
	f := newFakeInstall(t)
	dll := filepath.Join(filepath.Dir(f.launcher), "WPGameClientSDK_64.dll")
	writeFile(t, dll, bridgeImage(t, bridgeStrings))
	writeFile(t, f.pointer, dll)
	d := sdkDiscovery{verify: verifiedPublisher, fetch: func(context.Context) (launcherfiles.SDKPair, error) {
		t.Fatal("fetched manifest for unsigned files")
		return launcherfiles.SDKPair{}, nil
	}}
	if _, err := inspect(context.Background(), f.root, d.resolve); err != ErrUnsupportedSDK {
		t.Fatalf("unexpected error: %v", err)
	}
}

// Exercise discovery even if this build is already in the offline table.
// This only reads the selected install and public metadata, never launches.
func TestOfficialSDKDiscoveryReadOnly(t *testing.T) {
	root := os.Getenv("ODDWARD_SDK_CHECK_ROOT")
	if root == "" {
		t.Skip("set ODDWARD_SDK_CHECK_ROOT for the read-only official SDK probe")
	}
	ctx := context.Background()
	d := sdkDiscovery{
		verify: func(f *os.File) bool {
			if !verifiedPublisher(f) {
				t.Fatalf("publisher check failed: %s", filepath.Base(f.Name()))
			}
			return true
		},
		fetch: func(ctx context.Context) (launcherfiles.SDKPair, error) {
			pair, err := launcherfiles.FetchSDKPair(ctx)
			if err != nil {
				t.Fatalf("official manifest: %v", err)
			}
			return pair, nil
		},
	}
	info, err := inspect(ctx, root, func(ctx context.Context, info Info, a, b string) (cnproto.Profile, error) {
		return d.discover(ctx, info, sdkHashes{a, b})
	})
	if err != nil {
		t.Fatal(err)
	}
	p := info.Profile
	if cached, ok := d.cache.Load(sdkHashes{p.LauncherSHA256, p.BridgeSHA256}); !ok || cached != p {
		t.Fatal("not cached")
	}
	if known, err := cnproto.ResolveProfile(p.LauncherSHA256, p.BridgeSHA256); err == nil && known.SDKVersion != p.SDKVersion {
		t.Fatal("registration version mismatch")
	}
	t.Log(p.Name, p.SDKVersion)
}

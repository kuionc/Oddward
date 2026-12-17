// SPDX-License-Identifier: GPL-3.0-or-later

package launch

import (
	"bytes"
	"context"
	"crypto/md5"
	"crypto/sha256"
	"debug/pe"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"github.com/nerv-base/Oddward/internal/cnlogin/cnproto"
	"github.com/nerv-base/Oddward/internal/launcherfiles"
	"golang.org/x/sys/windows"
)

var officialSDK = sdkDiscovery{verify: verifiedPublisher, fetch: launcherfiles.FetchSDKPair}

type sdkDiscovery struct {
	verify func(*os.File) bool
	fetch  func(context.Context) (launcherfiles.SDKPair, error)
	cache  sync.Map // [sdkHashes]cnproto.Profile; never read from disk or IPC
}

type sdkHashes struct{ launcher, bridge string }

// VerifiedProfile is the host's independent check. Only this process's own
// inspection can extend the built-in table; a profile is not a bearer token.
func VerifiedProfile(p cnproto.Profile) bool { return officialSDK.verified(p) }

func (d *sdkDiscovery) verified(p cnproto.Profile) bool {
	if known, err := cnproto.ResolveProfile(p.LauncherSHA256, p.BridgeSHA256); err == nil {
		return known == p
	}
	cached, ok := d.cache.Load(sdkHashes{p.LauncherSHA256, p.BridgeSHA256})
	return ok && cached == p
}

func (d *sdkDiscovery) resolve(ctx context.Context, info Info, launcher, bridge string) (cnproto.Profile, error) {
	if p, err := cnproto.ResolveProfile(launcher, bridge); err == nil {
		return p, nil
	}
	if !strings.EqualFold(info.Bridge, filepath.Join(info.LauncherDirectory, "WPGameClientSDK_64.dll")) {
		return cnproto.Profile{}, ErrUnsupportedSDK
	}
	key := sdkHashes{launcher, bridge}
	if cached, ok := d.cache.Load(key); ok {
		return cached.(cnproto.Profile), nil
	}
	return d.discover(ctx, info, key)
}

func (d *sdkDiscovery) discover(ctx context.Context, info Info, key sdkHashes) (cnproto.Profile, error) {
	exe, _, err := d.component(ctx, info.LauncherExecutable, key.launcher, false)
	if err != nil {
		return cnproto.Profile{}, err
	}
	dll, version, err := d.component(ctx, info.Bridge, key.bridge, true)
	if err != nil {
		return cnproto.Profile{}, err
	}
	pair, err := d.fetch(ctx)
	if ctx.Err() != nil {
		return cnproto.Profile{}, ctx.Err()
	}
	if err != nil || !exe.matches(pair.Launcher) || !dll.matches(pair.Bridge) {
		return cnproto.Profile{}, ErrUnsupportedSDK
	}
	p := cnproto.Profile{Name: "Auto-" + pair.Version, SDKVersion: version, LauncherSHA256: key.launcher, BridgeSHA256: key.bridge}
	d.cache.Store(key, p)
	return p, nil
}

type componentDigest struct {
	size int64
	md5  string
}

func (c componentDigest) matches(f launcherfiles.File) bool {
	return c.size == f.Size && c.md5 == f.MD5
}

// Hold one non-writable handle across WinTrust, the full digest recheck
// and PE inspection. Never load or execute a DLL to get its version.
func (d *sdkDiscovery) component(ctx context.Context, path, want string, bridge bool) (componentDigest, string, error) {
	var zero componentDigest
	if err := ctx.Err(); err != nil {
		return zero, "", err
	}
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return zero, "", ErrUnsupportedSDK
	}
	h, err := windows.CreateFile(name, windows.GENERIC_READ, windows.FILE_SHARE_READ, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return zero, "", ErrUnsupportedSDK
	}
	f := os.NewFile(uintptr(h), path)
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Size() <= 0 || st.Size() > 128<<20 || !d.verify(f) {
		return zero, "", ErrUnsupportedSDK
	}
	if err := ctx.Err(); err != nil {
		return zero, "", err
	}
	sha, md := sha256.New(), md5.New()
	n, err := io.Copy(io.MultiWriter(sha, md), io.NewSectionReader(f, 0, st.Size()))
	if err != nil || n != st.Size() || fmt.Sprintf("%X", sha.Sum(nil)) != want {
		return zero, "", ErrUnsupportedSDK
	}
	var version string
	if bridge {
		version = bridgeVersion(f)
		if version == "" {
			return zero, "", ErrUnsupportedSDK
		}
	}
	return componentDigest{n, fmt.Sprintf("%x", md.Sum(nil))}, version, nil
}

func bridgeVersion(f *os.File) string {
	image, err := pe.NewFile(f)
	if err != nil {
		return ""
	}
	defer image.Close()
	if image.Machine != pe.IMAGE_FILE_MACHINE_AMD64 || image.Characteristics&pe.IMAGE_FILE_DLL == 0 {
		return ""
	}
	section := image.Section(".rdata")
	if section == nil || section.Size > 8<<20 || section.Characteristics&pe.IMAGE_SCN_MEM_READ == 0 || section.Characteristics&pe.IMAGE_SCN_MEM_WRITE != 0 {
		return ""
	}
	data, err := section.Data()
	if err != nil {
		return ""
	}
	return registrationVersion(data)
}

var sdkVersionString = regexp.MustCompile(`^[0-9]+(?:\.[0-9]+){3}$`)
var sdkBuildMarker = regexp.MustCompile(`^GIT_VERSION (([0-9]+(?:\.[0-9]+){3})\.[0-9a-f]{7,40})\x00`)

// Require a unique build marker and both independent NUL-terminated strings
// observed in the signed bridge. The actual registration frame is still
// checked against the selected protocol by the bound host.
func registrationVersion(data []byte) string {
	const prefix = "\x00GIT_VERSION "
	if bytes.Count(data, []byte(prefix)) != 1 {
		return ""
	}
	i := bytes.Index(data, []byte(prefix))
	match := sdkBuildMarker.FindSubmatch(data[i+1:])
	if match == nil {
		return ""
	}
	has := func(s string) bool { return bytes.Contains(data, []byte("\x00"+s+"\x00")) }
	version := string(match[2])
	if !has(string(match[1])) || !has(version) {
		return ""
	}
	// Other bundled libraries carry 1.x versions. Do not mistake another
	// standalone version in the bridge's own major family for evidence.
	major, _, _ := strings.Cut(version, ".")
	prefixBytes := []byte(major + ".")
	for field := range bytes.SplitSeq(data, []byte{0}) {
		if bytes.HasPrefix(field, prefixBytes) && sdkVersionString.Match(field) && string(field) != version {
			return ""
		}
	}
	for _, p := range cnproto.KnownProfiles() {
		if p.SDKVersion == version {
			return version
		}
	}
	return ""
}

// SPDX-License-Identifier: GPL-3.0-or-later
package launch

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/nerv-base/Oddward/internal/cnlogin/cnproto"
	"github.com/nerv-base/Oddward/internal/cnlogin/winepath"
	"github.com/nerv-base/Oddward/internal/gamelayout"
)

var (
	ErrFilesMissing   = errors.New("CnFilesMissing")
	ErrUnsupportedSDK = cnproto.ErrUnsupportedSDK
	ErrClientRunning  = errors.New("CnClientRunning")
	ErrHostRunning    = errors.New("CnLoginHostRunning")
	ErrClosed         = errors.New("launch: closed")
	ErrGameRunning    = errors.New("launch: game is still running")
	// ErrPatcherConfig reports missing or invalid official Patcher metadata.
	ErrPatcherConfig = errors.New("launch: patcher configuration unavailable")
	// ErrPatcherRuntime reports that writable Patcher runtime directories could
	// not be prepared safely before launch.
	ErrPatcherRuntime = errors.New("launch: cannot prepare patcher runtime directories")
)

// Info is a copy of the read-only compatibility inspection. Mutating it cannot
// change the opaque Prepared authorization used by Start.
type Info struct {
	Root, GameExecutable, LauncherDirectory, LauncherExecutable, ConfigFile, Bridge string
	Profile                                                                         cnproto.Profile
	InstalledVersion                                                                string
	Layout                                                                          string
	Patcher                                                                         PatcherPaths
}

type profileResolver func(context.Context, Info, string, string) (cnproto.Profile, error)

// ValidateLayoutLaunch checks the on-disk launch prerequisites for one explicit
// resource layout without selecting a potentially different layout or running
// online profile resolution. It is used before a quality switch is published.
func ValidateLayoutLaunch(root, layout string) error {
	return ValidateLayoutLaunchWithPrefix(root, layout, "")
}

// ValidateLayoutLaunchWithPrefix is ValidateLayoutLaunch with the selected
// Proton prefix so a remapped Z: bridge pointer resolves through the same
// mapping as the game root and helper.
func ValidateLayoutLaunchWithPrefix(root, layout, prefix string) error {
	if !filepath.IsAbs(root) || strings.ContainsRune(root, 0) || !gamelayout.ValidDir(layout) {
		return ErrFilesMissing
	}
	root = filepath.Clean(root)
	var gameRel string
	for _, spec := range installLayouts {
		if spec.layout == layout {
			gameRel = spec.game
			break
		}
	}
	if gameRel == "" {
		return ErrFilesMissing
	}
	game := filepath.Join(root, filepath.FromSlash(gameRel))
	if s, err := os.Stat(game); err != nil || !s.Mode().IsRegular() {
		return ErrFilesMissing
	}
	launcher := filepath.Join(root, "NTELauncher", "NTEGame.exe")
	if s, err := os.Stat(launcher); err != nil || !s.Mode().IsRegular() {
		return ErrFilesMissing
	}
	if err := checkOneAppID(filepath.Join(root, "NTELauncher", "Config", "Config.ini")); err != nil {
		return err
	}
	data, err := readBounded(filepath.Join(filepath.Dir(game), "GameLauncher.config"), 32768)
	if err != nil {
		return ErrFilesMissing
	}
	pointer, err := pointerText(data)
	if err != nil {
		return ErrFilesMissing
	}
	bridge, err := resolveBridgePath(root, prefix, pointer)
	if err != nil {
		return err
	}
	if s, err := os.Stat(bridge); err != nil || !s.Mode().IsRegular() {
		return ErrFilesMissing
	}
	if !readPatcherForLayout(root, layout).Complete() {
		return ErrPatcherConfig
	}
	return nil
}

// Inspect never modifies the install. Unknown builds require online verification.
// Prepare additionally checks running processes and acquires the instance gate.
func Inspect(ctx context.Context, root string) (Info, error) {
	return inspect(ctx, root, officialSDK.resolve)
}
func inspect(ctx context.Context, root string, resolve profileResolver) (Info, error) {
	return inspectWithPrefix(ctx, root, "", resolve)
}

func inspectWithPrefix(ctx context.Context, root, prefix string, resolve profileResolver) (Info, error) {
	if err := ctx.Err(); err != nil {
		return Info{}, err
	}
	if !filepath.IsAbs(root) || strings.ContainsRune(root, 0) {
		return Info{}, ErrFilesMissing
	}
	root = filepath.Clean(root)
	resolved, ok := resolveGameLayout(root)
	if !ok {
		return Info{}, ErrFilesMissing
	}
	info := Info{
		Root:               root,
		GameExecutable:     resolved.executable,
		Layout:             resolved.layout,
		LauncherDirectory:  filepath.Join(root, "NTELauncher"),
		LauncherExecutable: filepath.Join(root, "NTELauncher", "NTEGame.exe"),
		ConfigFile:         filepath.Join(root, "NTELauncher", "Config", "Config.ini"),
	}
	if s, err := os.Stat(info.LauncherExecutable); err != nil || !s.Mode().IsRegular() {
		return Info{}, ErrFilesMissing
	}
	if err := checkOneAppID(info.ConfigFile); err != nil {
		return Info{}, err
	}
	data, err := readBounded(filepath.Join(filepath.Dir(info.GameExecutable), "GameLauncher.config"), 32768)
	if err != nil {
		return Info{}, ErrFilesMissing
	}
	pointer, err := pointerText(data)
	if err != nil {
		return Info{}, ErrFilesMissing
	}
	bridge, err := resolveBridgePath(root, prefix, pointer)
	if err != nil {
		return Info{}, err
	}
	info.Bridge = bridge
	launcherHash, err := hashFile(ctx, info.LauncherExecutable)
	if err != nil {
		return Info{}, err
	}
	bridgeHash, err := hashFile(ctx, info.Bridge)
	if err != nil {
		return Info{}, err
	}
	info.Profile, err = resolve(ctx, info, launcherHash, bridgeHash)
	if err != nil {
		return Info{}, err
	}
	if err := ctx.Err(); err != nil {
		return Info{}, err
	}
	info.Patcher = readPatcherForLayout(root, resolved.layout)
	info.InstalledVersion = readInstalledVersionForLayout(root, resolved.layout)
	return info, nil
}

// installLayouts lists the supported Windows game layouts under the
// installation root. Official FHD (极致) and HD (高清) builds keep resources
// under fhd/ and hd/; Oddward-native and legacy installs use Client at root.
var installLayouts = []struct {
	layout, game, directory, savedDirSuffix string
}{
	{gamelayout.FHD, "fhd/Client/WindowsNoEditor/HT/Binaries/Win64/HTGame.exe", "fhd", "Fhd"},
	{gamelayout.HD, "hd/Client/WindowsNoEditor/HT/Binaries/Win64/HTGame.exe", "hd", "Hd"},
	{gamelayout.Flat, "Client/WindowsNoEditor/HT/Binaries/Win64/HTGame.exe", "Client", ""},
}

type gameLayout struct {
	layout, executable, directory, savedDirSuffix string
}

// resolveGameLayout selects one concrete layout for the whole preflight. The
// executable must exist as a regular file; residual empty quality directories
// never override a working layout. A top-level official branch hint is tried
// first, then FHD, HD and Flat.
func resolveGameLayout(root string) (gameLayout, bool) {
	order := make([]string, 0, 4)
	if preferred := gamelayout.EditionDir(gamelayout.TopBranch(root)); preferred != gamelayout.Flat {
		order = append(order, preferred)
	}
	for _, key := range []string{gamelayout.FHD, gamelayout.HD, gamelayout.Flat} {
		seen := false
		for _, existing := range order {
			if existing == key {
				seen = true
				break
			}
		}
		if !seen {
			order = append(order, key)
		}
	}
	for _, key := range order {
		for _, spec := range installLayouts {
			if spec.layout != key {
				continue
			}
			exe := filepath.Join(root, filepath.FromSlash(spec.game))
			if s, err := os.Stat(exe); err == nil && s.Mode().IsRegular() {
				return gameLayout{
					layout: key, executable: exe,
					directory:      filepath.Join(root, filepath.FromSlash(spec.directory)),
					savedDirSuffix: spec.savedDirSuffix,
				}, true
			}
		}
	}
	return gameLayout{}, false
}

func findGameExecutable(root string) (string, string, bool) {
	resolved, ok := resolveGameLayout(root)
	if !ok {
		return "", "", false
	}
	return resolved.executable, resolved.directory, true
}

func gamePathsForRoot(root, layout string) (string, string, string, bool) {
	if layout != "" {
		for _, spec := range installLayouts {
			if spec.layout == layout {
				return filepath.Join(root, filepath.FromSlash(spec.game)), filepath.Join(root, filepath.FromSlash(spec.directory)), spec.savedDirSuffix, true
			}
		}
	}
	if resolved, ok := resolveGameLayout(root); ok {
		return resolved.executable, resolved.directory, resolved.savedDirSuffix, true
	}
	// Preserve the historical default when the path cannot be inspected (for
	// example a pure BuildPlan test with a synthetic Windows root).
	spec := installLayouts[len(installLayouts)-1]
	return filepath.Join(root, filepath.FromSlash(spec.game)), filepath.Join(root, filepath.FromSlash(spec.directory)), spec.savedDirSuffix, false
}

func isWindowsDrivePath(s string) bool {
	if len(s) < 3 {
		return false
	}
	c := s[0]
	return (c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z') && s[1] == ':' && (s[2] == '/' || s[2] == '\\')
}

// resolveBridgePath validates the absolute bridge pointer in
// GameLauncher.config. On Linux a Windows pointer is resolved through the
// selected prefix's actual dosdevices mappings; an absolute host path is
// accepted for migrated installs. The resolved bridge must stay inside root.
func resolveBridgePath(root, prefix, raw string) (string, error) {
	bridge := strings.TrimSpace(raw)
	if bridge == "" || strings.ContainsRune(bridge, 0) {
		return "", ErrFilesMissing
	}
	normalized := strings.ReplaceAll(bridge, `\`, "/")
	if !strings.EqualFold(path.Base(normalized), "WPGameClientSDK_64.dll") {
		return "", ErrFilesMissing
	}
	validateCandidate := func(candidate string) (string, error) {
		if !pathWithin(root, candidate) {
			return "", ErrFilesMissing
		}
		// Resolve links after the lexical check so a link inside the install
		// cannot redirect the bridge hash outside the inspected game root.
		resolvedRoot, err := filepath.EvalSymlinks(root)
		if err != nil {
			return "", ErrFilesMissing
		}
		resolvedCandidate, err := filepath.EvalSymlinks(candidate)
		if err != nil || !pathWithin(resolvedRoot, resolvedCandidate) {
			return "", ErrFilesMissing
		}
		return candidate, nil
	}
	if runtime.GOOS == "windows" {
		if !isWindowsDrivePath(bridge) {
			return "", ErrFilesMissing
		}
		return filepath.Clean(bridge), nil
	}
	if filepath.IsAbs(bridge) && !isWindowsDrivePath(bridge) {
		return validateCandidate(filepath.Clean(bridge))
	}
	if !isWindowsDrivePath(bridge) {
		return "", ErrFilesMissing
	}
	if strings.TrimSpace(prefix) == "" {
		prefix = winepath.InferPrefix(root)
	}
	try := func(p string) (string, error) {
		candidate, err := winepath.WindowsToHost(p, bridge)
		if err != nil {
			return "", err
		}
		if candidate == "" || candidate == string(filepath.Separator) {
			return "", ErrFilesMissing
		}
		return validateCandidate(candidate)
	}
	candidate, err := try(prefix)
	if err == nil {
		return candidate, nil
	}
	if errors.Is(err, winepath.ErrInvalidMapping) {
		return "", ErrFilesMissing
	}
	// A C: pointer in an install moved away from the originally inferred
	// prefix still names the bridge inside root. Try the prefix enclosing root
	// as long as the selected prefix has no broken mapping.
	if inferred := winepath.InferPrefix(root); inferred != "" && inferred != prefix {
		if fallback, ferr := try(inferred); ferr == nil {
			return fallback, nil
		}
	}
	return "", ErrFilesMissing
}

func pathWithin(root, candidate string) bool {
	root = filepath.Clean(root)
	candidate = filepath.Clean(candidate)
	sep := string(filepath.Separator)
	return candidate == root || strings.HasPrefix(candidate, root+sep)
}

var oneAppIDPattern = regexp.MustCompile(`(?m)^OneAppId=([0-9]+)\s*$`)

// checkOneAppID enforces the official public application metadata gate from
// the compatibility specification: Config.ini must name application 1289.
func checkOneAppID(path string) error {
	data, err := readBounded(path, 64<<10)
	if err != nil {
		return ErrFilesMissing
	}
	text, err := pointerText(data)
	if err != nil {
		return ErrFilesMissing
	}
	m := oneAppIDPattern.FindStringSubmatch(text)
	if m == nil {
		return ErrFilesMissing
	}
	id, err := strconv.ParseUint(m[1], 10, 32)
	if err != nil || id != 1289 {
		return ErrFilesMissing
	}
	return nil
}

var (
	resVersionPattern       = regexp.MustCompile(`<ResVersion>([0-9]+(?:\.[0-9]+)+)</ResVersion>`)
	resListVersionPattern   = regexp.MustCompile(`(?s)<ResList\b[^>]*\bversion="([^"]+)"`)
	configGameVersionRegexp = regexp.MustCompile(`(?m)^GameVersion=([0-9]+(?:\.[0-9]+)+)\s*$`)
)

// readInstalledVersion follows the compatibility specification's search order:
// patcher config.xml, then the launcher's ResList.xml, then its flat config.
// Missing or malformed metadata is not fatal: callers fall back to the launcher
// version.
func readInstalledVersion(root string) string {
	layout := gamelayout.Flat
	if resolved, ok := resolveGameLayout(root); ok {
		layout = resolved.layout
	}
	return readInstalledVersionForLayout(root, layout)
}

func readInstalledVersionForLayout(root, layout string) string {
	if !gamelayout.ValidDir(layout) {
		layout = gamelayout.Flat
	}
	versionPaths := []string{gamelayout.PatcherSDKRel(layout) + "/config.xml"}
	for _, rel := range versionPaths {
		file := struct {
			path    string
			pattern *regexp.Regexp
		}{filepath.Join(root, filepath.FromSlash(rel)), resVersionPattern}
		if version := readVersionMatch(file.path, file.pattern); version != "" {
			return version
		}
	}
	for _, file := range []struct {
		path    string
		pattern *regexp.Regexp
	}{
		{filepath.Join(root, ".collapse-nte", "installed", "1289", "ResList.xml"), resListVersionPattern},
	} {
		if version := readVersionMatch(file.path, file.pattern); version != "" {
			return version
		}
	}
	data, err := readBounded(filepath.Join(root, `.collapse_nte_config`), 64<<10)
	if err != nil {
		return ""
	}
	text, err := pointerText(data)
	if err != nil {
		return ""
	}
	if m := configGameVersionRegexp.FindStringSubmatch(text); m != nil {
		if version, err := NormalizeVersion(m[1]); err == nil {
			return version
		}
	}
	return ""
}

func readVersionMatch(path string, pattern *regexp.Regexp) string {
	data, err := readBounded(path, 64<<10)
	if err != nil {
		return ""
	}
	text, err := pointerText(data)
	if err != nil {
		return ""
	}
	m := pattern.FindStringSubmatch(text)
	if m == nil {
		return ""
	}
	version, err := NormalizeVersion(m[1])
	if err != nil {
		return ""
	}
	return version
}
func pointerText(b []byte) (string, error) {
	if bytes.HasPrefix(b, []byte{0xef, 0xbb, 0xbf}) {
		b = b[3:]
	}
	if len(b) >= 2 && (b[0] == 0xff && b[1] == 0xfe || b[0] == 0xfe && b[1] == 0xff) {
		var order binary.ByteOrder = binary.LittleEndian
		if b[0] == 0xfe {
			order = binary.BigEndian
		}
		b = b[2:]
		if len(b)%2 != 0 {
			return "", ErrFilesMissing
		}
		units := make([]uint16, len(b)/2)
		for i := range units {
			units[i] = order.Uint16(b[i*2:])
		}
		return string(utf16.Decode(units)), nil
	}
	if !utf8.Valid(b) {
		return "", ErrFilesMissing
	}
	return string(b), nil
}
func readBounded(path string, limit int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	s, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !s.Mode().IsRegular() || s.Size() > limit {
		return nil, ErrFilesMissing
	}
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > limit {
		return nil, ErrFilesMissing
	}
	return b, nil
}
func hashFile(ctx context.Context, path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", ErrFilesMissing
	}
	defer f.Close()
	s, err := f.Stat()
	if err != nil || !s.Mode().IsRegular() {
		return "", ErrFilesMissing
	}
	h := sha256.New()
	buf := make([]byte, 128<<10)
	for {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		n, err := f.Read(buf)
		if n > 0 {
			_, _ = h.Write(buf[:n])
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", ErrFilesMissing
		}
	}
	return strings.ToUpper(hex.EncodeToString(h.Sum(nil))), nil
}
func readPatcher(root string) PatcherPaths {
	layout := gamelayout.Flat
	if resolved, ok := resolveGameLayout(root); ok {
		layout = resolved.layout
	}
	return readPatcherForLayout(root, layout)
}

func readPatcherForLayout(root, layout string) PatcherPaths {
	if !gamelayout.ValidDir(layout) {
		return PatcherPaths{}
	}
	dir := filepath.Join(root, "NTELauncher", "ResFilesM", "1289", "PatcherConfig")
	user := filepath.Join(root, "NTELauncher", "UserData")
	if _, err := readBounded(filepath.Join(dir, "PatcherPath.json"), 1<<20); err != nil {
		return PatcherPaths{}
	}
	configDir := filepath.Join(root, filepath.FromSlash(gamelayout.PatcherConfigDirRel(layout)))
	configFile := filepath.Join(configDir, "PatcherConfig.json")
	b, err := readBounded(configFile, 1<<20)
	if err != nil {
		return PatcherPaths{}
	}
	d := json.NewDecoder(bytes.NewReader(b))
	tok, err := d.Token()
	if err != nil || tok != json.Delim('{') {
		return PatcherPaths{}
	}
	seen := map[string]bool{}
	var id string
	for d.More() {
		tok, err = d.Token()
		if err != nil {
			return PatcherPaths{}
		}
		key, ok := tok.(string)
		if !ok || seen[key] {
			return PatcherPaths{}
		}
		seen[key] = true
		var value json.RawMessage
		if d.Decode(&value) != nil {
			return PatcherPaths{}
		}
		if key == "appId" {
			id = string(value)
			if len(value) > 0 && value[0] == '"' {
				if json.Unmarshal(value, &id) != nil {
					return PatcherPaths{}
				}
			}
		}
	}
	if _, err = d.Token(); err != nil {
		return PatcherPaths{}
	}
	var trailing any
	if d.Decode(&trailing) != io.EOF {
		return PatcherPaths{}
	}
	if id == "" {
		return PatcherPaths{}
	}
	for _, c := range id {
		if c < '0' || c > '9' {
			return PatcherPaths{}
		}
	}
	n, err := strconv.ParseUint(id, 10, 32)
	if err != nil || n != 1289 {
		return PatcherPaths{}
	}
	if layout != gamelayout.Flat {
		// Retail FHD/HD starts HTGame.exe from the quality resource tree.
		// PatcherSDK reads these five variables directly; pointing them at the
		// root or the legacy Patcher locations makes in-game resource checks
		// fail with error 1000.
		return PatcherPaths{
			Res:      gamelayout.Dir(root, layout),
			SDK:      filepath.Join(root, filepath.FromSlash(gamelayout.PatcherSDKRel(layout))),
			Config:   configDir,
			UserData: user,
			Log:      filepath.Join(user, "Log"),
		}
	}
	sep := string(filepath.Separator)
	return PatcherPaths{
		Res:      root,
		SDK:      filepath.Join(root, "NTELauncher") + `\UserData/Patcher/PatcherSDK`,
		Config:   dir + sep,
		UserData: user + sep,
		Log:      filepath.Join(user, "Log", "Patcher", "log", "Game"),
	}
}

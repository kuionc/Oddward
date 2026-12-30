// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/nerv-base/Oddward/internal/cnlogin/launch"
	"github.com/nerv-base/Oddward/internal/cnlogin/runner"
	"github.com/nerv-base/Oddward/internal/database"
	"github.com/nerv-base/Oddward/internal/launcher/state"
)

const (
	linuxProtonSettingsVersion = 1
	linuxProtonMaxFileBytes    = 64 << 10
	linuxProtonMaxEnvLines     = 64
	linuxProtonMaxTokens       = 64
	linuxProtonMaxTokenBytes   = 1024
)

type linuxProtonDocument struct {
	Version  int                  `json:"version"`
	Settings state.ProtonSettings `json:"settings"`
}

type linuxProtonLaunch struct {
	protonPath  string
	prefix      string
	windowsRoot string
	helper      string
	env         []string
	wrapper     []string
}

type linuxProtonRuntime struct {
	mu           sync.Mutex
	path         string
	persist      bool
	settings     state.ProtonSettings
	capabilities state.ProtonCapabilities
	candidates   []string
	cliWrapper   []string
	cliEnv       []string
}

func newLinuxProtonRuntime(path string, persist bool, settings state.ProtonSettings, cliWrapper, cliEnv []string) *linuxProtonRuntime {
	return &linuxProtonRuntime{
		path: path, persist: persist, settings: settings,
		cliWrapper: append([]string(nil), cliWrapper...),
		cliEnv:     append([]string(nil), cliEnv...),
	}
}

func loadLinuxProtonSettings(path string) (state.ProtonSettings, error) {
	defaults := state.DefaultProtonSettings()
	if !filepath.IsAbs(path) {
		return defaults, errors.New("Proton 设置路径必须是绝对路径")
	}
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return defaults, nil
	}
	if err != nil {
		return defaults, err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return defaults, errors.New("Proton 设置必须是普通文件")
	}
	if info.Size() > linuxProtonMaxFileBytes {
		return defaults, errors.New("Proton 设置文件过大")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return defaults, err
	}
	doc := linuxProtonDocument{Version: linuxProtonSettingsVersion, Settings: defaults}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&doc); err != nil {
		return defaults, fmt.Errorf("读取 Proton 设置：%w", err)
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		return defaults, errors.New("读取 Proton 设置：存在多余内容")
	}
	if doc.Version != linuxProtonSettingsVersion {
		return defaults, fmt.Errorf("不支持的 Proton 设置版本 %d", doc.Version)
	}
	doc.Settings = normalizeLinuxProtonSettings(doc.Settings)
	if err := validateLinuxProtonSettings(doc.Settings); err != nil {
		return defaults, err
	}
	return doc.Settings, nil
}

func saveLinuxProtonSettings(path string, settings state.ProtonSettings) error {
	if !filepath.IsAbs(path) {
		return errors.New("Proton 设置路径必须是绝对路径")
	}
	data, err := json.Marshal(linuxProtonDocument{Version: linuxProtonSettingsVersion, Settings: settings})
	if err != nil {
		return err
	}
	if len(data) > linuxProtonMaxFileBytes {
		return errors.New("Proton 设置文件过大")
	}
	return database.WriteMirror(path, data)
}

func normalizeLinuxProtonSettings(s state.ProtonSettings) state.ProtonSettings {
	s.ProtonPath = strings.TrimSpace(s.ProtonPath)
	s.PrefixPath = strings.TrimSpace(s.PrefixPath)
	s.WindowsRoot = strings.TrimSpace(s.WindowsRoot)
	s.HelperPath = strings.TrimSpace(s.HelperPath)
	s.GamescopeMode = strings.TrimSpace(s.GamescopeMode)
	s.GamescopeUpscaler = strings.TrimSpace(s.GamescopeUpscaler)
	s.GamescopeRenderRes = strings.TrimSpace(s.GamescopeRenderRes)
	s.GamescopeOutputRes = strings.TrimSpace(s.GamescopeOutputRes)
	s.GamescopeExtraArgs = strings.TrimSpace(s.GamescopeExtraArgs)
	s.GameModeCommand = strings.TrimSpace(s.GameModeCommand)
	if s.GamescopeMode == "" {
		s.GamescopeMode = "fullscreen"
	}
	if s.GamescopeUpscaler == "" {
		s.GamescopeUpscaler = "auto"
	}
	return s
}

func validateLinuxProtonSettings(s state.ProtonSettings) error {
	s = normalizeLinuxProtonSettings(s)
	for _, item := range []struct {
		label, value string
	}{
		{"Proton 路径", s.ProtonPath},
		{"前缀路径", s.PrefixPath},
		{"Helper 路径", s.HelperPath},
	} {
		if item.value == "" {
			continue
		}
		if strings.ContainsAny(item.value, "\x00\r\n") || !filepath.IsAbs(item.value) {
			return fmt.Errorf("%s必须是绝对路径", item.label)
		}
	}
	if strings.ContainsAny(s.WindowsRoot, "\x00\r\n") {
		return errors.New("游戏 Windows 路径包含无效字符")
	}
	switch s.GamescopeMode {
	case "fullscreen", "borderless", "windowed":
	default:
		return errors.New("Gamescope 显示模式无效")
	}
	switch s.GamescopeUpscaler {
	case "auto", "fsr", "nis", "integer", "stretch":
	default:
		return errors.New("Gamescope 缩放器无效")
	}
	if s.GamescopeRenderRes != "" {
		if _, _, ok := parseProtonResolution(s.GamescopeRenderRes); !ok {
			return errors.New("Gamescope 渲染分辨率格式应为 WIDTHxHEIGHT，例如 1280x720")
		}
	}
	if s.GamescopeOutputRes != "" {
		if _, _, ok := parseProtonResolution(s.GamescopeOutputRes); !ok {
			return errors.New("Gamescope 输出分辨率格式应为 WIDTHxHEIGHT，例如 1920x1080")
		}
	}
	if s.GamescopeFPSLimit < 0 || s.GamescopeFPSLimit > 1000 {
		return errors.New("Gamescope FPS 上限必须在 0 到 1000 之间")
	}
	if _, err := tokenizeProtonArgs(s.GamescopeExtraArgs); err != nil {
		return fmt.Errorf("Gamescope 额外参数无效：%w", err)
	}
	if _, err := tokenizeProtonArgs(s.GameModeCommand); err != nil {
		return fmt.Errorf("GameMode 命令无效：%w", err)
	}
	if _, err := parseLinuxProtonEnv(s.CustomEnvVars); err != nil {
		return err
	}
	return nil
}

func validateLinuxProtonSettingsForSave(s state.ProtonSettings) error {
	s = normalizeLinuxProtonSettings(s)
	if err := validateLinuxProtonSettings(s); err != nil {
		return err
	}
	if s.ProtonPath != "" {
		info, err := os.Stat(s.ProtonPath)
		if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0o111 == 0 {
			return errors.New("Proton 可执行文件不存在或不可执行")
		}
	}
	if s.HelperPath != "" {
		info, err := os.Stat(s.HelperPath)
		if err != nil || !info.Mode().IsRegular() {
			return errors.New("Helper 路径不存在或不是普通文件")
		}
	}
	return nil
}

func parseProtonResolution(value string) (int, int, bool) {
	lower := strings.ToLower(strings.TrimSpace(value))
	parts := strings.Split(lower, "x")
	if len(parts) != 2 {
		return 0, 0, false
	}
	w, errW := strconv.Atoi(strings.TrimSpace(parts[0]))
	h, errH := strconv.Atoi(strings.TrimSpace(parts[1]))
	if errW != nil || errH != nil || w <= 0 || h <= 0 || w > 16384 || h > 16384 {
		return 0, 0, false
	}
	return w, h, true
}

func tokenizeProtonArgs(line string) ([]string, error) {
	var args []string
	var cur strings.Builder
	inToken := false
	var quote byte
	escaped := false
	flush := func() error {
		if !inToken {
			return nil
		}
		if cur.Len() > linuxProtonMaxTokenBytes {
			return errors.New("参数过长")
		}
		if len(args) >= linuxProtonMaxTokens {
			return errors.New("参数过多")
		}
		args = append(args, cur.String())
		cur.Reset()
		inToken = false
		return nil
	}
	for i := 0; i < len(line); i++ {
		c := line[i]
		if c == 0 {
			return nil, errors.New("包含 NUL 字符")
		}
		if escaped {
			cur.WriteByte(c)
			inToken = true
			escaped = false
			continue
		}
		if quote == '\'' {
			if c == '\'' {
				quote = 0
			} else {
				cur.WriteByte(c)
			}
			continue
		}
		if quote == '"' {
			switch c {
			case '"':
				quote = 0
			case '\\':
				escaped = true
			default:
				cur.WriteByte(c)
			}
			continue
		}
		switch c {
		case '\\':
			escaped = true
			inToken = true
		case '\'', '"':
			quote = c
			inToken = true
		case ' ', '\t', '\n', '\r':
			if err := flush(); err != nil {
				return nil, err
			}
		default:
			cur.WriteByte(c)
			inToken = true
		}
	}
	if escaped || quote != 0 {
		return nil, errors.New("引号或转义未闭合")
	}
	if err := flush(); err != nil {
		return nil, err
	}
	return args, nil
}

func validProtonEnvKey(key string) bool {
	if key == "" {
		return false
	}
	for i, r := range key {
		switch {
		case r >= 'A' && r <= 'Z', r >= 'a' && r <= 'z', r == '_':
		case i > 0 && r >= '0' && r <= '9':
		default:
			return false
		}
	}
	return true
}

func parseLinuxProtonEnv(text string) ([]string, error) {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	var out []string
	for _, raw := range lines {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if len(out) >= linuxProtonMaxEnvLines {
			return nil, errors.New("自定义环境变量过多")
		}
		key, value, ok := strings.Cut(line, "=")
		key = strings.TrimSpace(key)
		value = strings.TrimSpace(value)
		if !ok || !validProtonEnvKey(key) {
			return nil, fmt.Errorf("自定义环境变量格式无效：%s", line)
		}
		if runner.ReservedProtonEnvKey(key) {
			return nil, fmt.Errorf("自定义环境变量不能设置保留变量 %s", key)
		}
		if strings.ContainsAny(value, "\x00\r\n") {
			return nil, fmt.Errorf("自定义环境变量 %s 含有无效字符", key)
		}
		out = append(out, key+"="+value)
	}
	return out, nil
}

func (r *linuxProtonRuntime) SaveProtonSettings(ctx context.Context, settings state.ProtonSettings) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	settings = normalizeLinuxProtonSettings(settings)
	if err := validateLinuxProtonSettingsForSave(settings); err != nil {
		return err
	}
	if r.persist {
		if err := saveLinuxProtonSettings(r.path, settings); err != nil {
			return fmt.Errorf("保存 Proton 设置失败：%w", err)
		}
	}
	r.mu.Lock()
	r.settings = settings
	r.mu.Unlock()
	return nil
}

func (r *linuxProtonRuntime) DetectProton(ctx context.Context) (state.ProtonDetection, error) {
	if err := ctx.Err(); err != nil {
		return state.ProtonDetection{}, err
	}
	detection := state.ProtonDetection{Capabilities: detectLinuxProtonCapabilities()}
	candidates := discoverLinuxProtonCandidates()
	detection.SetCandidates(candidates)
	r.mu.Lock()
	r.capabilities = detection.Capabilities
	r.candidates = append([]string(nil), candidates...)
	r.mu.Unlock()
	return detection, nil
}

func (r *linuxProtonRuntime) currentSettings() state.ProtonSettings {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.settings
}

func (r *linuxProtonRuntime) currentPrefix(gameRoot string) string {
	r.mu.Lock()
	configured := strings.TrimSpace(r.settings.PrefixPath)
	r.mu.Unlock()
	if configured != "" {
		return configured
	}
	return launch.ResolvePrefix(gameRoot, "")
}

func (r *linuxProtonRuntime) launchConfig(gameRoot string) (linuxProtonLaunch, error) {
	r.mu.Lock()
	settings := normalizeLinuxProtonSettings(r.settings)
	caps := r.capabilities
	candidates := append([]string(nil), r.candidates...)
	cliWrapper := append([]string(nil), r.cliWrapper...)
	cliEnv := append([]string(nil), r.cliEnv...)
	r.mu.Unlock()
	protonPath := settings.ProtonPath
	if protonPath == "" {
		if len(candidates) > 0 {
			protonPath = candidates[0]
		} else if found, err := runner.DiscoverProton(); err == nil {
			protonPath = found
		}
	}
	prefix := settings.PrefixPath
	if prefix == "" {
		prefix = launch.ResolvePrefix(gameRoot, "")
	}
	helper := settings.HelperPath
	if helper == "" {
		if exe, err := os.Executable(); err == nil && exe != "" {
			helper = resolveLinuxHelperPath(exe)
		}
	}
	wrapper, err := buildLinuxProtonWrapper(settings, cliWrapper)
	if err != nil {
		return linuxProtonLaunch{}, err
	}
	env, err := buildLinuxProtonEnv(settings, caps, cliEnv)
	if err != nil {
		return linuxProtonLaunch{}, err
	}
	return linuxProtonLaunch{
		protonPath: protonPath, prefix: prefix, windowsRoot: settings.WindowsRoot,
		helper: helper, env: env, wrapper: wrapper,
	}, nil
}

// resolveLinuxHelperPath locates the Windows login helper bundled with a Linux
// release. Developers can still override it in proton.json or with --helper;
// the package layouts mirror common tar/AUR libexec locations.
func resolveLinuxHelperPath(executable string) string {
	dir := filepath.Dir(executable)
	candidates := []string{
		filepath.Join(dir, "cnhelper.exe"),
		filepath.Join(dir, "..", "lib", "oddward", "cnhelper.exe"),
		filepath.Join(dir, "..", "libexec", "oddward", "cnhelper.exe"),
		filepath.Join(dir, "..", "share", "oddward", "cnhelper.exe"),
	}
	if dataHome := strings.TrimSpace(os.Getenv("XDG_DATA_HOME")); filepath.IsAbs(dataHome) {
		candidates = append(candidates, filepath.Join(dataHome, "oddward", "cnhelper.exe"))
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		candidates = append(candidates, filepath.Join(home, ".local", "share", "oddward", "cnhelper.exe"))
	}
	for _, candidate := range candidates {
		if info, err := os.Stat(candidate); err == nil && info.Mode().IsRegular() {
			return filepath.Clean(candidate)
		}
	}
	return filepath.Join(dir, "cnhelper.exe")
}

func buildLinuxProtonWrapper(s state.ProtonSettings, cliWrapper []string) ([]string, error) {
	tokens := append([]string(nil), cliWrapper...)
	if s.UseGameMode {
		command, err := tokenizeProtonArgs(s.GameModeCommand)
		if err != nil {
			return nil, err
		}
		if len(command) == 0 {
			command = []string{"gamemoderun"}
		}
		tokens = append(tokens, command...)
	}
	if s.UseGamescope {
		gs := []string{"gamescope"}
		switch s.GamescopeMode {
		case "borderless":
			gs = append(gs, "-b")
		case "windowed":
		default:
			gs = append(gs, "-f")
		}
		if w, h, ok := parseProtonResolution(s.GamescopeRenderRes); ok {
			gs = append(gs, "-w", strconv.Itoa(w), "-h", strconv.Itoa(h))
		}
		if w, h, ok := parseProtonResolution(s.GamescopeOutputRes); ok {
			gs = append(gs, "-W", strconv.Itoa(w), "-H", strconv.Itoa(h))
		}
		if s.GamescopeFPSLimit > 0 {
			gs = append(gs, "-r", strconv.Itoa(s.GamescopeFPSLimit))
		}
		switch s.GamescopeUpscaler {
		case "fsr":
			gs = append(gs, "-F", "fsr")
		case "nis":
			gs = append(gs, "-F", "nis")
		case "integer":
			gs = append(gs, "-S", "integer")
		case "stretch":
			gs = append(gs, "-S", "stretch")
		}
		if s.GamescopeHDR {
			gs = append(gs, "--hdr-enabled")
		}
		if s.UseMangoHud {
			gs = append(gs, "--mangoapp")
		}
		extra, err := tokenizeProtonArgs(s.GamescopeExtraArgs)
		if err != nil {
			return nil, err
		}
		gs = append(gs, extra...)
		gs = append(gs, "--")
		tokens = append(tokens, gs...)
	} else if s.UseMangoHud {
		tokens = append(tokens, "mangohud")
	}
	return tokens, nil
}

func buildLinuxProtonEnv(s state.ProtonSettings, caps state.ProtonCapabilities, cliEnv []string) ([]string, error) {
	var env []string
	add := func(key, value string) { env = append(env, key+"="+value) }
	if s.UseDXVKAsync {
		add("DXVK_ASYNC", "1")
	}
	if s.UseWayland && caps.HasWaylandSession {
		add("PROTON_ENABLE_WAYLAND", "1")
	}
	if !s.UseFSync {
		add("PROTON_NO_FSYNC", "1")
	}
	if !s.UseESync {
		add("PROTON_NO_ESYNC", "1")
	}
	if caps.HasNTSync {
		add("PROTON_ENABLE_NTSYNC", "1")
	}
	if s.UseSDLInput {
		add("PROTON_PREFER_SDL", "1")
	}
	if s.UsePrimeOffload {
		add("DRI_PRIME", "1")
		add("__NV_PRIME_RENDER_OFFLOAD", "1")
		add("__VK_LAYER_NV_optimus", "NVIDIA_only")
		add("__GLX_VENDOR_LIBRARY_NAME", "nvidia")
	}
	if s.DLSSUpgrade {
		add("PROTON_DLSS_UPGRADE", "1")
	}
	if s.DLSSIndicator {
		add("PROTON_DLSS_INDICATOR", "1")
	}
	if s.UseVKReflex {
		add("DXVK_NVAPI_VKREFLEX", "1")
	}
	if s.UseCanonicalHole {
		add("WINE_CANONICAL_HOLE", "skip_volatile_check")
	}
	custom, err := parseLinuxProtonEnv(s.CustomEnvVars)
	if err != nil {
		return nil, err
	}
	if err := runner.ValidateProtonEnv(cliEnv); err != nil {
		return nil, err
	}
	env = append(env, custom...)
	env = append(env, cliEnv...)
	return env, nil
}

func applyLinuxProtonCLI(settings state.ProtonSettings, rawProton, rawPrefix, rawWindowsRoot, rawHelper string) state.ProtonSettings {
	abs := func(path string) string {
		path = strings.TrimSpace(path)
		if path == "" {
			return ""
		}
		if resolved, err := filepath.Abs(path); err == nil {
			return resolved
		}
		return path
	}
	if value := abs(rawProton); value != "" {
		settings.ProtonPath = value
	}
	if value := abs(rawPrefix); value != "" {
		settings.PrefixPath = value
	}
	if value := strings.TrimSpace(rawWindowsRoot); value != "" {
		settings.WindowsRoot = value
	}
	if value := abs(rawHelper); value != "" {
		settings.HelperPath = value
	}
	return settings
}

func detectLinuxProtonCapabilities() state.ProtonCapabilities {
	// Keep the probes injectable through the small helper functions below so
	// tests never depend on the host's installed wrappers or GPU.
	return detectLinuxProtonCapabilitiesWith(lookPathExists, pathExists, detectHybridGraphics)
}

func detectLinuxProtonCapabilitiesWith(lookPath func(string) bool, exists func(string) bool, hybrid func() bool) state.ProtonCapabilities {
	return state.ProtonCapabilities{
		HasGamescope:      lookPath("gamescope"),
		HasGameMode:       lookPath("gamemoderun"),
		HasMangoHud:       lookPath("mangohud"),
		HasNTSync:         exists("/dev/ntsync"),
		HasNVIDIA:         exists("/proc/driver/nvidia/version"),
		HybridGraphics:    hybrid(),
		HasWaylandSession: os.Getenv("XDG_SESSION_TYPE") == "wayland" || os.Getenv("WAYLAND_DISPLAY") != "",
	}
}

func lookPathExists(name string) bool {
	_, err := exec.LookPath(name)
	return err == nil
}

func pathExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func detectHybridGraphics() bool {
	return hybridGraphicsIn("/sys/class/drm")
}

func hybridGraphicsIn(root string) bool {
	entries, err := os.ReadDir(root)
	if err != nil {
		return false
	}
	vendors := map[string]bool{}
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasPrefix(name, "card") || len(name) == len("card") {
			continue
		}
		if strings.Trim(name[len("card"):], "0123456789") != "" {
			continue
		}
		data, err := os.ReadFile(filepath.Join(root, name, "device", "vendor"))
		if err != nil {
			continue
		}
		if vendor := strings.TrimSpace(string(data)); vendor != "" {
			vendors[vendor] = true
		}
	}
	return len(vendors) > 1
}

func discoverLinuxProtonCandidates() []string {
	if list, err := runner.DiscoverProtons(); err == nil {
		return list
	}
	return nil
}

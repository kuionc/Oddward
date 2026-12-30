// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/nerv-base/Oddward/internal/cnlogin/launch"
	"github.com/nerv-base/Oddward/internal/launcher/state"
)

func writeProtonTestExecutable(t *testing.T, dir, name string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func writeProtonTestFile(t *testing.T, dir, name string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte("helper"), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLinuxProtonSettingsRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "proton.json")
	defaults, err := loadLinuxProtonSettings(path)
	if err != nil || defaults != state.DefaultProtonSettings() {
		t.Fatalf("missing file = %+v, %v", defaults, err)
	}
	want := state.DefaultProtonSettings()
	want.ProtonPath = writeProtonTestExecutable(t, dir, "proton")
	want.PrefixPath = filepath.Join(dir, "prefix")
	want.HelperPath = writeProtonTestFile(t, dir, "cnhelper.exe")
	want.UseGamescope, want.GamescopeMode, want.GamescopeUpscaler = true, "borderless", "fsr"
	want.GamescopeRenderRes, want.GamescopeOutputRes, want.GamescopeFPSLimit, want.GamescopeHDR = "1280x720", "1920x1080", 120, true
	want.UseWayland, want.UseFSync = false, false
	want.CustomEnvVars = "MANGOHUD_CONFIG=gpu_temp\n# comment\nDXVK_HUD=fps"
	if err := saveLinuxProtonSettings(path, want); err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %v, err = %v", info.Mode().Perm(), err)
	}
	got, err := loadLinuxProtonSettings(path)
	if err != nil || got != want {
		t.Fatalf("round trip = %+v, %v; want %+v", got, err, want)
	}

	// Missing fields inherit defaults so future option additions stay safe.
	partial := []byte(`{"version":1,"settings":{"useGamescope":true}}`)
	if err := os.WriteFile(path, partial, 0o600); err != nil {
		t.Fatal(err)
	}
	got, err = loadLinuxProtonSettings(path)
	if err != nil || !got.UseGamescope || !got.UseWayland || !got.UseFSync || got.GamescopeMode != "fullscreen" {
		t.Fatalf("partial settings = %+v, %v", got, err)
	}
}

func TestLinuxProtonSettingsRejectsCorruptAndUnsafeFiles(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "proton.json")
	for name, data := range map[string]string{
		"unknown":    `{"version":1,"settings":{"unknown":true}}`,
		"version":    `{"version":2,"settings":{}}`,
		"trailing":   `{"version":1,"settings":{}} {}`,
		"bad-mode":   `{"version":1,"settings":{"gamescopeMode":"weird"}}`,
		"bad-env":    `{"version":1,"settings":{"customEnvVars":"ODDWARD_CNHELPER_TOKEN=x"}}`,
		"bad-envkey": `{"version":1,"settings":{"customEnvVars":"1BAD=x"}}`,
		"relative":   `{"version":1,"settings":{"protonPath":"relative/proton"}}`,
	} {
		t.Run(name, func(t *testing.T) {
			if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
				t.Fatal(err)
			}
			if got, err := loadLinuxProtonSettings(path); err == nil || got != state.DefaultProtonSettings() {
				t.Fatalf("load = %+v, %v; want defaults + error", got, err)
			}
		})
	}
	target := filepath.Join(dir, "real.json")
	if err := os.WriteFile(target, []byte(`{"version":1,"settings":{}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link.json")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if _, err := loadLinuxProtonSettings(link); err == nil {
		t.Fatal("accepted symlinked settings file")
	}
}

func TestBuildLinuxProtonWrapper(t *testing.T) {
	s := state.DefaultProtonSettings()
	got, err := buildLinuxProtonWrapper(s, nil)
	if err != nil || len(got) != 0 {
		t.Fatalf("default wrapper = %v, %v", got, err)
	}
	s.UseMangoHud = true
	got, _ = buildLinuxProtonWrapper(s, nil)
	if !reflect.DeepEqual(got, []string{"mangohud"}) {
		t.Fatalf("mangohud wrapper = %v", got)
	}
	s.UseGameMode = true
	s.GameModeCommand = `custom-gm --mode "two words"`
	s.UseGamescope = true
	s.GamescopeMode = "borderless"
	s.GamescopeUpscaler = "fsr"
	s.GamescopeRenderRes = "1280x720"
	s.GamescopeOutputRes = "1920x1080"
	s.GamescopeFPSLimit = 90
	s.GamescopeHDR = true
	s.GamescopeExtraArgs = "--rt --immediate"
	got, err = buildLinuxProtonWrapper(s, []string{"cli-wrapper", "--flag"})
	want := []string{
		"cli-wrapper", "--flag",
		"custom-gm", "--mode", "two words",
		"gamescope", "-b", "-w", "1280", "-h", "720", "-W", "1920", "-H", "1080", "-r", "90", "-F", "fsr", "--hdr-enabled", "--mangoapp", "--rt", "--immediate", "--",
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("wrapper = %#v, %v; want %#v", got, err, want)
	}
	s.GameModeCommand = ""
	got, _ = buildLinuxProtonWrapper(s, nil)
	if got[0] != "gamemoderun" {
		t.Fatalf("empty gamemode command did not use gamemoderun: %v", got)
	}
	s.UseGamescope = false
	s.UseMangoHud = true
	got, _ = buildLinuxProtonWrapper(s, nil)
	if got[0] != "gamemoderun" || got[1] != "mangohud" {
		t.Fatalf("gamemode+mangohud wrapper = %v", got)
	}
}

func TestTokenizeProtonArgsRejectsMalformed(t *testing.T) {
	for _, input := range []string{`"unterminated`, `'unterminated`, "bad\x00arg", `trailing\`} {
		if _, err := tokenizeProtonArgs(input); err == nil {
			t.Fatalf("accepted malformed args %q", input)
		}
	}
	got, err := tokenizeProtonArgs(`--a "two words" 'three four' plain\ value`)
	if err != nil || !reflect.DeepEqual(got, []string{"--a", "two words", "three four", "plain value"}) {
		t.Fatalf("tokenize = %#v, %v", got, err)
	}
}

func TestProtonSettingsValidation(t *testing.T) {
	dir := t.TempDir()
	base := state.DefaultProtonSettings()
	valid := base
	valid.ProtonPath = writeProtonTestExecutable(t, dir, "proton")
	valid.HelperPath = writeProtonTestFile(t, dir, "cnhelper.exe")
	valid.PrefixPath = filepath.Join(dir, "prefix")
	valid.GamescopeMode, valid.GamescopeUpscaler = "windowed", "integer"
	valid.GamescopeRenderRes, valid.GamescopeOutputRes, valid.GamescopeFPSLimit = "1280x720", "2560x1440", 144
	valid.CustomEnvVars = "KEY=value\n# comment"
	if err := validateLinuxProtonSettingsForSave(valid); err != nil {
		t.Fatal(err)
	}
	bad := []state.ProtonSettings{}
	mutate := []struct {
		name string
		fn   func(*state.ProtonSettings)
	}{
		{"relative proton", func(s *state.ProtonSettings) { s.ProtonPath = "proton" }},
		{"missing proton", func(s *state.ProtonSettings) { s.ProtonPath = filepath.Join(dir, "missing") }},
		{"missing helper", func(s *state.ProtonSettings) { s.HelperPath = filepath.Join(dir, "missing.exe") }},
		{"mode", func(s *state.ProtonSettings) { s.GamescopeMode = "full" }},
		{"upscaler", func(s *state.ProtonSettings) { s.GamescopeUpscaler = "bad" }},
		{"render res", func(s *state.ProtonSettings) { s.GamescopeRenderRes = "wide" }},
		{"output res", func(s *state.ProtonSettings) { s.GamescopeOutputRes = "0x720" }},
		{"fps", func(s *state.ProtonSettings) { s.GamescopeFPSLimit = 2000 }},
		{"extra args", func(s *state.ProtonSettings) { s.GamescopeExtraArgs = `"open` }},
		{"gamemode command", func(s *state.ProtonSettings) { s.GameModeCommand = `'open` }},
		{"reserved env", func(s *state.ProtonSettings) { s.CustomEnvVars = "ODDWARD_CNHELPER_TOKEN=x" }},
		{"reserved steam compat data env", func(s *state.ProtonSettings) { s.CustomEnvVars = "STEAM_COMPAT_DATA_PATH=/other-prefix" }},
		{"reserved steam compat client env", func(s *state.ProtonSettings) { s.CustomEnvVars = "STEAM_COMPAT_CLIENT_INSTALL_PATH=/other-proton" }},
		{"reserved proton wined3d env", func(s *state.ProtonSettings) { s.CustomEnvVars = "PROTON_USE_WINED3D=1" }},
		{"invalid env", func(s *state.ProtonSettings) { s.CustomEnvVars = "NO_EQUALS" }},
	}
	for _, tc := range mutate {
		t.Run(tc.name, func(t *testing.T) {
			s := valid
			tc.fn(&s)
			bad = append(bad, s)
			if err := validateLinuxProtonSettingsForSave(s); err == nil {
				t.Fatalf("accepted invalid settings %+v", s)
			}
		})
	}
	// Loading only validates syntax so a removed Proton path does not discard
	// the rest of the saved settings.
	removed := valid
	removed.ProtonPath = filepath.Join(dir, "removed-proton")
	if err := validateLinuxProtonSettings(removed); err != nil {
		t.Fatalf("syntax validation rejected removable path: %v", err)
	}
	if err := validateLinuxProtonSettingsForSave(removed); err == nil {
		t.Fatal("save accepted missing Proton")
	}
}

func TestBuildLinuxProtonEnv(t *testing.T) {
	s := state.DefaultProtonSettings()
	s.UseDXVKAsync = true
	s.UseFSync, s.UseESync = false, false
	s.UsePrimeOffload, s.DLSSUpgrade, s.DLSSIndicator, s.UseVKReflex, s.UseCanonicalHole = true, true, true, true, true
	s.CustomEnvVars = "DXVK_HUD=fps\nMANGOHUD_CONFIG=gpu_temp"
	caps := state.ProtonCapabilities{HasNTSync: true, HasWaylandSession: true}
	env, err := buildLinuxProtonEnv(s, caps, []string{"DXVK_HUD=cli"})
	if err != nil {
		t.Fatal(err)
	}
	values := map[string]string{}
	order := []string{}
	for _, entry := range env {
		key, value, _ := strings.Cut(entry, "=")
		values[key] = value
		order = append(order, key)
	}
	for key, want := range map[string]string{
		"DXVK_ASYNC": "1", "PROTON_ENABLE_WAYLAND": "1", "PROTON_NO_FSYNC": "1", "PROTON_NO_ESYNC": "1",
		"PROTON_ENABLE_NTSYNC": "1", "PROTON_PREFER_SDL": "1", "DRI_PRIME": "1",
		"__NV_PRIME_RENDER_OFFLOAD": "1", "__VK_LAYER_NV_optimus": "NVIDIA_only", "__GLX_VENDOR_LIBRARY_NAME": "nvidia",
		"PROTON_DLSS_UPGRADE": "1", "PROTON_DLSS_INDICATOR": "1", "DXVK_NVAPI_VKREFLEX": "1",
		"WINE_CANONICAL_HOLE": "skip_volatile_check", "MANGOHUD_CONFIG": "gpu_temp", "DXVK_HUD": "cli",
	} {
		if values[key] != want {
			t.Errorf("%s = %q, want %q", key, values[key], want)
		}
	}
	if strings.Join(order, ",") != "DXVK_ASYNC,PROTON_ENABLE_WAYLAND,PROTON_NO_FSYNC,PROTON_NO_ESYNC,PROTON_ENABLE_NTSYNC,PROTON_PREFER_SDL,DRI_PRIME,__NV_PRIME_RENDER_OFFLOAD,__VK_LAYER_NV_optimus,__GLX_VENDOR_LIBRARY_NAME,PROTON_DLSS_UPGRADE,PROTON_DLSS_INDICATOR,DXVK_NVAPI_VKREFLEX,WINE_CANONICAL_HOLE,DXVK_HUD,MANGOHUD_CONFIG,DXVK_HUD" {
		t.Fatalf("environment order = %v", order)
	}
}

func TestBuildLinuxProtonEnvSkipsWaylandOutsideWaylandSession(t *testing.T) {
	s := state.DefaultProtonSettings()
	s.UseWayland = true
	env, err := buildLinuxProtonEnv(s, state.ProtonCapabilities{HasWaylandSession: false}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range env {
		if strings.HasPrefix(entry, "PROTON_ENABLE_WAYLAND=") {
			t.Fatalf("X11 session received %q", entry)
		}
	}
	env, err = buildLinuxProtonEnv(s, state.ProtonCapabilities{HasWaylandSession: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, entry := range env {
		if entry == "PROTON_ENABLE_WAYLAND=1" {
			found = true
		}
	}
	if !found {
		t.Fatalf("Wayland session missing PROTON_ENABLE_WAYLAND: %v", env)
	}
}

func TestLinuxProtonRuntimeSaveUpdatesNextLaunch(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "proton.json")
	proton := writeProtonTestExecutable(t, dir, "proton")
	helper := writeProtonTestFile(t, dir, "cnhelper.exe")
	rt := newLinuxProtonRuntime(path, true, state.DefaultProtonSettings(), []string{"cli-wrapper"}, []string{"CLI=1"})
	det, err := rt.DetectProton(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	_ = det
	want := state.DefaultProtonSettings()
	want.ProtonPath, want.PrefixPath, want.HelperPath = proton, filepath.Join(dir, "prefix"), helper
	want.UseGamescope, want.GamescopeMode = true, "width"
	// invalid mode is rejected and keeps previous settings
	if err := rt.SaveProtonSettings(context.Background(), want); err == nil {
		t.Fatal("saved invalid gamescope mode")
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("failed save wrote file: %v", err)
	}
	want.GamescopeMode = "borderless"
	want.UseGameMode = true
	want.CustomEnvVars = "FOO=bar"
	if err := rt.SaveProtonSettings(context.Background(), want); err != nil {
		t.Fatal(err)
	}
	stored, err := loadLinuxProtonSettings(path)
	if err != nil || stored != want {
		t.Fatalf("stored = %+v, %v", stored, err)
	}
	got, err := rt.launchConfig("/tmp/game")
	if err != nil {
		t.Fatal(err)
	}
	if got.protonPath != proton || got.prefix != want.PrefixPath || got.helper != helper {
		t.Fatalf("launch paths = %+v", got)
	}
	if !reflect.DeepEqual(got.wrapper[:1], []string{"cli-wrapper"}) || len(got.wrapper) == 0 || got.wrapper[len(got.wrapper)-1] != "--" {
		t.Fatalf("launch wrapper = %v", got.wrapper)
	}
	if !reflect.DeepEqual(got.env[len(got.env)-2:], []string{"FOO=bar", "CLI=1"}) {
		t.Fatalf("launch env tail = %v", got.env)
	}
}

func TestResolveLinuxHelperPathFindsPackagedAndSiblingHelpers(t *testing.T) {
	root := t.TempDir()
	bin := filepath.Join(root, "bin")
	if err := os.MkdirAll(bin, 0o700); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(bin, "oddward")
	if err := os.MkdirAll(filepath.Join(root, "lib", "oddward"), 0o700); err != nil {
		t.Fatal(err)
	}
	packaged := writeProtonTestFile(t, filepath.Join(root, "lib", "oddward"), "cnhelper.exe")
	t.Setenv("XDG_DATA_HOME", filepath.Join(root, "xdg"))
	if got := resolveLinuxHelperPath(exe); got != packaged {
		t.Fatalf("packaged helper = %q, want %q", got, packaged)
	}
	sibling := writeProtonTestFile(t, bin, "cnhelper.exe")
	if got := resolveLinuxHelperPath(exe); got != sibling {
		t.Fatalf("sibling helper = %q, want %q", got, sibling)
	}
	_ = os.Remove(sibling)
	_ = os.Remove(packaged)
	if got := resolveLinuxHelperPath(exe); got != filepath.Join(bin, "cnhelper.exe") {
		t.Fatalf("missing helper fallback = %q", got)
	}
}

func TestLinuxProtonRuntimeMemorySessionDoesNotWrite(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "proton.json")
	rt := newLinuxProtonRuntime(path, false, state.DefaultProtonSettings(), nil, nil)
	want := state.DefaultProtonSettings()
	want.UseGamescope = true
	if err := rt.SaveProtonSettings(context.Background(), want); err != nil {
		t.Fatal(err)
	}
	if got := rt.currentSettings(); got != want {
		t.Fatalf("settings = %+v", got)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("memory session wrote config: %v", err)
	}
}

func TestApplyLinuxProtonCLI(t *testing.T) {
	got := applyLinuxProtonCLI(state.DefaultProtonSettings(), "relative-proton", "relative-prefix", `C:\Game`, "relative-helper")
	if !filepath.IsAbs(got.ProtonPath) || !strings.HasSuffix(got.ProtonPath, "relative-proton") || !filepath.IsAbs(got.PrefixPath) {
		t.Fatalf("CLI paths not normalized: %+v", got)
	}
	if got.WindowsRoot != `C:\Game` || !filepath.IsAbs(got.HelperPath) {
		t.Fatalf("CLI overrides = %+v", got)
	}
}

func TestLinuxProtonCapabilityProbes(t *testing.T) {
	det := detectLinuxProtonCapabilitiesWith(func(name string) bool { return name == "gamescope" }, func(path string) bool {
		return path == "/dev/ntsync" || path == "/proc/driver/nvidia/version"
	}, func() bool { return true })
	if !det.HasGamescope || det.HasGameMode || det.HasMangoHud || !det.HasNTSync || !det.HasNVIDIA || !det.HybridGraphics {
		t.Fatalf("capabilities = %+v", det)
	}
	root := t.TempDir()
	for _, item := range []struct{ card, vendor string }{{"card0", "0x10de"}, {"card0-eDP-1", "0xffff"}, {"card1", "0x1002"}} {
		dir := filepath.Join(root, item.card, "device")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "vendor"), []byte(item.vendor), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if !hybridGraphicsIn(root) {
		t.Fatal("hybrid graphics not detected")
	}
	single := t.TempDir()
	if err := os.MkdirAll(filepath.Join(single, "card0", "device"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(single, "card0", "device", "vendor"), []byte("0x10de"), 0o600); err != nil {
		t.Fatal(err)
	}
	if hybridGraphicsIn(single) {
		t.Fatal("single GPU reported hybrid")
	}
}

func TestLinuxProtonDetectReturnsBoundedCandidates(t *testing.T) {
	rt := newLinuxProtonRuntime(filepath.Join(t.TempDir(), "proton.json"), false, state.DefaultProtonSettings(), nil, nil)
	det, err := rt.DetectProton(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if int(det.CandidateCount) > state.MaxProtonCandidates {
		t.Fatalf("candidate count = %d", det.CandidateCount)
	}
}

func TestBuildLinuxProtonEnvRejectsReservedOverrides(t *testing.T) {
	reserved := []string{
		"STEAM_COMPAT_DATA_PATH=/other-prefix",
		"STEAM_COMPAT_CLIENT_INSTALL_PATH=/other-proton",
		"PROTON_USE_WINED3D=1",
		"PYTHONHOME=/bad",
		"PYTHONPATH=/bad",
		"ODDWARD_CNHELPER_TOKEN=secret",
	}
	for _, entry := range reserved {
		t.Run("custom/"+entry, func(t *testing.T) {
			s := state.DefaultProtonSettings()
			s.CustomEnvVars = entry
			if env, err := buildLinuxProtonEnv(s, state.ProtonCapabilities{}, nil); err == nil {
				t.Fatalf("accepted reserved custom env %q: %v", entry, env)
			}
		})
		t.Run("cli/"+entry, func(t *testing.T) {
			s := state.DefaultProtonSettings()
			if env, err := buildLinuxProtonEnv(s, state.ProtonCapabilities{}, []string{entry}); err == nil {
				t.Fatalf("accepted reserved CLI env %q: %v", entry, env)
			}
		})
	}
}

func TestLinuxPrepareErrorMapsPatcherRuntimeWithoutDetails(t *testing.T) {
	msg := linuxPrepareError(fmt.Errorf("%w: /secret/game/path denied", launch.ErrPatcherRuntime))
	if msg == nil || !strings.Contains(msg.Error(), "写入权限") {
		t.Fatalf("mapped error = %v", msg)
	}
	if strings.Contains(msg.Error(), "secret") || strings.Contains(msg.Error(), "denied") {
		t.Fatalf("mapped error leaked internal detail: %v", msg)
	}
}

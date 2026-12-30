// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package system

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/nerv-base/Oddward/internal/voicepack"
)

func linuxVoiceSettingsPath(prefix, layout string) string {
	driveC := filepath.Join(prefix, "drive_c")
	if layout == "pfx" {
		driveC = filepath.Join(prefix, "pfx", "drive_c")
	}
	return filepath.Join(driveC, "users", "steamuser", "AppData", "Local", "HT", "Saved", "Config", "Windows", "GameUserSettings.ini")
}

func writeLinuxVoiceSettingsFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestLinuxResolveVoiceSettingsPathFromPrefixLayouts(t *testing.T) {
	for _, layout := range []string{"drive_c", "pfx"} {
		t.Run(layout, func(t *testing.T) {
			base := t.TempDir()
			prefix := filepath.Join(base, "prefix")
			settings := linuxVoiceSettingsPath(prefix, layout)
			writeLinuxVoiceSettingsFile(t, settings, "settings")
			markerDir := filepath.Join(prefix, "dosdevices")
			if layout == "pfx" {
				markerDir = filepath.Join(prefix, "pfx", "dosdevices")
			}
			if err := os.MkdirAll(markerDir, 0o755); err != nil {
				t.Fatal(err)
			}
			driveC := filepath.Join(prefix, "drive_c")
			if layout == "pfx" {
				driveC = filepath.Join(prefix, "pfx", "drive_c")
			}
			root := filepath.Join(driveC, "Games", "NTE")
			got, err := resolveVoiceSettingsPath("", root, "")
			if err != nil {
				t.Fatalf("resolve from inferred prefix: %v", err)
			}
			if got != settings {
				t.Fatalf("resolved settings = %q, want %q", got, settings)
			}
			got, err = resolveVoiceSettingsPath("", filepath.Join(base, "outside"), prefix)
			if err != nil {
				t.Fatalf("resolve from configured prefix: %v", err)
			}
			if got != settings {
				t.Fatalf("configured prefix settings = %q, want %q", got, settings)
			}
			override := filepath.Join(base, "override.ini")
			got, err = resolveVoiceSettingsPath(override, root, prefix)
			if err != nil || got != override {
				t.Fatalf("override path = %q, %v; want %q", got, err, override)
			}
		})
	}
}

func TestLinuxResolveVoiceSettingsPathFailsClosed(t *testing.T) {
	base := t.TempDir()
	if _, err := resolveVoiceSettingsPath("", filepath.Join(base, "outside"), ""); !errors.Is(err, voicepack.ErrSettingsMissing) {
		t.Fatalf("missing prefix error = %v, want ErrSettingsMissing", err)
	}

	missingPrefix := filepath.Join(base, "missing-prefix")
	if err := os.MkdirAll(filepath.Join(missingPrefix, "drive_c", "users", "steamuser"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := resolveVoiceSettingsPath("", filepath.Join(base, "outside"), missingPrefix); !errors.Is(err, voicepack.ErrSettingsMissing) {
		t.Fatalf("missing settings error = %v, want ErrSettingsMissing", err)
	}

	ambiguousPrefix := filepath.Join(base, "ambiguous-prefix")
	for _, user := range []string{"first", "second"} {
		path := filepath.Join(ambiguousPrefix, "drive_c", "users", user, "AppData", "Local", "HT", "Saved", "Config", "Windows", "GameUserSettings.ini")
		writeLinuxVoiceSettingsFile(t, path, "settings")
	}
	if _, err := resolveVoiceSettingsPath("", filepath.Join(base, "outside"), ambiguousPrefix); !errors.Is(err, voicepack.ErrSettingsAmbiguous) {
		t.Fatalf("ambiguous settings error = %v, want ErrSettingsAmbiguous", err)
	}

	symlinkFilePrefix := filepath.Join(base, "symlink-file-prefix")
	settings := linuxVoiceSettingsPath(symlinkFilePrefix, "drive_c")
	if err := os.MkdirAll(filepath.Dir(settings), 0o755); err != nil {
		t.Fatal(err)
	}
	victim := filepath.Join(base, "victim.ini")
	writeLinuxVoiceSettingsFile(t, victim, "settings")
	if err := os.Symlink(victim, settings); err != nil {
		t.Fatal(err)
	}
	if _, err := resolveVoiceSettingsPath("", filepath.Join(base, "outside"), symlinkFilePrefix); !errors.Is(err, voicepack.ErrPathUnsafe) {
		t.Fatalf("symlinked settings error = %v, want ErrPathUnsafe", err)
	}

	symlinkUserPrefix := filepath.Join(base, "symlink-user-prefix")
	users := filepath.Join(symlinkUserPrefix, "drive_c", "users")
	if err := os.MkdirAll(users, 0o755); err != nil {
		t.Fatal(err)
	}
	outsideUser := filepath.Join(base, "outside-user")
	writeLinuxVoiceSettingsFile(t, filepath.Join(outsideUser, "AppData", "Local", "HT", "Saved", "Config", "Windows", "GameUserSettings.ini"), "settings")
	if err := os.Symlink(outsideUser, filepath.Join(users, "linked")); err != nil {
		t.Fatal(err)
	}
	if _, err := resolveVoiceSettingsPath("", filepath.Join(base, "outside"), symlinkUserPrefix); !errors.Is(err, voicepack.ErrSettingsMissing) {
		t.Fatalf("symlinked user dir error = %v, want ErrSettingsMissing", err)
	}
}

func TestLinuxVoicePackUsesConfiguredPrefixForSettingsSwitch(t *testing.T) {
	f := newVoiceFixture(t, true)
	prefix := filepath.Join(t.TempDir(), "compat")
	settingsPath := linuxVoiceSettingsPath(prefix, "pfx")
	raw, err := os.ReadFile(f.settingsPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(settingsPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(settingsPath, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	b := f.newBackend()
	b.settingsPath = ""
	var resolvedRoot string
	b.SetGamePrefixResolver(func(root string) string {
		resolvedRoot = root
		return prefix
	})
	ctx := context.Background()
	snap, err := b.Load(ctx, f.installRoot)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if resolvedRoot != f.installRoot {
		t.Fatalf("prefix resolver root = %q, want %q", resolvedRoot, f.installRoot)
	}
	if !snap.SettingsWritable || snap.CurrentCulture != "zh" {
		t.Fatalf("unexpected settings snapshot: %+v", snap)
	}
	snap, err = b.Download(ctx, f.installRoot, "ja", true, nil)
	if err != nil {
		t.Fatalf("Download ja: %v", err)
	}
	if !snap.SettingsWritable || snap.CurrentCulture != "ja" {
		t.Fatalf("settings did not switch through prefix: %+v", snap)
	}
	updated, err := os.ReadFile(settingsPath)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := voicepack.ParseGameUserSettings(updated)
	if err != nil {
		t.Fatalf("parse updated settings: %v", err)
	}
	if doc.CurrentLanguage != voicepack.LangJA {
		t.Fatalf("AudioCulture = %v, want ja", doc.CurrentLanguage)
	}
}

func TestLinuxAtomicReplaceFileRejectsSymlinkTarget(t *testing.T) {
	dir := t.TempDir()
	victim := filepath.Join(dir, "victim")
	if err := os.WriteFile(victim, []byte("original"), 0o600); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(dir, "target")
	if err := os.Symlink(victim, target); err != nil {
		t.Fatal(err)
	}
	tmp := filepath.Join(dir, ".oddward-vp-tmp")
	if err := os.WriteFile(tmp, []byte("replacement"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := atomicReplaceFile(tmp, target); !errors.Is(err, voicepack.ErrPathUnsafe) {
		t.Fatalf("atomicReplaceFile symlink target error = %v, want ErrPathUnsafe", err)
	}
	if data, err := os.ReadFile(victim); err != nil || string(data) != "original" {
		t.Fatalf("victim changed: %q, %v", data, err)
	}
	regular := filepath.Join(dir, "regular")
	if err := os.WriteFile(regular, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := atomicReplaceFile(tmp, regular); err != nil {
		t.Fatalf("atomicReplaceFile regular target: %v", err)
	}
	if data, err := os.ReadFile(regular); err != nil || string(data) != "replacement" {
		t.Fatalf("replacement content = %q, %v", data, err)
	}
}

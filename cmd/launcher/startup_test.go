// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package main

import (
	"path/filepath"
	"testing"

	"github.com/nerv-base/Oddward/internal/database"
	"github.com/nerv-base/Oddward/internal/launcher/state"
)

func startupDatabase(t *testing.T, dir string) *database.DB {
	t.Helper()
	db, err := database.Open(t.Context(), database.Options{Path: filepath.Join(dir, database.FileName)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func TestOpeningOncePerVersion(t *testing.T) {
	dir := t.TempDir()
	for _, tc := range []struct {
		name, version string
		demo, want    bool
	}{
		{"演示不占用首次机会", "0.5.2", true, false},
		{"新安装", "0.5.2", false, true},
		{"再次打开", "0.5.2", false, false},
		{"升级", "0.5.3", false, true},
		{"升级后重启", "0.5.3", false, false},
		{"回退到已打开版本", "0.5.2", false, false},
		{"再切回已打开版本", "0.5.3", false, false},
		{"预发布版本", "0.5.4-dev.1", false, true},
		{"未标版本的开发构建", "", false, true},
		{"未标版本的开发构建重启", "", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := startupDatabase(t, dir)
			s := newApplicationShell(tc.demo, db, tc.version)
			defer s.Dispose()
			if s.PlayOpening != tc.want {
				t.Fatalf("版本 %q 开场播放=%t，期望 %t", tc.version, s.PlayOpening, tc.want)
			}
		})
	}
}

func TestActualApplicationEntryDefaultsToManagedNotMock(t *testing.T) {
	s := newApplicationShell(false, startupDatabase(t, t.TempDir()), "0.5.2")
	defer s.Dispose()
	if !s.PlayOpening {
		t.Fatal("主启动器应播放开场")
	}
	if !s.Model.NormalMode || s.Model.Flow == state.Checking || !s.FixedWindow {
		t.Fatalf("ordinary entry is still a fake/resizable caller: normal=%v flow=%v fixed=%v", s.Model.NormalMode, s.Model.Flow, s.FixedWindow)
	}
	if s.Model.Managed.Phase != state.ManagedLoading {
		t.Fatal("ordinary entry did not begin read-only location restore")
	}
}

func TestActualApplicationDemoRequiresExplicitOptIn(t *testing.T) {
	s := newApplicationShell(true, nil, "0.5.2")
	defer s.Dispose()
	if s.PlayOpening {
		t.Fatal("演示模式应直接显示预览")
	}
	if s.Model.NormalMode || s.Model.Flow != state.Checking || !s.FixedWindow {
		t.Fatal("explicit developer preview should be clearly separate and still fixed-size")
	}
}

func TestValidateExternalURLAllowsOnlyHTTPAndHTTPS(t *testing.T) {
	if got, ok := validateExternalURL("https://act.example.com/event?id=1"); !ok || got != "https://act.example.com/event?id=1" {
		t.Fatalf("valid https rejected: got=%q ok=%v", got, ok)
	}
	for _, bad := range []string{"", "file:///C:/Windows/win.ini", "javascript:alert(1)", "https://", "https://user:pass@example.com/"} {
		if _, ok := validateExternalURL(bad); ok {
			t.Errorf("bad URL accepted: %q", bad)
		}
	}
}

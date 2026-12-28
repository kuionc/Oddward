// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package system

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/nerv-base/Oddward/internal/gameinstall"
)

func TestGameDownloadBackendGameUsageRejectsJunctionEscape(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "game")
	outside := filepath.Join(base, "outside")
	testUsagePut(t, root, "Client/WindowsNoEditor/HT/Content/Paks/a.pak", bytes.Repeat([]byte("a"), 4096))
	testUsagePut(t, outside, "escape.bin", bytes.Repeat([]byte("x"), 32768))

	link := filepath.Join(root, "escape")
	if out, err := exec.Command("cmd", "/d", "/c", "mklink", "/J", link, outside).CombinedOutput(); err != nil {
		t.Fatalf("mklink /J failed: %v: %s", err, out)
	}
	defer os.Remove(link)

	b := &GameDownloadBackend{}
	logical, allocated, err := b.GameUsage(context.Background(), root)
	if !errors.Is(err, gameinstall.ErrUnsafeTarget) {
		t.Fatalf("err = %v, want ErrUnsafeTarget (logical=%v allocated=%v)", err, logical, allocated)
	}
}

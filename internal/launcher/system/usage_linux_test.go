// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package system

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/nerv-base/Oddward/internal/gameinstall"
)

func TestGameDownloadBackendGameUsageRejectsSymlinkEscape(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "game")
	outside := filepath.Join(base, "outside")
	testUsagePut(t, root, "Client/WindowsNoEditor/HT/Content/Paks/a.pak", bytes.Repeat([]byte("a"), 4096))
	testUsagePut(t, outside, "escape.bin", bytes.Repeat([]byte("x"), 32768))
	if err := os.Symlink(outside, filepath.Join(root, "escape")); err != nil {
		t.Fatal(err)
	}
	b := &GameDownloadBackend{}
	logical, allocated, err := b.GameUsage(context.Background(), root)
	if !errors.Is(err, gameinstall.ErrUnsafeTarget) {
		t.Fatalf("err = %v, want ErrUnsafeTarget (logical=%v allocated=%v)", err, logical, allocated)
	}
}

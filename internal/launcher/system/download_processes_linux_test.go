// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package system

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestObserveDownloadProcessesFromProc(t *testing.T) {
	root := t.TempDir()
	writeProc := func(pid, name string, data []byte) {
		t.Helper()
		dir := filepath.Join(root, pid)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	writeProc("100", "comm", []byte("HTGame.exe\n"))
	writeProc("200", "cmdline", []byte("C:\\Games\\NTELauncher\\NTEGame.exe\x00--flag\x00"))
	writeProc("300", "comm", []byte("bash\n"))
	if err := os.MkdirAll(filepath.Join(root, "not-a-pid"), 0o700); err != nil {
		t.Fatal(err)
	}
	got, err := observeDownloadProcessesAt(context.Background(), root)
	if err != nil || !got.game || !got.official {
		t.Fatalf("processes = %+v, %v", got, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := observeDownloadProcessesAt(ctx, root); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled observation = %v", err)
	}
}

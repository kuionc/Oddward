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

func TestObserveDownloadProcessesClassifiesOnlyExecutableSlot(t *testing.T) {
	cases := []struct {
		name, comm, cmdline string
		stat                string
		game, official      bool
	}{
		{"comm", "HTGame.exe\n", "", "", true, false},
		{"wine", "wine64\n", "wine64\x00C:\\Games\\HTGame.exe\x00", "", true, false},
		{"wine-preloader", "wine-preloader\n", "wine-preloader\x00wine64\x00C:\\Games\\NTELauncher\\NTEGame.exe\x00", "", false, true},
		{"proton", "python3\n", "python3\x00/opt/Proton/proton\x00waitforexitandrun\x00C:\\Games\\HTGame.exe\x00", "", true, false},
		{"proton-wrapper", "proton\n", "proton\x00run\x00C:\\Games\\NTELauncher\\NTEUpdate.exe\x00", "", false, true},
		{"checksum-only", "sha256sum\n", "sha256sum\x00/games/HTGame.exe\x00", "", false, false},
		{"copy-only", "cp\n", "cp\x00/games/NTEGame.exe\x00/backup/\x00", "", false, false},
		{"editor", "editor\n", "editor\x00/games/HTGame.exe\x00", "", false, false},
		{"zombie", "HTGame.exe\n", "HTGame.exe\x00", "1001 (HTGame.exe) Z 1 1", false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			proc := t.TempDir()
			dir := filepath.Join(proc, "1001")
			if err := os.Mkdir(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			for name, data := range map[string]string{
				"comm": tc.comm, "cmdline": tc.cmdline, "stat": tc.stat,
			} {
				if data == "" {
					continue
				}
				if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			got, err := observeDownloadProcessesAt(context.Background(), proc)
			if err != nil {
				t.Fatal(err)
			}
			if got.game != tc.game || got.official != tc.official {
				t.Fatalf("process classified game=%v official=%v, want game=%v official=%v", got.game, got.official, tc.game, tc.official)
			}
		})
	}
}

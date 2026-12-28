// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package system

import (
	"context"
	"os"
	"path/filepath"
	"strings"
)

func observeDownloadProcesses(ctx context.Context) (downloadProcesses, error) {
	return observeDownloadProcessesAt(ctx, "/proc")
}

func observeDownloadProcessesAt(ctx context.Context, procRoot string) (downloadProcesses, error) {
	entries, err := os.ReadDir(procRoot)
	if err != nil {
		return downloadProcesses{}, err
	}
	var result downloadProcesses
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return downloadProcesses{}, err
		}
		if !entry.IsDir() || !isNumericName(entry.Name()) {
			continue
		}
		dir := filepath.Join(procRoot, entry.Name())
		names := make([]string, 0, 6)
		if comm, err := os.ReadFile(filepath.Join(dir, "comm")); err == nil {
			names = append(names, strings.TrimSpace(string(comm)))
		}
		if cmdline, err := os.ReadFile(filepath.Join(dir, "cmdline")); err == nil {
			for _, arg := range strings.Split(string(cmdline), "\x00") {
				if arg == "" {
					continue
				}
				arg = strings.ReplaceAll(arg, `\`, "/")
				names = append(names, pathBase(arg))
			}
		}
		for _, name := range names {
			switch strings.ToLower(name) {
			case "htgame.exe":
				result.game = true
			case "ntegame.exe", "ntebrowser.exe", "nteupdate.exe", "ntelauncher.exe":
				result.official = true
			}
		}
	}
	return result, nil
}

func isNumericName(name string) bool {
	if name == "" {
		return false
	}
	for _, r := range name {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func pathBase(name string) string {
	return filepath.Base(strings.TrimRight(name, "/"))
}

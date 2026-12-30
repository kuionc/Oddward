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
		comm, _ := os.ReadFile(filepath.Join(dir, "comm"))
		cmdline, _ := os.ReadFile(filepath.Join(dir, "cmdline"))
		game, official := classifyDownloadProcess(strings.TrimSpace(string(comm)), string(cmdline))
		if !game && !official {
			continue
		}
		// A zombie still has a comm but no longer owns open files.
		if stat, err := os.ReadFile(filepath.Join(dir, "stat")); err == nil {
			text := string(stat)
			if i := strings.LastIndexByte(text, ')'); i >= 0 && i+2 < len(text) && (text[i+2] == 'Z' || text[i+2] == 'X') {
				continue
			}
		}
		result.game = result.game || game
		result.official = result.official || official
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

// classifyDownloadProcess marks only the executable slot of known Wine/Proton
// invocations. File arguments to tools such as cp or sha256sum are data, not
// running game executables.
func classifyDownloadProcess(comm, cmdline string) (game, official bool) {
	name := func(s string) string {
		return strings.ToLower(pathBase(strings.ReplaceAll(s, `\`, "/")))
	}
	mark := func(s string) {
		switch name(s) {
		case "htgame.exe":
			game = true
		case "ntegame.exe", "ntebrowser.exe", "nteupdate.exe", "ntelauncher.exe":
			official = true
		}
	}
	mark(comm)
	exe, rest, _ := strings.Cut(cmdline, "\x00")
	mark(exe)
	next := func() string {
		var s string
		s, rest, _ = strings.Cut(rest, "\x00")
		return s
	}
	tool := name(exe)
	if strings.HasPrefix(tool, "python") {
		tool = name(next())
	}
	switch tool {
	case "proton":
		switch next() {
		case "run", "waitforexitandrun", "runinprefix":
			mark(next())
		}
	case "wine-preloader", "wine64-preloader", "wine", "wine64", "wine-staging", "wine64-staging":
		arg := next()
		if name(arg) == "wine64" || name(arg) == "wine" {
			arg = next()
		}
		mark(arg)
	}
	return game, official
}

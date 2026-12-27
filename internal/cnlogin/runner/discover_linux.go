// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package runner

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// steamRoots are Steam data directories under the user's home, including the
// Flatpak Steam layout. They are searched for Proton builds in
// steamapps/common and compatibilitytools.d.
var steamRoots = []string{
	".steam/steam",
	".steam/root",
	".local/share/Steam",
	".var/app/com.valvesoftware.Steam/data/Steam",
}

// DiscoverProton scans common Steam locations under the current user's home
// for a Proton entry point. DW-Proton builds are preferred when present;
// manual configuration remains possible and takes precedence when supplied.
func DiscoverProton() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return "", fmt.Errorf("%w: home directory unavailable", ErrProton)
	}
	return findProtonIn(home)
}

func findProtonIn(home string) (string, error) {
	if home == "" || !filepath.IsAbs(home) {
		return "", fmt.Errorf("%w: home directory must be absolute", ErrProton)
	}
	var candidates []string
	for _, rel := range steamRoots {
		root := filepath.Join(home, rel)
		common := filepath.Join(root, "steamapps", "common")
		for _, dir := range protonDirs(common, true) {
			candidates = append(candidates, filepath.Join(common, dir, "proton"))
		}
		tools := filepath.Join(root, "compatibilitytools.d")
		for _, dir := range protonDirs(tools, false) {
			candidates = append(candidates, filepath.Join(tools, dir, "proton"))
		}
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		pi, pj := protonPriority(candidates[i]), protonPriority(candidates[j])
		if pi != pj {
			return pi < pj
		}
		return candidates[i] < candidates[j]
	})
	for _, candidate := range candidates {
		info, err := os.Stat(candidate)
		if err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0o111 != 0 {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("%w: no Proton installation found", ErrProton)
}

// protonPriority prefers DW-Proton builds, then Classic Proton builds, then
// any other compatibility tool.
func protonPriority(candidate string) int {
	base := filepath.Base(filepath.Dir(candidate))
	if strings.Contains(base, "DW-Proton") {
		return 0
	}
	if strings.HasPrefix(base, "Proton") {
		return 1
	}
	return 2
}

func protonDirs(dir string, requireProtonPrefix bool) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		if requireProtonPrefix && !strings.HasPrefix(entry.Name(), "Proton") {
			continue
		}
		names = append(names, entry.Name())
	}
	sort.Strings(names)
	return names
}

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

// systemCompatibilityTools are the system-wide compatibility tool directories
// used by distro-packaged Steam. User-local directories still take precedence
// when candidates have the same priority.
var systemCompatibilityTools = []string{
	"/usr/share/steam/compatibilitytools.d",
	"/usr/local/share/steam/compatibilitytools.d",
}

// DiscoverProton scans common Steam locations under the current user's home
// and system-wide compatibility tool directories for a Proton entry point.
// DW-Proton builds are preferred when present; manual configuration remains
// possible and takes precedence when supplied.
func DiscoverProton() (string, error) {
	candidates, err := DiscoverProtons()
	if err != nil {
		return "", err
	}
	return candidates[0], nil
}

// DiscoverProtons returns every executable Proton entry point found in the
// common Steam locations, DW-Proton and classic Proton builds first.
func DiscoverProtons() ([]string, error) {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return nil, fmt.Errorf("%w: home directory unavailable", ErrProton)
	}
	if !filepath.IsAbs(home) {
		return nil, fmt.Errorf("%w: home directory must be absolute", ErrProton)
	}
	out := findProtonsIn(home, systemCompatibilityTools...)
	if len(out) == 0 {
		return nil, fmt.Errorf("%w: no Proton installation found", ErrProton)
	}
	return out, nil
}

func findProtonIn(home string) (string, error) {
	if home == "" || !filepath.IsAbs(home) {
		return "", fmt.Errorf("%w: home directory must be absolute", ErrProton)
	}
	candidates := findProtonsIn(home)
	if len(candidates) == 0 {
		return "", fmt.Errorf("%w: no Proton installation found", ErrProton)
	}
	return candidates[0], nil
}

type protonCandidate struct {
	path string
	user bool
}

func findProtonsIn(home string, systemTools ...string) []string {
	var candidates []protonCandidate
	add := func(path string, user bool) {
		candidates = append(candidates, protonCandidate{path: path, user: user})
	}
	for _, rel := range steamRoots {
		root := filepath.Join(home, rel)
		common := filepath.Join(root, "steamapps", "common")
		for _, dir := range protonDirs(common, true) {
			add(filepath.Join(common, dir, "proton"), true)
		}
		tools := filepath.Join(root, "compatibilitytools.d")
		for _, dir := range protonDirs(tools, false) {
			add(filepath.Join(tools, dir, "proton"), true)
		}
	}
	for _, tools := range systemTools {
		for _, dir := range protonDirs(tools, false) {
			add(filepath.Join(tools, dir, "proton"), false)
		}
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		pi, pj := protonPriority(candidates[i].path), protonPriority(candidates[j].path)
		if pi != pj {
			return pi < pj
		}
		if candidates[i].user != candidates[j].user {
			return candidates[i].user
		}
		return candidates[i].path < candidates[j].path
	})
	seen := map[string]bool{}
	out := make([]string, 0, len(candidates))
	for _, candidate := range candidates {
		canonical, err := filepath.EvalSymlinks(candidate.path)
		if err != nil || seen[canonical] {
			continue
		}
		seen[canonical] = true
		info, err := os.Stat(candidate.path)
		if err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0o111 != 0 {
			out = append(out, candidate.path)
		}
	}
	return out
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
		if !entry.IsDir() && entry.Type()&os.ModeSymlink == 0 {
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

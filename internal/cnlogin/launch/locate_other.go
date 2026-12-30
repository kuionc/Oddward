// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !windows

package launch

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/nerv-base/Oddward/internal/gamelayout"
)

// ResolveInstallRoot maps an explicitly selected game root, fhd/Client tree,
// NTELauncher directory, or game executable to the installation root expected
// by InspectLocal. It interprets only the known layout suffix and never walks
// arbitrary ancestors looking for a game.
func ResolveInstallRoot(selected string) (string, error) {
	if selected == "" || strings.ContainsRune(selected, 0) || !filepath.IsAbs(selected) {
		return "", ErrFilesMissing
	}
	root := filepath.Clean(selected)
	if hasLocalGameLayout(root) {
		return root, nil
	}
	switch base := filepath.Base(root); {
	case strings.EqualFold(base, "HTGame.exe"):
		win64 := filepath.Dir(root)
		binaries := filepath.Dir(win64)
		ht := filepath.Dir(binaries)
		content := filepath.Dir(ht)
		if !strings.EqualFold(filepath.Base(win64), "Win64") ||
			!strings.EqualFold(filepath.Base(binaries), "Binaries") ||
			!strings.EqualFold(filepath.Base(ht), "HT") ||
			!strings.EqualFold(filepath.Base(content), "WindowsNoEditor") {
			return "", ErrFilesMissing
		}
		return rootFromContentDir(content)
	case strings.EqualFold(base, "WindowsNoEditor"):
		return rootFromContentDir(root)
	case strings.EqualFold(base, "Client"):
		return rootFromClientDir(root), nil
	case strings.EqualFold(base, gamelayout.FHD), strings.EqualFold(base, gamelayout.HD):
		return filepath.Dir(root), nil
	case strings.EqualFold(base, "NTELauncher"):
		return filepath.Dir(root), nil
	case strings.EqualFold(base, "NTEGame.exe"):
		launcher := filepath.Dir(root)
		if !strings.EqualFold(filepath.Base(launcher), "NTELauncher") {
			return "", ErrFilesMissing
		}
		return filepath.Dir(launcher), nil
	default:
		return root, nil
	}
}

func hasLocalGameLayout(root string) bool {
	launcher := filepath.Join(root, "NTELauncher", "NTEGame.exe")
	if info, err := os.Stat(launcher); err != nil || !info.Mode().IsRegular() {
		return false
	}
	for _, layout := range installLayouts {
		exe := filepath.Join(root, filepath.FromSlash(layout.game))
		if info, err := os.Stat(exe); err == nil && info.Mode().IsRegular() {
			return true
		}
	}
	return false
}

func rootFromContentDir(content string) (string, error) {
	client := filepath.Dir(content)
	if !strings.EqualFold(filepath.Base(client), "Client") {
		return "", ErrFilesMissing
	}
	return rootFromClientDir(client), nil
}

func rootFromClientDir(client string) string {
	branch := filepath.Dir(client)
	if strings.EqualFold(filepath.Base(branch), gamelayout.FHD) || strings.EqualFold(filepath.Base(branch), gamelayout.HD) {
		return filepath.Dir(branch)
	}
	return branch
}

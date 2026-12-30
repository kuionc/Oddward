// SPDX-License-Identifier: GPL-3.0-or-later

// Package gamelocate normalizes explicit game selections without running or
// modifying anything. A structural match is not integrity or login verification.
package gamelocate

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/nerv-base/Oddward/internal/game"
	"github.com/nerv-base/Oddward/internal/gamelayout"
)

// SelectionKind records which explicitly supported input shape was selected.
type SelectionKind uint8

const (
	SelectedRoot SelectionKind = iota
	SelectedClient
	SelectedContentRoot
	SelectedExecutable
)

// Installation is a structural snapshot, not a verified or runnable game.
// Root is the installation directory containing NTELauncher (and Client,
// fhd/Client or hd/Client); ContentRoot is the Client/WindowsNoEditor directory
// used by the game validator. Layout is "fhd", "hd" or "" (flat Client).
type Installation struct {
	Root, Client, ContentRoot, Executable, AppID, Branch string
	Layout                                               string
	SelectedKind                                         SelectionKind
}

// ErrNotInstallation is the existing structural validator's sentinel, so callers
// can use errors.Is without depending on its diagnostic wording.
var ErrNotInstallation = game.ErrNotInstallation

func hasLayoutContent(root, layout string) bool {
	if !gamelayout.ValidDir(layout) {
		return false
	}
	info, err := os.Stat(filepath.Join(root, filepath.FromSlash(gamelayout.ContentRel(layout))))
	return err == nil && info.IsDir()
}

func hasAnyLayoutContent(root string) bool {
	for _, layout := range []string{gamelayout.Flat, gamelayout.FHD, gamelayout.HD} {
		if hasLayoutContent(root, layout) {
			return true
		}
	}
	return false
}

func hasNTELauncher(root string) bool {
	info, err := os.Stat(filepath.Join(root, "NTELauncher"))
	return err == nil && info.IsDir()
}

// isInstallationRoot reports whether path itself is an installation root rather
// than a quality directory under a parent root. A root named HD/FHD with its
// own supported content tree and NTELauncher marker wins over the directory
// name; a quality directory is recognized when its parent contains a root tree.
func isInstallationRoot(path string) bool {
	clean := filepath.Clean(path)
	if !hasAnyLayoutContent(clean) {
		return false
	}
	if hasNTELauncher(clean) {
		return true
	}
	base := strings.ToLower(filepath.Base(clean))
	if base != gamelayout.FHD && base != gamelayout.HD {
		return true
	}
	parent := filepath.Dir(clean)
	if parent == clean {
		return false
	}
	if hasNTELauncher(parent) || hasAnyLayoutContent(parent) {
		return false
	}
	return true
}

func layoutFromClient(client string) (root, layout, content string, err error) {
	client = filepath.Clean(client)
	if !strings.EqualFold(filepath.Base(client), "Client") {
		return "", "", "", fmt.Errorf("%w: expected Client directory", ErrNotInstallation)
	}
	parent := filepath.Dir(client)
	switch strings.ToLower(filepath.Base(parent)) {
	case gamelayout.FHD, gamelayout.HD:
		if isInstallationRoot(parent) {
			layout, root = gamelayout.Flat, parent
		} else {
			layout, root = strings.ToLower(filepath.Base(parent)), filepath.Dir(parent)
		}
	default:
		layout, root = gamelayout.Flat, parent
	}
	return root, layout, filepath.Join(client, "WindowsNoEditor"), nil
}

// Inspect accepts an explicitly selected Root, quality directory (fhd/hd),
// Client, WindowsNoEditor, or exact HTGame.exe path. It returns the top-level
// installation root, never guesses a root by walking arbitrary parents, and
// never executes or changes a file. The result is a read-only structural
// snapshot, not launch authorization: callers must revalidate at the actual
// host boundary to address later changes.
func Inspect(ctx context.Context, selected string) (Installation, error) {
	if err := ctx.Err(); err != nil {
		return Installation{}, err
	}
	if !filepath.IsAbs(selected) {
		return Installation{}, fmt.Errorf("%w: selection must be absolute", ErrNotInstallation)
	}
	selected = filepath.Clean(selected)
	kind := SelectedRoot
	var (
		root, layout, client, content string
		err                           error
	)
	switch base := filepath.Base(selected); {
	case strings.EqualFold(base, "HTGame.exe"):
		kind = SelectedExecutable
		content = selected
		for range 4 {
			content = filepath.Dir(content)
		}
		want := filepath.Join(content, "HT", "Binaries", "Win64", "HTGame.exe")
		if !strings.EqualFold(selected, want) {
			return Installation{}, fmt.Errorf("%w: executable is outside the supported layout", ErrNotInstallation)
		}
		client = filepath.Dir(content)
		root, layout, content, err = layoutFromClient(client)
		if err != nil {
			return Installation{}, err
		}
	case strings.EqualFold(base, "WindowsNoEditor"):
		kind = SelectedContentRoot
		client = filepath.Dir(selected)
		root, layout, content, err = layoutFromClient(client)
		if err != nil {
			return Installation{}, err
		}
	case strings.EqualFold(base, "Client"):
		kind = SelectedClient
		client = selected
		root, layout, content, err = layoutFromClient(selected)
		if err != nil {
			return Installation{}, err
		}
	case strings.EqualFold(base, gamelayout.FHD) || strings.EqualFold(base, gamelayout.HD):
		if isInstallationRoot(selected) {
			root = selected
			layout = gamelayout.Detect(root, "")
			client = filepath.Join(root, filepath.FromSlash(gamelayout.ClientRel(layout)))
			content = filepath.Join(root, filepath.FromSlash(gamelayout.ContentRel(layout)))
		} else {
			root = filepath.Dir(selected)
			layout = strings.ToLower(base)
			client = filepath.Join(selected, "Client")
			content = filepath.Join(client, "WindowsNoEditor")
		}
	default:
		root = selected
		layout = gamelayout.Detect(root, "")
		client = filepath.Join(root, filepath.FromSlash(gamelayout.ClientRel(layout)))
		content = filepath.Join(root, filepath.FromSlash(gamelayout.ContentRel(layout)))
	}
	if !filepath.IsAbs(content) || !filepath.IsAbs(client) || !filepath.IsAbs(root) {
		return Installation{}, fmt.Errorf("%w: selection must resolve to an absolute path", ErrNotInstallation)
	}
	if !strings.EqualFold(filepath.Base(content), "WindowsNoEditor") || !strings.EqualFold(filepath.Base(client), "Client") {
		return Installation{}, fmt.Errorf("%w: expected Client/WindowsNoEditor", ErrNotInstallation)
	}

	// Reuse the mature validator: local volume, ancestor reparse rejection,
	// root-scoped access, bounded metadata, PE64 identity, content, app and branch.
	// Do not replace these with a few Stat calls or follow links to make a match.
	checked, err := game.Inspect(ctx, content)
	if err != nil {
		return Installation{}, err
	}
	if err := ctx.Err(); err != nil {
		return Installation{}, err
	}
	if !strings.EqualFold(checked.Root, content) {
		return Installation{}, fmt.Errorf("%w: selected layout did not match the validated content root", ErrNotInstallation)
	}
	return Installation{
		Root: root, Client: client, ContentRoot: checked.Root,
		Executable: checked.Executable, AppID: checked.AppID, Branch: checked.Branch,
		Layout: layout, SelectedKind: kind,
	}, nil
}

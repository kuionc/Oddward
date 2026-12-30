// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package launch

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

var (
	// ErrOutsidePrefix reports that a new installation directory is not
	// strictly inside an existing usable Proton/Wine prefix drive_c.
	ErrOutsidePrefix = errors.New("install directory must be inside a usable Proton/Wine prefix drive_c")
	// ErrUnsafePrefixPath reports a symlink, non-directory or malformed path
	// between the prefix drive_c and the selected installation directory.
	ErrUnsafePrefixPath = errors.New("unsafe path inside Proton/Wine prefix")
)

// InferPrefix derives STEAM_COMPAT_DATA_PATH from a game root that lives
// inside a Wine/Proton prefix. It understands the Faugus layout
// (<prefix>/drive_c/...), the standard Proton layout
// (<prefix>/pfx/drive_c/...), and selections made through dosdevices/c.
// It returns "" when no existing prefix root can be identified.
func InferPrefix(root string) string {
	root = strings.TrimSpace(root)
	if root == "" || !filepath.IsAbs(root) {
		return ""
	}
	candidates := []string{root}
	if resolved, err := filepath.EvalSymlinks(root); err == nil && resolved != root {
		candidates = append(candidates, resolved)
	}
	for _, candidate := range candidates {
		if prefix := inferPrefixFromPath(candidate); prefix != "" {
			return prefix
		}
	}
	return ""
}

func inferPrefixFromPath(path string) string {
	clean := filepath.Clean(path)
	parts := strings.Split(clean, string(filepath.Separator))
	for i := len(parts) - 1; i >= 0; i-- {
		switch {
		case strings.EqualFold(parts[i], "drive_c") && i > 0:
			parent := absoluteJoin(parts[:i])
			if parent == "" || parent == string(filepath.Separator) {
				continue
			}
			if strings.EqualFold(filepath.Base(parent), "pfx") && filepath.Dir(parent) != parent {
				parent = filepath.Dir(parent)
			}
			if IsPrefix(parent) {
				return parent
			}
		case strings.EqualFold(parts[i], "dosdevices") && i > 0 && i+2 < len(parts) && strings.EqualFold(parts[i+1], "c"):
			prefix := absoluteJoin(parts[:i])
			if prefix != "" && prefix != string(filepath.Separator) && IsPrefix(prefix) {
				return prefix
			}
		}
	}
	return ""
}

// absoluteJoin keeps the leading separator of an absolute split path.
func absoluteJoin(parts []string) string {
	if len(parts) == 0 {
		return ""
	}
	if parts[0] == "" {
		return string(filepath.Separator) + filepath.Join(parts[1:]...)
	}
	return filepath.Join(parts...)
}

// IsPrefix reports whether prefix is an existing usable Wine/Proton prefix
// with a drive_c directory and a familiar prefix marker.
func IsPrefix(prefix string) bool {
	if prefix == "" || !filepath.IsAbs(prefix) {
		return false
	}
	hasDriveC := isDirectory(filepath.Join(prefix, "drive_c")) ||
		isDirectory(filepath.Join(prefix, "pfx", "drive_c"))
	if !hasDriveC {
		return false
	}
	for _, marker := range []string{
		"dosdevices",
		filepath.Join("pfx", "dosdevices"),
		"system.reg",
		filepath.Join("pfx", "system.reg"),
	} {
		if _, err := os.Stat(filepath.Join(prefix, marker)); err == nil {
			return true
		}
	}
	return false
}

func isDirectory(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// ResolvePrefix prefers an explicit --prefix/ODDWARD_PREFIX value, then a
// prefix inferred from the selected game root, and finally the default
// per-user XDG prefix. The game installation may live outside the prefix.
func ResolvePrefix(root, configured string) string {
	if configured = strings.TrimSpace(configured); configured != "" {
		return configured
	}
	if inferred := InferPrefix(root); inferred != "" {
		return inferred
	}
	if dataHome := strings.TrimSpace(os.Getenv("XDG_DATA_HOME")); filepath.IsAbs(dataHome) {
		return filepath.Join(dataHome, "oddward", "prefix", "nte")
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		return filepath.Join(home, ".local", "share", "oddward", "prefix", "nte")
	}
	return ""
}

// ValidateNewInstallRoot verifies that path is a new game installation
// directory strictly inside an existing usable Proton/Wine prefix's drive_c
// or pfx/drive_c. It returns the canonical absolute installation root and the
// canonical prefix root that must be reused as STEAM_COMPAT_DATA_PATH.
//
// The selected path need not exist yet, but every existing component from the
// prefix down must be a real directory rather than a symlink. Prefix ancestors
// may be symlinked; those are resolved once and the canonical root is returned.
func ValidateNewInstallRoot(path string) (root, prefix string, err error) {
	if path == "" || strings.ContainsRune(path, 0) || !filepath.IsAbs(path) || strings.HasPrefix(path, "//") {
		return "", "", ErrOutsidePrefix
	}
	clean := filepath.Clean(path)
	parts := strings.Split(clean, string(filepath.Separator))
	for i := len(parts) - 2; i >= 0; i-- {
		if !strings.EqualFold(parts[i], "drive_c") {
			continue
		}
		candidate := absoluteJoin(parts[:i])
		if candidate == "" || candidate == string(filepath.Separator) {
			continue
		}
		layoutPFX := false
		if strings.EqualFold(filepath.Base(candidate), "pfx") && filepath.Dir(candidate) != candidate {
			candidate = filepath.Dir(candidate)
			layoutPFX = true
		}
		if !IsPrefix(candidate) {
			continue
		}
		driveC := absoluteJoin(parts[:i+1])
		rel, relErr := filepath.Rel(driveC, clean)
		if relErr != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
			return "", "", ErrOutsidePrefix
		}
		canonicalPrefix, evalErr := filepath.EvalSymlinks(candidate)
		if evalErr != nil || !IsPrefix(canonicalPrefix) {
			return "", "", ErrUnsafePrefixPath
		}
		canonicalRoot, checkErr := checkPrefixChain(canonicalPrefix, layoutPFX, rel)
		if checkErr != nil {
			return "", "", checkErr
		}
		return canonicalRoot, canonicalPrefix, nil
	}
	return "", "", ErrOutsidePrefix
}

func checkPrefixChain(prefix string, layoutPFX bool, rel string) (string, error) {
	current := prefix
	if layoutPFX {
		current = filepath.Join(current, "pfx")
		if err := requireRealDirectory(current); err != nil {
			return "", err
		}
	}
	current = filepath.Join(current, "drive_c")
	if err := requireRealDirectory(current); err != nil {
		return "", err
	}
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		if part == "" || part == "." || part == ".." {
			return "", ErrUnsafePrefixPath
		}
		current = filepath.Join(current, part)
		info, err := os.Lstat(current)
		if errors.Is(err, os.ErrNotExist) {
			// Remaining components do not exist yet; they are lexically inside
			// drive_c and will be created by the caller with safe directory checks.
			break
		}
		if err != nil {
			return "", err
		}
		if info.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 || !info.IsDir() {
			return "", ErrUnsafePrefixPath
		}
	}
	return current, nil
}

func requireRealDirectory(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if info.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 || !info.IsDir() {
		return ErrUnsafePrefixPath
	}
	return nil
}

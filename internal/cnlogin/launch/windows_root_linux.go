//go:build linux

// SPDX-License-Identifier: GPL-3.0-or-later

package launch

import (
	"errors"
	"fmt"
	"os"
	pathpkg "path"
	"path/filepath"
	"strings"
)

// ErrWindowsRootMismatch reports that an explicit Windows game root does not
// map to the inspected Linux installation under the selected Proton prefix.
var ErrWindowsRootMismatch = errors.New("cnlogin/launch: Windows game root does not match installation")

// ResolveWindowsRoot returns the Windows path the helper must use for root.
// An empty configured value is derived automatically: paths inside the selected
// prefix's C drive become C:\..., while all other host paths use Wine's Z:\...
// mapping. An explicit configured value is validated against the selected
// prefix and the real root; mismatches fail closed.
func ResolveWindowsRoot(root, prefix, configured string) (string, error) {
	root = strings.TrimSpace(root)
	if root == "" || !filepath.IsAbs(root) || strings.ContainsAny(root, "\x00\r\n") {
		return "", ErrWindowsRootMismatch
	}
	cleanRoot := filepath.Clean(root)
	resolvedRoot, err := filepath.EvalSymlinks(cleanRoot)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrWindowsRootMismatch, err)
	}
	configured = strings.TrimSpace(configured)
	if configured == "" {
		if driveC := prefixDriveC(prefix); driveC != "" && pathWithin(driveC, resolvedRoot) {
			if rel, rerr := filepath.Rel(driveC, resolvedRoot); rerr == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				return `C:\` + strings.ReplaceAll(rel, string(filepath.Separator), `\`), nil
			}
		}
		return toWindowsZ(cleanRoot), nil
	}
	if strings.ContainsAny(configured, "\x00\r\n") {
		return "", ErrWindowsRootMismatch
	}
	norm := strings.ReplaceAll(configured, `\`, "/")
	if len(norm) < 3 || norm[1] != ':' || norm[2] != '/' || !isASCIIAlpha(norm[0]) {
		return "", ErrWindowsRootMismatch
	}
	drive := strings.ToUpper(norm[:1])
	rest := pathpkg.Clean("/" + norm[3:])
	if rest == "/" {
		return "", ErrWindowsRootMismatch
	}
	relSlash := strings.TrimPrefix(rest, "/")
	switch drive {
	case "Z":
		candidate := filepath.Clean(filepath.FromSlash(rest))
		resolved, rerr := filepath.EvalSymlinks(candidate)
		if rerr != nil || resolved != resolvedRoot {
			return "", ErrWindowsRootMismatch
		}
		return `Z:\` + strings.ReplaceAll(relSlash, "/", `\`), nil
	case "C":
		driveC := prefixDriveC(prefix)
		if driveC == "" {
			return "", ErrWindowsRootMismatch
		}
		candidate := filepath.Join(driveC, filepath.FromSlash(relSlash))
		resolved, rerr := filepath.EvalSymlinks(candidate)
		if rerr != nil || resolved != resolvedRoot {
			return "", ErrWindowsRootMismatch
		}
		rel, rerr := filepath.Rel(driveC, resolved)
		if rerr != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return "", ErrWindowsRootMismatch
		}
		return `C:\` + strings.ReplaceAll(rel, string(filepath.Separator), `\`), nil
	default:
		rootLink := prefixDosDevice(prefix, strings.ToLower(drive))
		if rootLink == "" {
			return "", ErrWindowsRootMismatch
		}
		base, rerr := filepath.EvalSymlinks(rootLink)
		if rerr != nil {
			return "", ErrWindowsRootMismatch
		}
		candidate := filepath.Join(base, filepath.FromSlash(relSlash))
		resolved, rerr := filepath.EvalSymlinks(candidate)
		if rerr != nil || resolved != resolvedRoot {
			return "", ErrWindowsRootMismatch
		}
		rel, rerr := filepath.Rel(base, resolved)
		if rerr != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return "", ErrWindowsRootMismatch
		}
		return drive + `:\` + strings.ReplaceAll(rel, string(filepath.Separator), `\`), nil
	}
}

func isASCIIAlpha(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

func toWindowsZ(path string) string {
	clean := filepath.Clean(path)
	if clean == "/" {
		return `Z:\`
	}
	return `Z:` + strings.ReplaceAll(clean, "/", `\`)
}

// prefixDriveC locates the selected prefix's real C drive directory. Both the
// Faugus layout (<prefix>/drive_c) and the standard Proton layout
// (<prefix>/pfx/drive_c) are supported.
func prefixDriveC(prefix string) string {
	prefix = strings.TrimSpace(prefix)
	if prefix == "" || !filepath.IsAbs(prefix) || strings.ContainsAny(prefix, "\x00\r\n") {
		return ""
	}
	resolved, err := filepath.EvalSymlinks(prefix)
	if err != nil {
		return ""
	}
	for _, candidate := range []string{
		filepath.Join(resolved, "drive_c"),
		filepath.Join(resolved, "pfx", "drive_c"),
	} {
		info, lerr := os.Lstat(candidate)
		if lerr != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			continue
		}
		if real, rerr := filepath.EvalSymlinks(candidate); rerr == nil {
			return real
		}
	}
	return ""
}

func prefixDosDevice(prefix, letter string) string {
	prefix = strings.TrimSpace(prefix)
	if prefix == "" || !filepath.IsAbs(prefix) {
		return ""
	}
	resolved, err := filepath.EvalSymlinks(prefix)
	if err != nil {
		return ""
	}
	for _, dir := range []string{filepath.Join(resolved, "dosdevices"), filepath.Join(resolved, "pfx", "dosdevices")} {
		entry := filepath.Join(dir, letter+":")
		if info, lerr := os.Lstat(entry); lerr == nil && info.Mode()&os.ModeSymlink != 0 {
			return entry
		}
	}
	return ""
}

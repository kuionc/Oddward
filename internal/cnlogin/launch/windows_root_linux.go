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
// An empty configured value is derived automatically from the selected prefix's
// C drive or its dosdevices Z: mapping. An explicit configured value is
// validated against the selected prefix's real drive mapping and the real root;
// mismatches fail closed.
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
		if driveC, ok, err := driveBase(prefix, 'C'); err != nil {
			return "", err
		} else if ok && pathWithin(driveC, resolvedRoot) {
			if rel, rerr := filepath.Rel(driveC, resolvedRoot); rerr == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				return `C:\` + strings.ReplaceAll(rel, string(filepath.Separator), `\`), nil
			}
		}
		zBase, ok, err := driveBase(prefix, 'Z')
		if err != nil {
			return "", err
		}
		if !ok {
			return "", ErrWindowsRootMismatch
		}
		rel, rerr := filepath.Rel(zBase, resolvedRoot)
		if rerr != nil || filepath.IsAbs(rel) || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return "", ErrWindowsRootMismatch
		}
		if rel == "." {
			return `Z:\`, nil
		}
		return `Z:\` + strings.ReplaceAll(rel, string(filepath.Separator), `\`), nil
	}
	if strings.ContainsAny(configured, "\x00\r\n") {
		return "", ErrWindowsRootMismatch
	}
	norm := strings.ReplaceAll(configured, `\`, "/")
	if len(norm) < 3 || norm[1] != ':' || norm[2] != '/' || !isASCIIAlpha(norm[0]) {
		return "", ErrWindowsRootMismatch
	}
	drive := norm[0]
	if drive >= 'a' && drive <= 'z' {
		drive -= 'a' - 'A'
	}
	rest := pathpkg.Clean("/" + norm[3:])
	if rest == "/" {
		return "", ErrWindowsRootMismatch
	}
	relSlash := strings.TrimPrefix(rest, "/")
	base, ok, err := driveBase(prefix, drive)
	if err != nil {
		return "", err
	}
	if !ok {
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
	return string(drive) + `:\` + strings.ReplaceAll(rel, string(filepath.Separator), `\`), nil
}

func isASCIIAlpha(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

// driveBase resolves one Windows drive letter for prefix. Existing
// dosdevices/<letter>: mappings take precedence (including remapped Z:);
// otherwise C falls back to drive_c and Z falls back to Wine's host root /.
func driveBase(prefix string, drive byte) (string, bool, error) {
	prefix = strings.TrimSpace(prefix)
	if prefix == "" || !filepath.IsAbs(prefix) || strings.ContainsAny(prefix, "\x00\r\n") {
		return "", false, nil
	}
	resolved, err := filepath.EvalSymlinks(prefix)
	if err != nil {
		return "", false, nil
	}
	for _, dir := range []string{filepath.Join(resolved, "dosdevices"), filepath.Join(resolved, "pfx", "dosdevices")} {
		entry := filepath.Join(dir, strings.ToLower(string(drive))+":")
		info, lerr := os.Lstat(entry)
		if errors.Is(lerr, os.ErrNotExist) {
			continue
		}
		if lerr != nil || info.Mode()&os.ModeSymlink == 0 {
			return "", false, ErrWindowsRootMismatch
		}
		target, terr := filepath.EvalSymlinks(entry)
		if terr != nil {
			return "", false, ErrWindowsRootMismatch
		}
		st, serr := os.Stat(target)
		if serr != nil || !st.IsDir() {
			return "", false, ErrWindowsRootMismatch
		}
		return filepath.Clean(target), true, nil
	}
	switch drive {
	case 'C':
		if driveC := prefixDriveC(prefix); driveC != "" {
			return driveC, true, nil
		}
		return "", false, nil
	case 'Z':
		return string(filepath.Separator), true, nil
	default:
		return "", false, nil
	}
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

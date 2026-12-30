//go:build linux

// SPDX-License-Identifier: GPL-3.0-or-later

package launch

import (
	"errors"
	"fmt"
	pathpkg "path"
	"path/filepath"
	"strings"

	"github.com/nerv-base/Oddward/internal/cnlogin/winepath"
)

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
		drive, rel, err := winepath.MatchDrive(prefix, resolvedRoot)
		if errors.Is(err, winepath.ErrInvalidMapping) {
			return "", fmt.Errorf("%w: %v", ErrWindowsRootMismatch, err)
		}
		if err != nil {
			return "", ErrWindowsRootMismatch
		}
		if rel == "." {
			if drive != 'Z' {
				return "", ErrWindowsRootMismatch
			}
			return `Z:\`, nil
		}
		return string(drive) + `:\` + strings.ReplaceAll(rel, string(filepath.Separator), `\`), nil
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

func driveBase(prefix string, drive byte) (string, bool, error) {
	base, ok, err := winepath.DriveBase(prefix, drive)
	if err != nil {
		return "", false, fmt.Errorf("%w: %v", ErrWindowsRootMismatch, err)
	}
	return base, ok, nil
}

func isASCIIAlpha(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

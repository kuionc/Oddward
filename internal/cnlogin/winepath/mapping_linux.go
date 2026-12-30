// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

// Package winepath is the single resolver for Wine/Proton drive mappings.
// Game roots, helper executables, bridge pointers and preflight checks all use
// it so they cannot disagree about a remapped dosdevices entry.
package winepath

import (
	"errors"
	"os"
	pathpkg "path"
	"path/filepath"
	"strings"
)

var (
	// ErrInvalidPath reports a path that cannot be represented in the prefix.
	ErrInvalidPath = errors.New("cnlogin/winepath: invalid path")
	// ErrInvalidMapping reports an existing dosdevices entry that is broken or
	// not a directory symlink. A prefix that does not exist yet is not corrupt;
	// it uses the default mapping so first launch can initialize it.
	ErrInvalidMapping = errors.New("cnlogin/winepath: invalid drive mapping")
)

// DriveBase resolves one Windows drive letter to its host directory. Existing
// dosdevices/<letter>: symlinks take precedence, including remapped Z:.
// A missing prefix (first initialization) and a missing entry fall back to
// the default C drive_c or Z host root. A present but broken entry fails
// closed with ErrInvalidMapping.
func DriveBase(prefix string, drive byte) (string, bool, error) {
	drive = normalizeDrive(drive)
	if drive < 'A' || drive > 'Z' {
		return "", false, nil
	}
	prefix = strings.TrimSpace(prefix)
	if prefix == "" {
		if drive == 'Z' {
			return string(filepath.Separator), true, nil
		}
		return "", false, nil
	}
	if !filepath.IsAbs(prefix) || strings.ContainsAny(prefix, "\x00\r\n") {
		return "", false, nil
	}
	cleanPrefix := filepath.Clean(prefix)
	resolved, err := filepath.EvalSymlinks(cleanPrefix)
	if errors.Is(err, os.ErrNotExist) {
		return defaultDrive(cleanPrefix, drive, false), defaultDriveAvailable(drive), nil
	}
	if err != nil {
		return "", false, ErrInvalidMapping
	}
	info, err := os.Stat(resolved)
	if err != nil || !info.IsDir() {
		return "", false, ErrInvalidMapping
	}
	foundLink := false
	for _, dir := range []string{filepath.Join(resolved, "dosdevices"), filepath.Join(resolved, "pfx", "dosdevices")} {
		entry := filepath.Join(dir, strings.ToLower(string(drive))+":")
		linfo, lerr := os.Lstat(entry)
		if errors.Is(lerr, os.ErrNotExist) {
			continue
		}
		foundLink = true
		if lerr != nil || linfo.Mode()&os.ModeSymlink == 0 {
			return "", false, ErrInvalidMapping
		}
		target, terr := filepath.EvalSymlinks(entry)
		if terr != nil {
			return "", false, ErrInvalidMapping
		}
		st, serr := os.Stat(target)
		if serr != nil || !st.IsDir() {
			return "", false, ErrInvalidMapping
		}
		return filepath.Clean(target), true, nil
	}
	if foundLink {
		return "", false, nil
	}
	switch drive {
	case 'C':
		if base := existingDriveC(resolved); base != "" {
			return base, true, nil
		}
		return defaultDrive(resolved, drive, true), true, nil
	case 'Z':
		return string(filepath.Separator), true, nil
	default:
		return "", false, nil
	}
}

func normalizeDrive(drive byte) byte {
	if drive >= 'a' && drive <= 'z' {
		drive -= 'a' - 'A'
	}
	return drive
}

func defaultDrive(prefix string, drive byte, created bool) string {
	switch drive {
	case 'C':
		if created {
			return filepath.Join(prefix, "pfx", "drive_c")
		}
		return ""
	case 'Z':
		return string(filepath.Separator)
	}
	return ""
}

func defaultDriveAvailable(drive byte) bool { return drive == 'Z' }

func existingDriveC(resolved string) string {
	for _, candidate := range []string{
		filepath.Join(resolved, "drive_c"),
		filepath.Join(resolved, "pfx", "drive_c"),
	} {
		info, err := os.Lstat(candidate)
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			continue
		}
		if real, err := filepath.EvalSymlinks(candidate); err == nil {
			return real
		}
	}
	return ""
}

// MatchDrive finds the first mapped Windows drive that contains hostPath,
// using the same preference order as HostToWindows: C, Z, then A-Y. It returns
// the drive letter and the path relative to that drive's host base. Callers
// that need a Windows path (HostToWindows, game-root resolution) share this
// selection so they cannot disagree when Z: is remapped or only another drive
// covers the installation.
func MatchDrive(prefix, hostPath string) (byte, string, error) {
	hostPath = strings.TrimSpace(hostPath)
	if hostPath == "" || !filepath.IsAbs(hostPath) || strings.ContainsAny(hostPath, "\x00\r\n") {
		return 0, "", ErrInvalidPath
	}
	clean := filepath.Clean(hostPath)
	// Compare canonical paths when the target exists, otherwise keep the clean
	// lexical path for callers validating not-yet-created destinations.
	if resolved, err := filepath.EvalSymlinks(clean); err == nil {
		clean = resolved
	}
	order := []byte{'C', 'Z'}
	for d := byte('A'); d <= 'Y'; d++ {
		if d != 'C' {
			order = append(order, d)
		}
	}
	for _, drive := range order {
		base, ok, err := DriveBase(prefix, drive)
		if err != nil {
			return 0, "", err
		}
		if !ok {
			continue
		}
		rel, rerr := filepath.Rel(base, clean)
		if rerr != nil || filepath.IsAbs(rel) || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			continue
		}
		return drive, rel, nil
	}
	return 0, "", ErrInvalidPath
}

// HostToWindows maps an absolute host path to the Windows path seen inside
// prefix. It prefers the prefix C drive, then Z, then any other mapped drive.
// A remapped Z that no longer covers the host path fails closed.
func HostToWindows(prefix, hostPath string) (string, error) {
	drive, rel, err := MatchDrive(prefix, hostPath)
	if err != nil {
		return "", err
	}
	if rel == "." {
		return string(drive) + `:\`, nil
	}
	return string(drive) + `:\` + strings.ReplaceAll(rel, string(filepath.Separator), `\`), nil
}

// WindowsToHost maps an absolute Windows drive path to its host path using the
// actual dosdevices mapping of prefix. Relative paths, malformed drives and
// broken mappings fail closed.
func WindowsToHost(prefix, windowsPath string) (string, error) {
	raw := strings.TrimSpace(windowsPath)
	if len(raw) < 3 || strings.ContainsAny(raw, "\x00\r\n") {
		return "", ErrInvalidPath
	}
	drive := normalizeDrive(raw[0])
	if drive < 'A' || drive > 'Z' || raw[1] != ':' || (raw[2] != '\\' && raw[2] != '/') {
		return "", ErrInvalidPath
	}
	base, ok, err := DriveBase(prefix, drive)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", ErrInvalidPath
	}
	rest := strings.ReplaceAll(raw[3:], `\`, "/")
	clean := pathpkg.Clean("/" + strings.TrimLeft(rest, "/"))
	if clean == "/" {
		return filepath.Clean(base), nil
	}
	return filepath.Join(base, filepath.FromSlash(strings.TrimPrefix(clean, "/"))), nil
}

// InferPrefix returns the prefix root enclosing a host path that lives under a
// drive_c directory. It is only a fallback for callers that do not know the
// selected prefix; remapped drives outside drive_c always need the explicit
// prefix.
func InferPrefix(hostPath string) string {
	if hostPath == "" || !filepath.IsAbs(hostPath) {
		return ""
	}
	clean := filepath.Clean(hostPath)
	parts := strings.Split(clean, string(filepath.Separator))
	for i := len(parts) - 1; i >= 0; i-- {
		if !strings.EqualFold(parts[i], "drive_c") {
			continue
		}
		if i == 0 {
			return ""
		}
		candidate := strings.Join(parts[:i], string(filepath.Separator))
		if candidate == "" {
			candidate = string(filepath.Separator)
		}
		if strings.EqualFold(filepath.Base(candidate), "pfx") {
			parent := filepath.Dir(candidate)
			if parent != candidate {
				candidate = parent
			}
		}
		return candidate
	}
	return ""
}

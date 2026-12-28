// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package gameinstall

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

func migrationPathEqual(a, b string) bool {
	return strings.EqualFold(a, b)
}

func migrationPathKey(path string) string { return strings.ToUpper(path) }

func migrationPathsOverlap(a, b string) bool {
	return txnPathsOverlap(strings.ToUpper(filepath.Clean(a)), strings.ToUpper(filepath.Clean(b)))
}

func migrationRootPath(name string) (string, error) {
	if err := txnAbsoluteSafe(name); err != nil {
		return "", err
	}
	drive, err := windows.UTF16PtrFromString(filepath.VolumeName(name) + string(filepath.Separator))
	if err != nil {
		return "", err
	}
	if kind := windows.GetDriveType(drive); kind != windows.DRIVE_FIXED && kind != windows.DRIVE_REMOVABLE {
		return "", ErrUnsafeTarget
	}
	return resolveMigrationPath(name)
}

// migrationMove uses a volume GUID path so a same-volume rename refuses to
// overwrite a concurrently created destination.
func migrationMove(root *os.Root, from, to string) error {
	if err := txnSafe(root, from, false); err != nil {
		return err
	}
	if err := txnSafe(root, to, true); err != nil {
		return err
	}
	dir, err := txnGUIDRootPath(root)
	if err != nil {
		return err
	}
	oldName, err := windows.UTF16PtrFromString(filepath.Join(dir, filepath.FromSlash(from)))
	if err != nil {
		return err
	}
	newName, err := windows.UTF16PtrFromString(filepath.Join(dir, filepath.FromSlash(to)))
	if err != nil {
		return err
	}
	return windows.MoveFileEx(oldName, newName, windows.MOVEFILE_WRITE_THROUGH)
}

// resolveMigrationPath validates every existing prefix is a real directory and
// returns a volume-GUID canonical path preserving any missing tail.
func resolveMigrationPath(name string) (string, error) {
	if !filepath.IsAbs(name) {
		return "", ErrUnsafeTarget
	}
	clean := filepath.Clean(name)
	volume := filepath.VolumeName(clean)
	if len(volume) != 2 || strings.HasPrefix(clean, `\\`) {
		return "", ErrUnsafeTarget
	}
	current := volume + string(filepath.Separator)
	parts := strings.Split(strings.TrimPrefix(clean, current), string(filepath.Separator))
	existing := current
	var missing []string
	for _, part := range parts {
		if part == "" {
			continue
		}
		if len(missing) > 0 {
			missing = append(missing, part)
			continue
		}
		next := filepath.Join(current, part)
		st, err := os.Lstat(next)
		if errors.Is(err, os.ErrNotExist) {
			missing = append(missing, part)
			continue
		}
		if err != nil {
			return "", err
		}
		if txnReparse(st) || !st.IsDir() {
			return "", ErrUnsafeTarget
		}
		current = next
		existing = next
	}
	root, err := os.OpenRoot(existing)
	if err != nil {
		return "", err
	}
	defer root.Close()
	guid, err := txnGUIDRootPath(root)
	if err != nil {
		return "", err
	}
	if len(missing) == 0 {
		return guid, nil
	}
	return filepath.Join(append([]string{guid}, missing...)...), nil
}

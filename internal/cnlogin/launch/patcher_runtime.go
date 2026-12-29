// SPDX-License-Identifier: GPL-3.0-or-later
package launch

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// ensurePatcherRuntimeDirs creates the writable Patcher directories under the
// verified game root before launch. Patcher paths are derived from the active
// layout and configuration; runtime directories are not required to exist
// during read-only preflight. Creation is idempotent and rejects symlinks or
// reparse points so a path cannot escape the game root.
func ensurePatcherRuntimeDirs(info Info) error {
	if !filepath.IsAbs(info.Root) || strings.ContainsRune(info.Root, 0) {
		return fmt.Errorf("%w: invalid game root", ErrPatcherRuntime)
	}
	if !info.Patcher.Complete() {
		return ErrPatcherConfig
	}
	root, err := os.OpenRoot(info.Root)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrPatcherRuntime, err)
	}
	defer root.Close()
	for _, dir := range []string{info.Patcher.UserData, info.Patcher.SDK, info.Patcher.Log} {
		rel, err := filepath.Rel(info.Root, dir)
		if err != nil || rel == "" || rel == "." || filepath.IsAbs(rel) || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return fmt.Errorf("%w: path outside game root", ErrPatcherRuntime)
		}
		if err := mkdirAllUnderRoot(root, filepath.ToSlash(rel)); err != nil {
			return fmt.Errorf("%w: %v", ErrPatcherRuntime, err)
		}
	}
	return nil
}

func mkdirAllUnderRoot(root *os.Root, rel string) error {
	if rel == "" || strings.HasPrefix(rel, "/") || strings.ContainsAny(rel, "\\:") {
		return errors.New("unsafe relative path")
	}
	current := ""
	for _, part := range strings.Split(rel, "/") {
		if part == "" || part == "." || part == ".." {
			return errors.New("unsafe relative path")
		}
		if current == "" {
			current = part
		} else {
			current += "/" + part
		}
		st, err := root.Lstat(current)
		if errors.Is(err, fs.ErrNotExist) {
			if err := root.Mkdir(current, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
				return err
			}
			st, err = root.Lstat(current)
		}
		if err != nil {
			return err
		}
		if isReparsePoint(st) || !st.IsDir() {
			return errors.New("path component is not a safe directory")
		}
	}
	return nil
}

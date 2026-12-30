// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package database

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"
)

// openNoSymlink walks every component below / with openat and O_NOFOLLOW so no
// symlink can redirect the database, lock or mirror path.
func openNoSymlink(path string, flags int, mode uint32) (int, error) {
	clean := filepath.Clean(path)
	if !filepath.IsAbs(clean) {
		return -1, fmt.Errorf("%w: %s is not absolute", ErrUnsafePath, path)
	}
	root, err := unix.Open("/", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return -1, &os.PathError{Op: "open", Path: "/", Err: err}
	}
	cur := root
	parts := strings.Split(strings.TrimPrefix(clean, "/"), "/")
	for i, part := range parts {
		if part == "" || part == "." {
			continue
		}
		final := i == len(parts)-1
		nextFlags := flags | unix.O_NOFOLLOW | unix.O_CLOEXEC | unix.O_NONBLOCK
		if !final {
			nextFlags = unix.O_RDONLY | unix.O_DIRECTORY | unix.O_NOFOLLOW | unix.O_CLOEXEC
		}
		next, err := unix.Openat(cur, part, nextFlags, mode)
		_ = unix.Close(cur)
		cur = -1
		if err != nil {
			if errors.Is(err, unix.ELOOP) || errors.Is(err, unix.ENOTDIR) {
				return -1, fmt.Errorf("%w: %s: %v", ErrUnsafePath, path, err)
			}
			return -1, &os.PathError{Op: "open", Path: path, Err: err}
		}
		cur = next
	}
	if cur < 0 {
		return -1, fmt.Errorf("%w: %s", ErrUnsafePath, path)
	}
	return cur, nil
}

func openDirFd(path string) (int, error) {
	fd, err := openNoSymlink(path, unix.O_RDONLY|unix.O_DIRECTORY, 0)
	if err != nil {
		return -1, err
	}
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil {
		_ = unix.Close(fd)
		return -1, err
	}
	if st.Mode&unix.S_IFMT != unix.S_IFDIR {
		_ = unix.Close(fd)
		return -1, fmt.Errorf("%w: %s is not a directory", ErrUnsafePath, path)
	}
	return fd, nil
}

// checkDataPath validates an absolute database path with no symlink component
// and rejects a final path that is not a plain regular file.
func checkDataPath(path string) (string, error) {
	if path == "" {
		return "", fmt.Errorf("%w: empty path", ErrUnsafePath)
	}
	clean := filepath.Clean(path)
	if !filepath.IsAbs(clean) || clean == "/" {
		return "", fmt.Errorf("%w: %s is not absolute", ErrUnsafePath, path)
	}
	for current := clean; ; current = filepath.Dir(current) {
		info, err := os.Lstat(current)
		switch {
		case err == nil:
			if current == clean {
				if !info.Mode().IsRegular() {
					return "", fmt.Errorf("%w: %s is not a regular file", ErrUnsafePath, clean)
				}
			} else if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
				return "", fmt.Errorf("%w: %s is not a plain directory", ErrUnsafePath, current)
			}
		case errors.Is(err, os.ErrNotExist):
		default:
			return "", err
		}
		parent := filepath.Dir(current)
		if parent == current {
			break
		}
	}
	return clean, nil
}

// ensureDataDir creates the missing components with owner-only permissions and
// re-applies 0700 to the target directory. Existing ancestors are never chmodded.
func ensureDataDir(dir string, writable bool) error {
	if dir == "" || dir == "." {
		return fmt.Errorf("%w: empty data directory", ErrUnsafePath)
	}
	clean := filepath.Clean(dir)
	if !filepath.IsAbs(clean) || clean == "/" {
		return fmt.Errorf("%w: %s is not absolute", ErrUnsafePath, dir)
	}
	parts := strings.Split(strings.TrimPrefix(clean, "/"), "/")
	cur, err := unix.Open("/", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return &os.PathError{Op: "open", Path: "/", Err: err}
	}
	defer func() {
		if cur >= 0 {
			_ = unix.Close(cur)
		}
	}()
	for i, part := range parts {
		if part == "" || part == "." {
			continue
		}
		final := i == len(parts)-1
		next, err := unix.Openat(cur, part, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		if errors.Is(err, unix.ENOENT) {
			if !writable {
				return &os.PathError{Op: "open", Path: clean, Err: err}
			}
			if mkErr := unix.Mkdirat(cur, part, 0o700); mkErr != nil && !errors.Is(mkErr, unix.EEXIST) {
				return &os.PathError{Op: "mkdir", Path: clean, Err: mkErr}
			}
			next, err = unix.Openat(cur, part, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		}
		if err != nil {
			if errors.Is(err, unix.ELOOP) || errors.Is(err, unix.ENOTDIR) {
				return fmt.Errorf("%w: %s is not a plain directory", ErrUnsafePath, dir)
			}
			return &os.PathError{Op: "open", Path: clean, Err: err}
		}
		_ = unix.Close(cur)
		cur = next
		if final && writable {
			if err := unix.Fchmod(cur, 0o700); err != nil {
				return &os.PathError{Op: "chmod", Path: clean, Err: err}
			}
		}
	}
	return nil
}

// precreateDatabase creates a missing database file with mode 0600 before
// SQLite opens it, so the first migration never leaves a world-readable file.
func precreateDatabase(path string) error {
	fd, err := openNoSymlink(path, unix.O_RDWR|unix.O_CREAT|unix.O_EXCL, 0o600)
	if errors.Is(err, os.ErrExist) || (err != nil && errors.Is(err, unix.EEXIST)) {
		return nil
	}
	if err != nil {
		return err
	}
	if chmodErr := unix.Fchmod(fd, 0o600); chmodErr != nil {
		_ = unix.Close(fd)
		return chmodErr
	}
	return unix.Close(fd)
}

func (db *DB) protectFiles() error {
	paths := []string{db.path, db.path + "-wal", db.path + "-shm", db.path + "-journal"}
	for _, path := range paths {
		if err := protectFile(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

// protectFile gives a regular single-link file mode 0600 without following
// symbolic links.
func protectFile(path string) error {
	fd, err := openNoSymlink(path, unix.O_RDONLY, 0)
	if err != nil {
		if errors.Is(err, ErrUnsafePath) {
			return err
		}
		return err
	}
	defer unix.Close(fd)
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil {
		return err
	}
	if st.Mode&unix.S_IFMT != unix.S_IFREG || st.Nlink != 1 {
		return fmt.Errorf("%w: %s is not a plain regular file", ErrUnsafePath, path)
	}
	if err := unix.Fchmod(fd, 0o600); err != nil {
		return &os.PathError{Op: "chmod", Path: path, Err: err}
	}
	return nil
}

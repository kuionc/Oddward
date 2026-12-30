// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package accounts

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
)

// openNoSymlink walks every component of an absolute path with openat and
// O_NOFOLLOW, so no ancestor or final component can redirect the open through a
// symbolic link. The returned descriptor is close-on-exec.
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

func openDirNoSymlink(path string) (int, error) {
	clean := filepath.Clean(path)
	if !filepath.IsAbs(clean) {
		return -1, fmt.Errorf("%w: %s is not absolute", ErrUnsafePath, path)
	}
	fd, err := openNoSymlink(clean, unix.O_RDONLY|unix.O_DIRECTORY, 0)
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

// privateMkdir creates path with owner-only permissions below a path with no
// symlink ancestors.
func privateMkdir(path string) error {
	clean := filepath.Clean(path)
	parent := filepath.Dir(clean)
	name := filepath.Base(clean)
	dirfd, err := openDirNoSymlink(parent)
	if err != nil {
		return err
	}
	defer unix.Close(dirfd)
	if err := unix.Mkdirat(dirfd, name, 0o700); err != nil {
		return &os.PathError{Op: "mkdir", Path: path, Err: err}
	}
	fd, err := unix.Openat(dirfd, name, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return &os.PathError{Op: "open", Path: path, Err: err}
	}
	defer unix.Close(fd)
	if err := unix.Fchmod(fd, 0o700); err != nil {
		return &os.PathError{Op: "chmod", Path: path, Err: err}
	}
	return nil
}

// protectDirectory restricts an existing directory to its owner.
func protectDirectory(path string) error {
	fd, err := openDirNoSymlink(path)
	if err != nil {
		return err
	}
	defer unix.Close(fd)
	if err := unix.Fchmod(fd, 0o700); err != nil {
		return &os.PathError{Op: "chmod", Path: path, Err: err}
	}
	return nil
}

// openRegular opens an existing regular single-link file without following any
// symbolic link. Anything that is not a plain regular file is reported as
// errNotRegular so callers count it as corrupt instead of following it.
func openRegular(path string) (*os.File, error) {
	fd, err := openNoSymlink(path, unix.O_RDONLY, 0)
	if err != nil {
		if errors.Is(err, ErrUnsafePath) {
			return nil, errNotRegular
		}
		return nil, err
	}
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil {
		_ = unix.Close(fd)
		return nil, err
	}
	if st.Mode&unix.S_IFMT != unix.S_IFREG {
		_ = unix.Close(fd)
		return nil, errNotRegular
	}
	if st.Nlink != 1 {
		_ = unix.Close(fd)
		return nil, fmt.Errorf("%w: %s has hard links", ErrUnsafePath, path)
	}
	return os.NewFile(uintptr(fd), path), nil
}

// createPrivate creates a new owner-only file without following symbols links.
func createPrivate(path string) (*os.File, error) {
	fd, err := openNoSymlink(path, unix.O_RDWR|unix.O_CREAT|unix.O_EXCL, 0o600)
	if err != nil {
		return nil, err
	}
	if err := unix.Fchmod(fd, 0o600); err != nil {
		_ = unix.Close(fd)
		return nil, &os.PathError{Op: "chmod", Path: path, Err: err}
	}
	return os.NewFile(uintptr(fd), path), nil
}

// removeRegular deletes a regular, non-reparse single-link file. expected, when
// not nil, must describe the same inode.
func removeRegular(path string, expected os.FileInfo) error {
	clean := filepath.Clean(path)
	parent := filepath.Dir(clean)
	name := filepath.Base(clean)
	dirfd, err := openDirNoSymlink(parent)
	if err != nil {
		return err
	}
	defer unix.Close(dirfd)
	var st unix.Stat_t
	if err := unix.Fstatat(dirfd, name, &st, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		return &os.PathError{Op: "remove", Path: path, Err: err}
	}
	if st.Mode&unix.S_IFMT != unix.S_IFREG || st.Nlink != 1 {
		return fmt.Errorf("%w: %s is not a plain regular file", ErrUnsafePath, path)
	}
	if expected != nil {
		want, ok := expected.Sys().(*syscall.Stat_t)
		if !ok || want.Dev != st.Dev || want.Ino != st.Ino {
			return fmt.Errorf("%w: %s changed", ErrUnsafePath, path)
		}
	}
	if err := unix.Unlinkat(dirfd, name, 0); err != nil {
		return &os.PathError{Op: "remove", Path: path, Err: err}
	}
	return nil
}

var _ = unix.O_NOFOLLOW

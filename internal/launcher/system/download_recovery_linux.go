// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package system

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/nerv-base/Oddward/internal/gameinstall"
	"golang.org/x/sys/unix"
)

type downloadMutation struct {
	file *os.File
}

// downloadMutationLockDir returns a stable per-user lock directory that does
// not depend on TMPDIR/TMP/TEMP. Runtime/state/home are all process-stable for
// a user session; if none are usable we fail closed instead of splitting locks.
func downloadMutationLockDir() (string, error) {
	var base string
	if runtime := strings.TrimSpace(os.Getenv("XDG_RUNTIME_DIR")); runtime != "" && filepath.IsAbs(runtime) {
		info, err := os.Lstat(runtime)
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return "", errDownloadMutation
		}
		base = runtime
	} else if state := strings.TrimSpace(os.Getenv("XDG_STATE_HOME")); state != "" && filepath.IsAbs(state) {
		base = state
	} else if home, err := os.UserHomeDir(); err == nil && filepath.IsAbs(home) {
		base = filepath.Join(home, ".local", "state")
	} else {
		return "", errDownloadMutation
	}
	dir := filepath.Join(filepath.Clean(base), "oddward", "locks")
	if err := ensureLockDirectory(dir); err != nil {
		return "", errDownloadMutation
	}
	return dir, nil
}

func ensureLockDirectory(dir string) error {
	clean := filepath.Clean(dir)
	if !filepath.IsAbs(clean) || clean == string(filepath.Separator) {
		return errDownloadMutation
	}
	parts := strings.Split(strings.TrimPrefix(clean, string(filepath.Separator)), string(filepath.Separator))
	current := string(filepath.Separator)
	for i, part := range parts {
		if part == "" || part == "." || part == ".." {
			return errDownloadMutation
		}
		current = filepath.Join(current, part)
		info, err := os.Lstat(current)
		switch {
		case errors.Is(err, os.ErrNotExist):
			if err := os.Mkdir(current, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
				return errDownloadMutation
			}
			info, err = os.Lstat(current)
			if err != nil {
				return errDownloadMutation
			}
		case err != nil:
			return errDownloadMutation
		}
		if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			return errDownloadMutation
		}
		if i == len(parts)-1 && info.Mode().Perm()&0o077 != 0 {
			if err := os.Chmod(current, 0o700); err != nil {
				return errDownloadMutation
			}
		}
	}
	return nil
}

// Keep an exclusive per-user lock alive until launch-start or transaction
// completion. Downloads use a separate work-root lease and can run meanwhile.
func acquireDownloadMutation(root string) (downloadMutation, error) {
	key, err := gameinstall.InstallKey(root)
	if err != nil {
		return downloadMutation{}, err
	}
	dir, err := downloadMutationLockDir()
	if err != nil {
		return downloadMutation{}, err
	}
	dirFD, err := unix.Open(dir, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
	if err != nil {
		return downloadMutation{}, errDownloadMutation
	}
	name := fmt.Sprintf("mutation-%d-%s.lock", os.Getuid(), key)
	fd, err := unix.Openat(dirFD, name, unix.O_CREAT|unix.O_RDWR|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0600)
	closeDirErr := unix.Close(dirFD)
	if err != nil {
		if closeDirErr != nil {
			return downloadMutation{}, errDownloadMutation
		}
		return downloadMutation{}, errDownloadMutation
	}
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil || st.Mode&unix.S_IFMT != unix.S_IFREG {
		_ = unix.Close(fd)
		return downloadMutation{}, errDownloadMutation
	}
	f := os.NewFile(uintptr(fd), filepath.Join(dir, name))
	if err := unix.Flock(fd, unix.LOCK_EX|unix.LOCK_NB); err != nil {
		_ = f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EAGAIN) {
			return downloadMutation{}, errDownloadMutation
		}
		return downloadMutation{}, errDownloadMutation
	}
	return downloadMutation{file: f}, nil
}

func (h *downloadMutation) Close() error {
	if h == nil || h.file == nil {
		return nil
	}
	f := h.file
	h.file = nil
	unlockErr := unix.Flock(int(f.Fd()), unix.LOCK_UN)
	closeErr := f.Close()
	if errors.Is(unlockErr, syscall.EBADF) {
		unlockErr = nil
	}
	return errors.Join(unlockErr, closeErr)
}

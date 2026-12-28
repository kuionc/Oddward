// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package system

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"

	"github.com/nerv-base/Oddward/internal/gameinstall"
	"golang.org/x/sys/unix"
)

type downloadMutation struct {
	file *os.File
}

// Keep an exclusive per-user lock alive until launch-start or transaction
// completion. Downloads use a separate work-root lease and can run meanwhile.
func acquireDownloadMutation(root string) (downloadMutation, error) {
	key, err := gameinstall.InstallKey(root)
	if err != nil {
		return downloadMutation{}, err
	}
	name := filepath.Join(os.TempDir(), fmt.Sprintf("oddward-mutation-%d-%s.lock", os.Getuid(), key))
	fd, err := unix.Open(name, unix.O_CREAT|unix.O_RDWR|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0600)
	if err != nil {
		return downloadMutation{}, errDownloadMutation
	}
	f := os.NewFile(uintptr(fd), name)
	if err := unix.Flock(fd, unix.LOCK_EX|unix.LOCK_NB); err != nil {
		f.Close()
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

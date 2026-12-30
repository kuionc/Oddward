// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package system

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
)

type downloadMutation struct {
	file *os.File
}

// acquireDownloadMutation locks the canonical installation root directory
// itself. The lock object is the install directory inode, so every process
// targeting the same installation (including through symlink aliases) shares
// one lock regardless of HOME, XDG_*, TMPDIR or the working directory.
// Keeps the installation locked until launch-start or transaction completion.
// Downloads use a separate work-root lease and can run meanwhile.
func acquireDownloadMutation(root string) (downloadMutation, error) {
	root = strings.TrimSpace(root)
	if root == "" || !filepath.IsAbs(root) || strings.ContainsAny(root, "\x00\r\n") {
		return downloadMutation{}, errDownloadMutation
	}
	resolved, err := filepath.EvalSymlinks(filepath.Clean(root))
	if err != nil {
		return downloadMutation{}, errDownloadMutation
	}
	fd, err := unix.Open(resolved, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
	if err != nil {
		return downloadMutation{}, errDownloadMutation
	}
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil || st.Mode&unix.S_IFMT != unix.S_IFDIR {
		_ = unix.Close(fd)
		return downloadMutation{}, errDownloadMutation
	}
	f := os.NewFile(uintptr(fd), resolved)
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

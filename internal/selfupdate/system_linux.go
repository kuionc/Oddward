// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package selfupdate

import (
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
)

func freeSpace(dir string) (uint64, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(dir, &st); err != nil {
		return 0, err
	}
	return uint64(st.Bavail) * uint64(st.Bsize), nil
}

// Restart starts the installation stub, which picks the newest ready version.
func (l Layout) Restart() error {
	stub := filepath.Join(l.Root, StubExe)
	if !regular(stub) {
		return os.ErrNotExist
	}
	cmd := exec.Command(stub)
	cmd.Dir = l.Root
	return cmd.Start()
}

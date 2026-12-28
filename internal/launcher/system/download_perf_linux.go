// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package system

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

func perfFileReadable(f *os.File) error {
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return ErrPerfProfile
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || st == nil || st.Nlink != 1 {
		return ErrPerfProfile
	}
	return nil
}

func replacePerfFile(root *os.Root, dir, stage, name string) error {
	if err := root.Rename(stage, name); err != nil {
		return err
	}
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}

// downloadPerfVolumeKey binds disk measurements to the filesystem device.
func downloadPerfVolumeKey(root string) (string, error) {
	if !filepath.IsAbs(root) || strings.ContainsAny(root, "\x00\r\n") {
		return "", ErrPerfProfile
	}
	st, err := statPathDevice(root)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(fmt.Sprintf("linux-dev:%d", st.Dev)))
	return hex.EncodeToString(sum[:]), nil
}

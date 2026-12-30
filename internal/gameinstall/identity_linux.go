// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package gameinstall

import (
	"os"
	"syscall"
	"time"
)

func verifyFileID(f *os.File) (string, error) {
	info, err := f.Stat()
	if err != nil {
		return "", err
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || st == nil {
		return "unknown", nil
	}
	return formatLinuxFileID(uint64(st.Dev), st.Ino), nil
}

func verifyFingerprint(f *os.File) (int64, time.Time, string, error) {
	st, err := f.Stat()
	if err != nil {
		return 0, time.Time{}, "", err
	}
	if !st.Mode().IsRegular() {
		return 0, time.Time{}, "", ErrInvalidState
	}
	id, err := verifyFileID(f)
	if err != nil {
		return 0, time.Time{}, "", err
	}
	return st.Size(), st.ModTime().UTC(), id, nil
}

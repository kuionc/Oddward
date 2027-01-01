// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package gameinstall

import (
	"os"
	"strconv"
	"syscall"
	"time"
)

// persistedFileIDMatch compares file identities stored across runs. Linux
// anonymous device numbers can change after a remount (notably on Btrfs), while
// the inode stays stable, so only the parsed inode is compared. Empty, unknown
// and malformed identities never match.
func persistedFileIDMatch(stored, current string) bool {
	_, storedIno, ok := parseLinuxFileID(stored)
	if !ok {
		return false
	}
	_, currentIno, ok := parseLinuxFileID(current)
	if !ok {
		return false
	}
	return storedIno == currentIno
}

func parseLinuxFileID(id string) (dev, ino uint64, ok bool) {
	if len(id) != 33 || id[16] != ':' {
		return 0, 0, false
	}
	dev, err := strconv.ParseUint(id[:16], 16, 64)
	if err != nil {
		return 0, 0, false
	}
	ino, err = strconv.ParseUint(id[17:], 16, 64)
	if err != nil || ino == 0 {
		return 0, 0, false
	}
	return dev, ino, true
}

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

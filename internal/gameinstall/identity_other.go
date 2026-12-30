// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !windows && !linux

package gameinstall

import (
	"os"
	"time"
)

func verifyFileID(f *os.File) (string, error) { return "unknown", nil }

func verifyFingerprint(f *os.File) (int64, time.Time, string, error) {
	st, err := f.Stat()
	if err != nil {
		return 0, time.Time{}, "", err
	}
	if !st.Mode().IsRegular() {
		return 0, time.Time{}, "", ErrInvalidState
	}
	return st.Size(), st.ModTime().UTC(), "unknown", nil
}

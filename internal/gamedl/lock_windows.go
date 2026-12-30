// SPDX-License-Identifier: GPL-3.0-or-later
//go:build windows

package gamedl

import (
	"errors"
	"os"
	"strings"

	"golang.org/x/sys/windows"
)

func sameLeasePath(a, b string) bool { return strings.EqualFold(a, b) }

func lockExclusive(f *os.File) error {
	var overlap windows.Overlapped
	err := windows.LockFileEx(windows.Handle(f.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, &overlap)
	if err != nil {
		if errors.Is(err, windows.ERROR_LOCK_VIOLATION) || errors.Is(err, windows.ERROR_SHARING_VIOLATION) {
			return failure(ErrLocked, "acquire lock", "lock", err)
		}
		return err
	}
	return nil
}

func unlockFile(f *os.File) error {
	var overlap windows.Overlapped
	return windows.UnlockFileEx(windows.Handle(f.Fd()), 0, 1, 0, &overlap)
}

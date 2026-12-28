// SPDX-License-Identifier: GPL-3.0-or-later
//go:build linux

package gamedl

import (
	"errors"
	"os"
	"syscall"
)

func sameLeasePath(a, b string) bool { return a == b }

func lockExclusive(f *os.File) error {
	err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	if err == nil {
		return nil
	}
	if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EAGAIN) {
		return failure(ErrLocked, "acquire lock", "lock", err)
	}
	return err
}

func unlockFile(f *os.File) error {
	return syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
}

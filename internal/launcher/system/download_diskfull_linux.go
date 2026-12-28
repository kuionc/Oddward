// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package system

import (
	"errors"
	"syscall"
)

func platformDiskFull(err error) bool {
	return errors.Is(err, syscall.ENOSPC) || errors.Is(err, syscall.EDQUOT)
}

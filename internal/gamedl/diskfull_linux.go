// SPDX-License-Identifier: GPL-3.0-or-later
//go:build linux

package gamedl

import (
	"errors"
	"syscall"
)

func isDiskFull(err error) bool {
	return errors.Is(err, syscall.ENOSPC) || errors.Is(err, syscall.EDQUOT)
}

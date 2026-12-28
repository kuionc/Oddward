// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package system

import (
	"errors"

	"golang.org/x/sys/windows"
)

func platformDiskFull(err error) bool {
	return errors.Is(err, windows.ERROR_DISK_FULL) || errors.Is(err, windows.ERROR_HANDLE_DISK_FULL)
}

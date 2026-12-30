// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package system

import (
	"fmt"

	"golang.org/x/sys/windows"
)

func cloudSystemInfo() string {
	return fmt.Sprintf("win=%d;arch=amd64", windows.RtlGetVersion().BuildNumber)
}

// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !windows && !linux

package system

import (
	"fmt"
	"runtime"
)

func cloudSystemInfo() string {
	return fmt.Sprintf("os=%s;arch=%s", runtime.GOOS, runtime.GOARCH)
}

// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package system

import (
	"fmt"
	"os"
	"runtime"
	"strings"
)

func cloudSystemInfo() string {
	release := "unknown"
	if data, err := os.ReadFile("/proc/sys/kernel/osrelease"); err == nil {
		if value := strings.TrimSpace(string(data)); value != "" {
			var safe strings.Builder
			for _, r := range value {
				if r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r == '.' || r == '-' || r == '_' {
					safe.WriteRune(r)
				}
			}
			if safe.Len() > 0 {
				release = safe.String()
			}
		}
	}
	return fmt.Sprintf("linux=%s;arch=%s", release, runtime.GOARCH)
}

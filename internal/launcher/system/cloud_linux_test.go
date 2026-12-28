// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package system

import (
	"strings"
	"testing"
)

func TestLinuxCloudSystemInfo(t *testing.T) {
	info := cloudSystemInfo()
	if !strings.HasPrefix(info, "linux=") || !strings.Contains(info, ";arch=") {
		t.Fatalf("linux cloud system info = %q", info)
	}
}

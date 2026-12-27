// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package session

import (
	"strings"
	"testing"
)

func TestLinuxNoticeDescribesMemoryOnlyAccounts(t *testing.T) {
	for _, section := range noticeSections() {
		if section.Title != "本地保存" {
			continue
		}
		if !strings.Contains(section.Body, "内存") || !strings.Contains(section.Body, "不写入磁盘") {
			t.Fatalf("Linux storage notice does not describe memory-only accounts: %q", section.Body)
		}
		if strings.Contains(section.Body, "DPAPI") || strings.Contains(section.Body, "Windows") {
			t.Fatalf("Linux storage notice still claims Windows DPAPI storage: %q", section.Body)
		}
		return
	}
	t.Fatal("login notice is missing the storage section")
}

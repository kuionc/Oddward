// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package session

import (
	"strings"
	"testing"
)

type kindAccounts struct {
	Accounts
	kind string
}

func (k kindAccounts) StorageKind() string { return k.kind }

func TestLinuxNoticeDescribesSelectedBackend(t *testing.T) {
	cases := []struct {
		kind string
		want []string
		deny []string
	}{
		{"secret-service", []string{"Secret Service", "AES-256-GCM", "本地数据库"}, []string{"内存", "Bitwarden", "DPAPI", "Windows"}},
		{"bitwarden", []string{"Bitwarden", "单个", "AES-256-GCM", "本地数据库"}, []string{"内存", "Secret Service", "DPAPI", "Windows"}},
		{"memory", []string{"内存", "不写入磁盘"}, []string{"Bitwarden", "Secret Service", "DPAPI", "Windows"}},
		{"", []string{"内存", "不写入磁盘"}, []string{"Bitwarden", "Secret Service", "DPAPI", "Windows"}},
	}
	for _, tc := range cases {
		t.Run(tc.kind, func(t *testing.T) {
			found := false
			for _, section := range noticeSectionsFor(kindAccounts{kind: tc.kind}) {
				if section.Title != "本地保存" {
					continue
				}
				found = true
				for _, want := range tc.want {
					if !strings.Contains(section.Body, want) {
						t.Fatalf("storage notice for %q missing %q: %q", tc.kind, want, section.Body)
					}
				}
				for _, deny := range tc.deny {
					if strings.Contains(section.Body, deny) {
						t.Fatalf("storage notice for %q mentions %q: %q", tc.kind, deny, section.Body)
					}
				}
			}
			if !found {
				t.Fatal("login notice is missing the storage section")
			}
		})
	}
}

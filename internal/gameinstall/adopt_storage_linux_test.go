//go:build linux

// SPDX-License-Identifier: GPL-3.0-or-later

package gameinstall

import "testing"

func TestInstallKeyIsCaseSensitiveOnLinux(t *testing.T) {
	a, err := InstallKey("/Games/NTE")
	if err != nil {
		t.Fatal(err)
	}
	b, err := InstallKey("/Games/nte")
	if err != nil {
		t.Fatal(err)
	}
	if a == b {
		t.Fatalf("case-distinct Linux installs shared key %q", a)
	}
	for _, alias := range []string{"/Games/NTE/.", "/Games/NTE/"} {
		got, err := InstallKey(alias)
		if err != nil || got != a {
			t.Fatalf("alias %q key = %q, %v; want %q", alias, got, err, a)
		}
	}
}

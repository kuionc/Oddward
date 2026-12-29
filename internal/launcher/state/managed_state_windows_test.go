//go:build windows

// SPDX-License-Identifier: GPL-3.0-or-later

package state

func managedRootTestAliases(base string) []struct {
	name, path string
	same       bool
} {
	return []struct {
		name, path string
		same       bool
	}{
		{"same-root", base, true},
		{"case-and-clean-alias", `c:\FIXTURE\nte\.`, true},
		{"different-root", `C:\fixture\other`, false},
	}
}

func managedRootTestSample() string { return `C:\fixture\nte` }

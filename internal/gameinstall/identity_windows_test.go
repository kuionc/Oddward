// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package gameinstall

import "testing"

func TestPersistedFileIDMatchWindowsExact(t *testing.T) {
	id := formatFileID(0x12345678, 0x9abcdef0, 0x13579bdf)
	for _, tc := range []struct {
		name            string
		stored, current string
		want            bool
	}{
		{"identical", id, id, true},
		{"volume differs", id, formatFileID(0x12345679, 0x9abcdef0, 0x13579bdf), false},
		{"high differs", id, formatFileID(0x12345678, 0x9abcdef1, 0x13579bdf), false},
		{"low differs", id, formatFileID(0x12345678, 0x9abcdef0, 0x13579bde), false},
		{"empty", "", id, false},
		{"unknown both", "unknown", "unknown", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := persistedFileIDMatch(tc.stored, tc.current); got != tc.want {
				t.Fatalf("persistedFileIDMatch(%q, %q) = %v, want %v", tc.stored, tc.current, got, tc.want)
			}
		})
	}
}

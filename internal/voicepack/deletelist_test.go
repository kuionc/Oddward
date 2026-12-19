// SPDX-License-Identifier: GPL-3.0-or-later

package voicepack

import (
	"errors"
	"strings"
	"testing"
)

func TestParseDeleteListNormalizesAndValidates(t *testing.T) {
	got, err := ParseDeleteList([]byte("\ufeff/TagPatchPaks/pakchunk102-Windows.pak\r\nHT/Content/TagPatchPaks/pakchunk103-Windows.sig\n\n"))
	if err != nil {
		t.Fatalf("ParseDeleteList: %v", err)
	}
	if !got[strings.ToUpper(ContentPrefix+"TagPatchPaks/pakchunk102-Windows.pak")] {
		t.Fatalf("missing pakchunk102 in %v", got)
	}
	if !got[strings.ToUpper(ContentPrefix+"TagPatchPaks/pakchunk103-Windows.sig")] {
		t.Fatalf("missing pakchunk103 in %v", got)
	}
	empty, err := ParseDeleteList([]byte("   \r\n"))
	if err != nil || len(empty) != 0 {
		t.Fatalf("empty delete list = %v, %v", empty, err)
	}
	if _, err := ParseDeleteList([]byte("../outside.pak\n")); !errors.Is(err, ErrDeleteListUnreadable) {
		t.Fatalf("traversal delete list err = %v, want %v", err, ErrDeleteListUnreadable)
	}
	if _, err := ParseDeleteList([]byte("a\x00b")); !errors.Is(err, ErrDeleteListUnreadable) {
		t.Fatalf("nul delete list err = %v, want %v", err, ErrDeleteListUnreadable)
	}
}

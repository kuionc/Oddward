// SPDX-License-Identifier: GPL-3.0-or-later

package voicepack

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

func TestGameUserSettingsExactRoundTripAndSwitch(t *testing.T) {
	plain := syntheticSettingsPlain()
	orig := encodeSyntheticSettings(plain, "\r\n", false)
	doc, err := ParseGameUserSettings(orig)
	if err != nil {
		t.Fatalf("ParseGameUserSettings: %v", err)
	}
	if doc.CurrentCulture != "zh" || doc.CurrentLanguage != LangZH {
		t.Fatalf("current = %q (%v), want zh", doc.CurrentCulture, doc.CurrentLanguage)
	}
	if doc.TextLanguage != "zh-CN" {
		t.Fatalf("text language = %q, want zh-CN", doc.TextLanguage)
	}
	// 切换回原值时字节必须完全一致。
	same, err := doc.WithAudioCulture(LangZH)
	if err != nil {
		t.Fatalf("WithAudioCulture same: %v", err)
	}
	if !bytes.Equal(same, orig) {
		t.Fatalf("same-language round trip changed bytes")
	}
	// 切换到日语：保留 CRLF、无末尾换行、只改动 AudioCulture 行密文，其余行 Base64 完全不变。
	updated, err := doc.WithAudioCulture(LangJA)
	if err != nil {
		t.Fatalf("WithAudioCulture ja: %v", err)
	}
	if bytes.HasSuffix(updated, []byte("\n")) {
		t.Fatal("unexpected trailing newline added")
	}
	origLines := strings.Split(string(orig), "\r\n")
	newLines := strings.Split(string(updated), "\r\n")
	if len(origLines) != len(newLines) {
		t.Fatalf("line count changed: %d -> %d", len(origLines), len(newLines))
	}
	changed := 0
	for i := range origLines {
		if origLines[i] != newLines[i] {
			changed++
		}
	}
	if changed != 1 {
		t.Fatalf("changed encrypted lines = %d, want 1", changed)
	}
	reparsed, err := ParseGameUserSettings(updated)
	if err != nil {
		t.Fatalf("reparse updated: %v", err)
	}
	if reparsed.CurrentCulture != "ja" || reparsed.CurrentLanguage != LangJA {
		t.Fatalf("updated culture = %q (%v)", reparsed.CurrentCulture, reparsed.CurrentLanguage)
	}
	if reparsed.TextLanguage != "zh-CN" {
		t.Fatalf("Language= was modified to %q", reparsed.TextLanguage)
	}
}

func TestGameUserSettingsPreservesTrailingNewlineAndLF(t *testing.T) {
	orig := encodeSyntheticSettings(syntheticSettingsPlain(), "\n", true)
	doc, err := ParseGameUserSettings(orig)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	updated, err := doc.WithAudioCulture(LangKO)
	if err != nil {
		t.Fatalf("switch: %v", err)
	}
	if !bytes.HasSuffix(updated, []byte("\n")) || bytes.Contains(updated, []byte("\r")) {
		t.Fatal("line ending style or trailing newline not preserved")
	}
	reparsed, err := ParseGameUserSettings(updated)
	if err != nil {
		t.Fatalf("reparse: %v", err)
	}
	if reparsed.CurrentLanguage != LangKO {
		t.Fatalf("got %v, want ko", reparsed.CurrentLanguage)
	}
}

func TestGameUserSettingsRejectsMalformed(t *testing.T) {
	wrongKeyLine, _ := encryptLineECB("abcdef0123456789abcdef0123456789", "AudioCulture=zh")
	missingSection := encodeSyntheticSettings([]string{
		"[Other]",
		"AudioCulture=zh",
	}, "\r\n", false)
	missingCulture := encodeSyntheticSettings([]string{
		"[/Script/HTGame.HTGameUserSettings]",
		"ResolutionSizeX=1920",
	}, "\r\n", false)
	duplicateCulture := encodeSyntheticSettings([]string{
		"[/Script/HTGame.HTGameUserSettings]",
		"AudioCulture=zh",
		"AudioCulture=en",
	}, "\r\n", false)
	blankLine := encodeSyntheticSettings([]string{
		"[/Script/HTGame.HTGameUserSettings]",
		"",
		"AudioCulture=zh",
	}, "\r\n", false)
	if _, err := ParseGameUserSettings(blankLine); err != nil {
		t.Fatalf("valid encrypted empty INI line should parse, got %v", err)
	}

	cases := []struct {
		name string
		data []byte
		want error
	}{
		{"empty", nil, ErrSettingsFormat},
		{"wrong_key", []byte(wrongKeyLine), ErrSettingsFormat},
		{"missing_section", missingSection, ErrSettingsSectionMissing},
		{"missing_culture", missingCulture, ErrAudioCultureMissing},
		{"duplicate_culture", duplicateCulture, ErrAudioCultureDuplicate},
		{"raw_blank_line", []byte("\r\n"), ErrSettingsFormat},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ParseGameUserSettings(tc.data); !errors.Is(err, tc.want) {
				t.Fatalf("ParseGameUserSettings(%s) err = %v, want %v", tc.name, err, tc.want)
			}
		})
	}
}

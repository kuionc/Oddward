// SPDX-License-Identifier: GPL-3.0-or-later

package voicepack

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"testing"
)

func TestParseResConfigValidDynamicCollection(t *testing.T) {
	data, err := encodeSyntheticCatalog(syntheticRawCatalog())
	if err != nil {
		t.Fatalf("encode catalog: %v", err)
	}
	cat, err := ParseResConfig(data)
	if err != nil {
		t.Fatalf("ParseResConfig: %v", err)
	}
	if cat.Digest == "" {
		t.Fatal("expected non-empty catalog digest")
	}
	wantCounts := map[Language]int{
		LangZH: 3, // zh_base 2 个 + zh_1.1 1 个
		LangJA: 2,
		LangEN: 2,
		LangKO: 2,
	}
	for lang, want := range wantCounts {
		lc, ok := cat.Languages[lang]
		if !ok {
			t.Fatalf("missing language %s", lang.Code())
		}
		got := len(lc.AllFiles())
		if got != want {
			t.Fatalf("language %s file count = %d, want %d", lang.Code(), got, want)
		}
		hasBase := false
		for _, r := range lc.Resources {
			if r.IsBase {
				hasBase = true
			}
			for _, f := range r.Files {
				if f == "" || f[:len(ContentPrefix+"TagPatchPaks/")] != ContentPrefix+"TagPatchPaks/" {
					t.Fatalf("unexpected voice path %q", f)
				}
			}
		}
		if !hasBase {
			t.Fatalf("language %s missing base resource", lang.Code())
		}
	}
}

func TestParseResConfigRejectsBadInputs(t *testing.T) {
	validJSON, _ := json.Marshal(syntheticRawCatalog())
	wrongKey, _ := encryptLineECB("0123456789abcdef0123456789abcdef", string(validJSON))
	noSplit, _ := encryptRawECB(resConfigKey, validJSON)
	validEnc, _ := EncodeResConfig(validJSON)
	truncated := validEnc[:len(validEnc)-4]
	withNewline := append(append([]byte{}, validEnc...), '\n')
	oversized := bytes.Repeat([]byte("A"), maxResConfigBytes+1)

	makeMutated := func(fn func(raw map[string]any)) []byte {
		raw := syntheticRawCatalog()
		fn(raw)
		b, err := encodeSyntheticCatalog(raw)
		if err != nil {
			t.Fatalf("encode mutated: %v", err)
		}
		return b
	}

	dupPath := makeMutated(func(raw map[string]any) {
		items := raw["resources"].([]any)
		jp := items[2].(map[string]any)
		jp["files"].(map[string]any)["Windows"] = []string{"TagPatchPaks/pakchunk101-Windows.pak"}
	})
	traversal := makeMutated(func(raw map[string]any) {
		items := raw["resources"].([]any)
		jp := items[2].(map[string]any)
		jp["files"].(map[string]any)["Windows"] = []string{"TagPatchPaks/../Paks/evil.pak"}
	})
	backslashEscape := makeMutated(func(raw map[string]any) {
		items := raw["resources"].([]any)
		jp := items[2].(map[string]any)
		jp["files"].(map[string]any)["Windows"] = []string{`TagPatchPaks\..\evil.pak`}
	})
	wrongDir := makeMutated(func(raw map[string]any) {
		items := raw["resources"].([]any)
		jp := items[2].(map[string]any)
		jp["files"].(map[string]any)["Windows"] = []string{"Paks/pakchunk102-Windows.pak"}
	})
	unknownPlatform := makeMutated(func(raw map[string]any) {
		items := raw["resources"].([]any)
		jp := items[2].(map[string]any)
		jp["files"].(map[string]any)["Linux"] = []string{"TagPatchPaks/pakchunk102-Linux.pak"}
	})
	missingWindows := makeMutated(func(raw map[string]any) {
		items := raw["resources"].([]any)
		jp := items[2].(map[string]any)
		delete(jp["files"].(map[string]any), "Windows")
	})
	missingBase := makeMutated(func(raw map[string]any) {
		items := raw["resources"].([]any)
		ko := items[4].(map[string]any)
		ko["name"] = "kr_1.1"
	})

	cases := []struct {
		name string
		data []byte
		want error
	}{
		{"empty", nil, ErrCatalogMalformed},
		{"wrong_key", []byte(wrongKey), ErrCatalogMalformed},
		{"missing_split_marker", []byte(noSplit), ErrCatalogMalformed},
		{"truncated", truncated, ErrCatalogMalformed},
		{"trailing_newline", withNewline, ErrCatalogMalformed},
		{"oversized", oversized, ErrCatalogMalformed},
		{"invalid_base64", []byte("!!!not-base64!!!"), ErrCatalogMalformed},
		{"duplicate_path", dupPath, ErrPathUnsafe},
		{"traversal", traversal, ErrPathUnsafe},
		{"backslash_escape", backslashEscape, ErrPathUnsafe},
		{"outside_tagpatchpaks", wrongDir, ErrPathUnsafe},
		{"unknown_platform", unknownPlatform, ErrCatalogMalformed},
		{"missing_windows", missingWindows, ErrCatalogMalformed},
		{"missing_base", missingBase, ErrCatalogMalformed},
		{"bad_pkcs7", []byte(base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{1}, 16))), ErrCatalogMalformed},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ParseResConfig(tc.data)
			if !errors.Is(err, tc.want) {
				t.Fatalf("ParseResConfig(%s) error = %v, want %v", tc.name, err, tc.want)
			}
		})
	}
}

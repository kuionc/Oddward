// SPDX-License-Identifier: GPL-3.0-or-later

package voicepack

import (
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/nerv-base/Oddward/internal/gameres"
)

func testMD5(data string) string {
	sum := md5.Sum([]byte(data))
	return hex.EncodeToString(sum[:])
}

func syntheticRawCatalog() map[string]any {
	makeEntry := func(id, name string, paths ...string) map[string]any {
		return map[string]any{
			"id":   id,
			"name": name,
			"files": map[string]any{
				"Windows":     paths,
				"Android":     []string{"TagPatchPaks/android_ignored.pak"},
				"iOS":         []string{"TagPatchPaks/ios_ignored.pak"},
				"Mac":         []string{"TagPatchPaks/mac_ignored.pak"},
				"OpenHarmony": []string{"TagPatchPaks/oh_ignored.pak"},
			},
		}
	}
	return map[string]any{
		"resources": []any{
			makeEntry("SoundPermanent_101", "zh_base", "TagPatchPaks/pakchunk101-Windows.pak", "TagPatchPaks/pakchunk101-Windows.sig"),
			makeEntry("SoundActivity_101_11", "zh_1.1", "TagPatchPaks/pakchunk101_1-Windows.pak"),
			makeEntry("SoundPermanent_102", "jp_base", "TagPatchPaks/pakchunk102-Windows.pak", "TagPatchPaks/pakchunk102-Windows.sig"),
			makeEntry("SoundPermanent_103", "en_base", "TagPatchPaks/pakchunk103-Windows.pak", "TagPatchPaks/pakchunk103-Windows.sig"),
			makeEntry("SoundPermanent_104", "kr_base", "TagPatchPaks/pakchunk104-Windows.pak", "TagPatchPaks/pakchunk104-Windows.sig"),
			makeEntry("Scene_001", "scene_main", "Paks/scene001-Windows.pak"),
		},
	}
}

func encodeSyntheticCatalog(v any) ([]byte, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	return EncodeResConfig(raw)
}

func syntheticManifestFromCatalog(cat Catalog) gameres.ResList {
	var files []gameres.File
	var packages []gameres.Package
	for _, lang := range AllLanguages() {
		lc := cat.Languages[lang]
		var pakBuf strings.Builder
		var entries []gameres.Entry
		pakMeta := make([]struct {
			path   string
			offset int64
			size   int64
			md5    string
		}, 0)
		for _, r := range lc.Resources {
			for _, p := range r.Files {
				payload := "payload:" + p
				digest := testMD5(payload)
				size := int64(len(payload))
				// 模拟真实 1.6.8 ManageResTag：.pak 为顶层 Res，其余文件（如 .sig/.ucas/.utoc）放入 Package/Entry。
				if strings.HasSuffix(strings.ToLower(p), ".pak") {
					files = append(files, gameres.File{
						Path: p,
						MD5:  digest,
						Size: size,
					})
					continue
				}
				pakBuf.WriteString("pad:")
				offset := int64(pakBuf.Len())
				pakBuf.WriteString(payload)
				pakMeta = append(pakMeta, struct {
					path   string
					offset int64
					size   int64
					md5    string
				}{path: p, offset: offset, size: size, md5: digest})
			}
		}
		if len(pakMeta) > 0 {
			pakBuf.WriteString(":tail")
			pakData := pakBuf.String()
			pakObj := gameres.Object{MD5: testMD5(pakData), Size: int64(len(pakData))}
			for _, em := range pakMeta {
				entries = append(entries, gameres.Entry{
					Path:   em.path,
					Pak:    pakObj,
					Offset: em.offset,
					Size:   em.size,
					MD5:    em.md5,
				})
			}
			packages = append(packages, gameres.Package{Pak: pakObj, Entries: entries})
		}
	}
	return gameres.ResList{
		Version: "1.6.8",
		Tag:     "baseTag",
		Files: []gameres.File{
			{Path: "Client/WindowsNoEditor/HT/Content/Paks/base.pak", MD5: testMD5("base"), Size: 4},
		},
		Tags: []gameres.TagGroup{
			{
				Version: "1.6.8",
				Tag:     "ManageResTag",
				Files: append(files, gameres.File{
					Path: "Client/WindowsNoEditor/HT/Content/Paks/scene.pak",
					MD5:  testMD5("scene"),
					Size: 5,
				}),
				Packages: packages,
			},
		},
	}
}

func syntheticSettingsPlain() []string {
	return []string{
		"[Internationalization]",
		"Language=zh-CN",
		"[/Script/HTGame.HTGameUserSettings]",
		"ResolutionSizeX=1920",
		"AudioCulture=zh",
		"bUseVSync=True",
		"[ScalabilityGroups]",
		"sg.ViewDistanceQuality=3",
	}
}

func encodeSyntheticSettings(lines []string, sep string, trailing bool) []byte {
	enc := make([]string, len(lines))
	for i, l := range lines {
		b, err := encryptLineECB(gameSettingsKey, l)
		if err != nil {
			panic(fmt.Sprintf("encrypt line %d: %v", i, err))
		}
		enc[i] = b
	}
	out := strings.Join(enc, sep)
	if trailing {
		out += sep
	}
	return []byte(out)
}

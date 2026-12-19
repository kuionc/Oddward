// SPDX-License-Identifier: GPL-3.0-or-later

package voicepack

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/nerv-base/Oddward/internal/gameres"
)

const (
	// ResConfigRelPath 为官方资源目录文件相对游戏根目录的路径。
	ResConfigRelPath = "Client/WindowsNoEditor/HT/Content/PatchPaks/resconfig.data"
	// DeleteListRelPath 为游戏维护的已删除 ManageResTag 资源路径列表。
	DeleteListRelPath = "Client/WindowsNoEditor/HT/Content/PatchPaks/managerestagdelete.data"
	// ContentPrefix 为客户端内容根目录前缀。
	ContentPrefix = "Client/WindowsNoEditor/HT/Content/"

	maxResConfigBytes      = 4 << 20
	maxResConfigPlainBytes = 8 << 20
	maxResConfigEntries    = 512
	maxResConfigFiles      = 4096
)

var allowedCatalogPlatforms = map[string]bool{
	"Windows":     true,
	"Android":     true,
	"iOS":         true,
	"Mac":         true,
	"OpenHarmony": true,
}

// ResourceEntry 描述目录中单个语音资源组（例如 SoundPermanent_101 / zh_base）。
type ResourceEntry struct {
	ID     string
	Name   string
	IsBase bool
	Files  []string // 统一为 Client/WindowsNoEditor/HT/Content/TagPatchPaks/...
}

// LanguageCatalog 保存某一种语言动态收集到的全部语音资源组。
type LanguageCatalog struct {
	Language  Language
	Resources []ResourceEntry
}

// AllFiles 按资源组顺序返回该语言全部文件路径。
func (lc LanguageCatalog) AllFiles() []string {
	var out []string
	for _, r := range lc.Resources {
		out = append(out, r.Files...)
	}
	return out
}

// Catalog 表示解密并校验后的 resconfig.data 语音目录。
type Catalog struct {
	Digest    string
	Languages map[Language]LanguageCatalog
}

type rawCatalog struct {
	Resources []rawCatalogResource `json:"resources"`
}

type rawCatalogResource struct {
	ID    string              `json:"id"`
	Name  string              `json:"name"`
	Files map[string][]string `json:"files"`
}

// ParseResConfig 解密并严格校验 resconfig.data，只动态收集四套语音资源的 Windows 文件。
func ParseResConfig(data []byte) (Catalog, error) {
	if len(data) == 0 || len(data) > maxResConfigBytes {
		return Catalog{}, ErrCatalogMalformed
	}
	plain, err := decryptLineECB(resConfigKey, data)
	if err != nil || len(plain) == 0 || len(plain) > maxResConfigPlainBytes {
		return Catalog{}, ErrCatalogMalformed
	}
	var raw rawCatalog
	if err := json.Unmarshal(plain, &raw); err != nil {
		return Catalog{}, ErrCatalogMalformed
	}
	if len(raw.Resources) == 0 || len(raw.Resources) > maxResConfigEntries {
		return Catalog{}, ErrCatalogMalformed
	}

	sum := sha256.Sum256(data)
	cat := Catalog{
		Digest:    hex.EncodeToString(sum[:]),
		Languages: make(map[Language]LanguageCatalog, 4),
	}
	for _, lang := range AllLanguages() {
		cat.Languages[lang] = LanguageCatalog{Language: lang}
	}

	seenPaths := make(map[string]bool)
	totalFiles := 0
	for _, item := range raw.Resources {
		if !strings.HasPrefix(item.ID, "Sound") {
			continue
		}
		lang, ok := languageByResourceName(item.Name)
		if !ok {
			continue
		}
		if len(item.Files) == 0 {
			return Catalog{}, fmt.Errorf("%w: 资源 %s 缺少平台列表", ErrCatalogMalformed, item.ID)
		}
		for plat := range item.Files {
			if !allowedCatalogPlatforms[plat] {
				return Catalog{}, fmt.Errorf("%w: 未知平台 %q", ErrCatalogMalformed, plat)
			}
		}
		winFiles, hasWin := item.Files["Windows"]
		if !hasWin || len(winFiles) == 0 {
			return Catalog{}, fmt.Errorf("%w: 资源 %s 缺少 Windows 文件", ErrCatalogMalformed, item.ID)
		}
		entry := ResourceEntry{
			ID:     item.ID,
			Name:   item.Name,
			IsBase: item.Name == lang.BaseResourceName(),
			Files:  make([]string, 0, len(winFiles)),
		}
		for _, rawPath := range winFiles {
			totalFiles++
			if totalFiles > maxResConfigFiles {
				return Catalog{}, ErrCatalogMalformed
			}
			full, err := NormalizeVoicePath(rawPath)
			if err != nil {
				return Catalog{}, err
			}
			key := strings.ToUpper(full)
			if seenPaths[key] {
				return Catalog{}, fmt.Errorf("%w: 重复语音路径 %q", ErrPathUnsafe, full)
			}
			seenPaths[key] = true
			entry.Files = append(entry.Files, full)
		}
		lc := cat.Languages[lang]
		lc.Resources = append(lc.Resources, entry)
		cat.Languages[lang] = lc
	}

	for _, lang := range AllLanguages() {
		lc := cat.Languages[lang]
		hasBase := false
		for _, r := range lc.Resources {
			if r.IsBase {
				hasBase = true
				break
			}
		}
		if !hasBase {
			return Catalog{}, fmt.Errorf("%w: 语言 %s 缺少 base 资源", ErrCatalogMalformed, lang.Code())
		}
	}
	return cat, nil
}

// NormalizeVoicePath 严格校验目录中的 Windows 语音相对路径，只允许 TagPatchPaks/...，
// 拒绝绝对路径、反斜杠、穿越、保留设备名与非法字符，并补全为统一客户端路径。
func NormalizeVoicePath(raw string) (string, error) {
	if raw == "" || strings.ContainsAny(raw, "\\\x00\r\n") {
		return "", ErrPathUnsafe
	}
	if strings.HasPrefix(raw, "/") {
		return "", ErrPathUnsafe
	}
	if !strings.HasPrefix(strings.ToUpper(raw), "TAGPATCHPAKS/") {
		return "", ErrPathUnsafe
	}
	rest := raw[len("TAGPATCHPAKS/"):]
	if rest == "" {
		return "", ErrPathUnsafe
	}
	for part := range strings.SplitSeq(rest, "/") {
		if part == "" || part == "." || part == ".." {
			return "", ErrPathUnsafe
		}
	}
	norm, err := gameres.NormalizePath(ContentPrefix + raw)
	if err != nil {
		return "", ErrPathUnsafe
	}
	if !strings.HasPrefix(strings.ToUpper(norm), strings.ToUpper(ContentPrefix+"TagPatchPaks/")) {
		return "", ErrPathUnsafe
	}
	return norm, nil
}

// SPDX-License-Identifier: GPL-3.0-or-later

package voicepack

import "strings"

// Language 表示支持的四套国服语音语言。
type Language uint8

const (
	// LangUnknown 表示未知或未识别的语言。
	LangUnknown Language = iota
	// LangZH 表示中文语音。
	LangZH
	// LangJA 表示日语语音。
	LangJA
	// LangEN 表示英语语音。
	LangEN
	// LangKO 表示韩语语音。
	LangKO
)

type languageSpec struct {
	lang     Language
	code     string // 写入 AudioCulture 的标准代码
	name     string // 界面显示名
	prefix   string // resconfig.data 中的资源名前缀
	baseName string // 该语言必须包含的 base 资源名
}

// languageTable 是语言代码与 resconfig.data 资源前缀的单一映射表。
// 如真机验证发现 ja/ko 挂载与预期不一致，应优先核查此表。
var languageTable = [...]languageSpec{
	{lang: LangZH, code: "zh", name: "中文", prefix: "zh_", baseName: "zh_base"},
	{lang: LangJA, code: "ja", name: "日语", prefix: "jp_", baseName: "jp_base"},
	{lang: LangEN, code: "en", name: "英语", prefix: "en_", baseName: "en_base"},
	{lang: LangKO, code: "ko", name: "韩语", prefix: "kr_", baseName: "kr_base"},
}

// AllLanguages 按固定展示顺序返回四套支持的语音语言。
func AllLanguages() [4]Language {
	return [4]Language{LangZH, LangJA, LangEN, LangKO}
}

func (l Language) spec() (languageSpec, bool) {
	for _, s := range languageTable {
		if s.lang == l {
			return s, true
		}
	}
	return languageSpec{}, false
}

// Valid 报告语言是否为支持的四套之一。
func (l Language) Valid() bool {
	_, ok := l.spec()
	return ok
}

// Code 返回写入 GameUserSettings.ini AudioCulture 的标准语言代码。
func (l Language) Code() string {
	if s, ok := l.spec(); ok {
		return s.code
	}
	return ""
}

// Name 返回界面展示用的中文语言名称。
func (l Language) Name() string {
	if s, ok := l.spec(); ok {
		return s.name
	}
	return ""
}

// ResourcePrefix 返回该语言在 resconfig.data 中的资源名前缀。
func (l Language) ResourcePrefix() string {
	if s, ok := l.spec(); ok {
		return s.prefix
	}
	return ""
}

// BaseResourceName 返回该语言必须存在的 base 资源名。
func (l Language) BaseResourceName() string {
	if s, ok := l.spec(); ok {
		return s.baseName
	}
	return ""
}

// ParseLanguage 按标准代码解析语言（仅接受 zh/ja/en/ko）。
func ParseLanguage(raw string) (Language, bool) {
	norm := strings.ToLower(strings.TrimSpace(raw))
	for _, s := range languageTable {
		if s.code == norm {
			return s.lang, true
		}
	}
	return LangUnknown, false
}

// NormalizeAudioCulture 只读归一化客户端 AudioCulture 字符串（如 zh-CN / ja_JP）。
// 写入时始终使用 Language.Code()。
func NormalizeAudioCulture(raw string) Language {
	norm := strings.ToLower(strings.TrimSpace(raw))
	if norm == "" {
		return LangUnknown
	}
	for _, s := range languageTable {
		if norm == s.code || strings.HasPrefix(norm, s.code+"-") || strings.HasPrefix(norm, s.code+"_") {
			return s.lang
		}
	}
	return LangUnknown
}

func languageByResourceName(name string) (Language, bool) {
	for _, s := range languageTable {
		if strings.HasPrefix(name, s.prefix) {
			return s.lang, true
		}
	}
	return LangUnknown, false
}

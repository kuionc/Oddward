// SPDX-License-Identifier: GPL-3.0-or-later

package voicepack

import (
	"bytes"
	"strings"
	"unicode/utf8"
)

const (
	targetSettingsSection = "[/Script/HTGame.HTGameUserSettings]"
	maxSettingsBytes      = 4 << 20
	maxSettingsLines      = 16384
)

type settingsLine struct {
	rawB64 string
	plain  string
	sep    string // 该行后面的原始分隔符（\r\n、\n 或空）
}

// SettingsDoc 保存解密后的 GameUserSettings.ini，支持只重加密 AudioCulture 行并保持其余行不变。
type SettingsDoc struct {
	lines           []settingsLine
	cultureLineIdx  int
	cultureKeyPart  string // "=" 及之前原文，保留空白格式
	CurrentCulture  string
	CurrentLanguage Language
	TextLanguage    string // 只读提取，绝不修改
}

// ParseGameUserSettings 解密并严格校验整份 GameUserSettings.ini。
func ParseGameUserSettings(data []byte) (*SettingsDoc, error) {
	if len(data) == 0 || len(data) > maxSettingsBytes || !utf8.Valid(data) {
		return nil, ErrSettingsFormat
	}
	lines, err := splitPreservingSeparators(data)
	if err != nil || len(lines) == 0 || len(lines) > maxSettingsLines {
		return nil, ErrSettingsFormat
	}
	doc := &SettingsDoc{
		lines:          make([]settingsLine, len(lines)),
		cultureLineIdx: -1,
	}
	inTarget := false
	seenSection := false
	cultureCount := 0
	for i, l := range lines {
		plain, derr := decryptLineECB(gameSettingsKey, []byte(l.text))
		if derr != nil {
			return nil, ErrSettingsFormat
		}
		text := string(plain)
		doc.lines[i] = settingsLine{
			rawB64: l.text,
			plain:  text,
			sep:    l.sep,
		}
		trimmed := strings.TrimSpace(text)
		if strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") {
			if strings.EqualFold(trimmed, targetSettingsSection) {
				inTarget = true
				seenSection = true
			} else {
				inTarget = false
			}
			continue
		}
		k, v, ok := strings.Cut(text, "=")
		if !ok {
			continue
		}
		keyTrim := strings.TrimSpace(k)
		if strings.EqualFold(keyTrim, "Language") && doc.TextLanguage == "" {
			doc.TextLanguage = strings.TrimSpace(v)
		}
		if inTarget && strings.EqualFold(keyTrim, "AudioCulture") {
			cultureCount++
			if cultureCount > 1 {
				return nil, ErrAudioCultureDuplicate
			}
			doc.cultureLineIdx = i
			doc.cultureKeyPart = k + "="
			doc.CurrentCulture = strings.TrimSpace(v)
			doc.CurrentLanguage = NormalizeAudioCulture(doc.CurrentCulture)
		}
	}
	if !seenSection {
		return nil, ErrSettingsSectionMissing
	}
	if cultureCount == 0 || doc.cultureLineIdx < 0 {
		return nil, ErrAudioCultureMissing
	}
	return doc, nil
}

// WithAudioCulture 生成仅替换 AudioCulture 行密文的新文件字节，其余行密文、换行与末尾换行完全保留。
// 返回前会重新解密核对仅该行明文发生变化且 Language= 不变。
func (d *SettingsDoc) WithAudioCulture(target Language) ([]byte, error) {
	if d == nil || d.cultureLineIdx < 0 || d.cultureLineIdx >= len(d.lines) {
		return nil, ErrSettingsFormat
	}
	if !target.Valid() {
		return nil, ErrUnsupportedLanguage
	}
	newPlain := d.cultureKeyPart + target.Code()
	newB64, err := encryptLineECB(gameSettingsKey, newPlain)
	if err != nil {
		return nil, ErrSettingsFormat
	}
	var buf bytes.Buffer
	for i, line := range d.lines {
		if i == d.cultureLineIdx {
			// 若原始明文已与目标一致，直接保留原 Base64，确保零变动往返字节级相同。
			if line.plain == newPlain {
				buf.WriteString(line.rawB64)
			} else {
				buf.WriteString(newB64)
			}
		} else {
			buf.WriteString(line.rawB64)
		}
		buf.WriteString(line.sep)
	}
	out := buf.Bytes()
	if err := d.VerifyUpdated(out, target); err != nil {
		return nil, err
	}
	return out, nil
}

// VerifyUpdated 重新解密 updated 并验证：行数不变、仅 AudioCulture 行变化、Language= 未变。
func (d *SettingsDoc) VerifyUpdated(updated []byte, target Language) error {
	reparsed, err := ParseGameUserSettings(updated)
	if err != nil {
		return err
	}
	if len(reparsed.lines) != len(d.lines) || reparsed.cultureLineIdx != d.cultureLineIdx {
		return ErrSettingsFormat
	}
	if reparsed.CurrentCulture != target.Code() || reparsed.TextLanguage != d.TextLanguage {
		return ErrSettingsFormat
	}
	for i := range d.lines {
		if i == d.cultureLineIdx {
			continue
		}
		if reparsed.lines[i].plain != d.lines[i].plain || reparsed.lines[i].sep != d.lines[i].sep {
			return ErrSettingsFormat
		}
	}
	return nil
}

type splitLine struct {
	text string
	sep  string
}

func splitPreservingSeparators(data []byte) ([]splitLine, error) {
	var out []splitLine
	start := 0
	for i := 0; i < len(data); {
		switch data[i] {
		case '\r':
			if i+1 >= len(data) || data[i+1] != '\n' {
				return nil, ErrSettingsFormat
			}
			line := string(data[start:i])
			if line == "" {
				return nil, ErrSettingsFormat
			}
			out = append(out, splitLine{text: line, sep: "\r\n"})
			i += 2
			start = i
		case '\n':
			line := string(data[start:i])
			if line == "" {
				return nil, ErrSettingsFormat
			}
			out = append(out, splitLine{text: line, sep: "\n"})
			i++
			start = i
		default:
			i++
		}
	}
	if start < len(data) {
		out = append(out, splitLine{text: string(data[start:]), sep: ""})
	}
	return out, nil
}

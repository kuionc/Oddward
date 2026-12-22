// SPDX-License-Identifier: GPL-3.0-or-later

package launcher

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/nerv-base/Oddward/internal/launcher/state"
	"github.com/nerv-base/Oddward/internal/uitext"
)

// Localize 翻译启动器界面文案。
func Localize(source string) string { return uitext.Localize(source) }

func (s *Shell) languagePicker() {
	options := [...]struct{ tag, name string }{
		{"", Localize("跟随系统")}, {"zh-Hans", "简体中文"}, {"zh-Hant", "繁體中文"}, {"ja", "日本語"}, {"ko", "한국어"}, {"en", "English"},
	}
	selected := s.Model.Station.Language
	current := options[0].name
	for _, o := range options {
		if o.tag == selected {
			current = o.name
		}
	}
	row := ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(14))
	if s.stationTheme() {
		row.Style(style.Background(s.tone().Mix(bezel, .93)), style.Padding(26, 24), style.Radius(14))
	}
	row.Children(func() {
		if s.stationTheme() {
			ui.Box().Style(style.TextColor(s.toneText())).Children(func() { glyph("\uE774", 23) })
		}
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(5)).Children(func() {
			ui.Text(Localize("启动器语言")).Style(style.FontSize(16), style.FontWeight(650))
		})
		s.quietButton("launcher-language", current+"  ▾", false).Label(Localize("启动器语言")+" · "+current).Style(style.Width(164), style.Height(38)).Menu(func(m *ui.Menu) {
			for _, o := range options {
				m.Item(o.name).Radio(o.tag == selected).OnClick(func() { s.Dispatch(state.Event{Kind: state.StationLanguage, Message: o.tag}) })
			}
		})
	})
}

// 版本号在翻译后插入，避免把清单中的内容作为格式字符串。
func versionDetail(template, version string) string {
	if version == "" {
		return localizedFeedback(template)
	}
	return fmt.Sprintf(Localize(template), version)
}

// 系统错误和旧记录可能已经拼入数值或路径。只识别已知结构，参数始终作为数据传入。
func localizedFeedback(source string) string {
	if text := Localize(source); text != source || source == "" {
		return text
	}
	const limit = "游戏运行中，预下载限速上限为 %d KiB/s"
	const space = "磁盘空间不足，无法下载更新：需要 %d MB，可用 %d MB"
	var a, b int64
	if strings.HasPrefix(source, "游戏运行中，预下载限速上限为 ") {
		if _, err := fmt.Sscanf(source, limit, &a); err == nil && fmt.Sprintf(limit, a) == source {
			return fmt.Sprintf(Localize(limit), a)
		}
	}
	if strings.HasPrefix(source, "磁盘空间不足，无法下载更新：") {
		if _, err := fmt.Sscanf(source, space, &a, &b); err == nil && fmt.Sprintf(space, a, b) == source {
			return fmt.Sprintf(Localize(space), a, b)
		}
	}
	if prefix, detail, ok := strings.Cut(source, "："); ok {
		key := prefix + "：%s"
		if template := Localize(key); template != key && !strings.Contains(prefix, "%") {
			return fmt.Sprintf(template, Localize(detail))
		}
	}
	if category, detail, ok := strings.Cut(source, ": "); ok {
		switch category {
		case "存在未完成的语音包事务，需先恢复后再操作":
			return Localize(category) + ": " + voiceRecoveryDetail(detail)
		case "官方资源清单缺少目标语言文件", "语音资源路径不安全", "语音资源目录格式异常或无法解密":
			return Localize(category) + ": " + voiceResourceDetail(detail)
		}
	}
	return voiceRecoveryDetail(source)
}

// 只替换资源错误模板，路径、平台和资源标识使用原值。
func voiceResourceDetail(detail string) string {
	for _, key := range []string{
		"冲突的重复清单路径 %s", "无效容器条目 %s", "无效清单文件 %s", "未知平台 %s", "重复语音路径 %s",
		"语言 %s 缺少 base 资源", "资源 %s 缺少 Windows 文件", "资源 %s 缺少平台列表",
	} {
		prefix, suffix, _ := strings.Cut(key, "%s")
		rest, ok := strings.CutPrefix(detail, prefix)
		if !ok {
			continue
		}
		if value, ok := strings.CutSuffix(rest, suffix); ok && value != "" {
			return fmt.Sprintf(Localize(key), value)
		}
	}
	return Localize(detail)
}

func voiceRecoveryDetail(source string) string {
	if cause, detail, ok := strings.Cut(source, "；回滚失败："); ok {
		return fmt.Sprintf(Localize("%s；回滚失败：%s"), Localize(cause), Localize(detail))
	}
	if rest, ok := strings.CutPrefix(source, "恢复 "); ok {
		if path, cause, found := strings.Cut(rest, " 失败："); found {
			return fmt.Sprintf(Localize("恢复 %s 失败：%s"), path, Localize(cause))
		}
	}
	if rest, ok := strings.CutSuffix(source, "）"); ok {
		if cause, detail, ok := strings.Cut(rest, "（备份校验失败，请手动检查 "); ok {
			return fmt.Sprintf(Localize("%s（备份校验失败，请手动检查 %s）"), Localize(cause), detail)
		}
		if cause, detail, ok := strings.Cut(rest, "（恢复原设置失败："); ok {
			return fmt.Sprintf(Localize("%s（恢复原设置失败：%s）"), Localize(cause), Localize(detail))
		}
		if cause, ok := strings.CutSuffix(rest, "（恢复后字节校验不一致"); ok {
			return fmt.Sprintf(Localize("%s（恢复后字节校验不一致）"), Localize(cause))
		}
	}
	return Localize(source)
}

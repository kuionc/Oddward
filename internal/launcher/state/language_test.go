// SPDX-License-Identifier: GPL-3.0-or-later

package state

import "testing"

func TestLanguageSelection(t *testing.T) {
	m := Initial()
	m.Page = LauncherSettings
	for _, tag := range []string{"en", "ja", "ko", "zh-Hans", "zh-Hant", ""} {
		next, fx := Reduce(m, Event{Kind: StationLanguage, Message: tag})
		if next.Station.Language != tag || len(fx) != 1 || fx[0].Kind != ApplyLanguage {
			t.Fatalf("切换 %q 失败", tag)
		}
		m = next
	}
	for _, tag := range []string{"", "fr", "zh_CN"} {
		if n, fx := Reduce(m, Event{Kind: StationLanguage, Message: tag}); n != m || len(fx) != 0 {
			t.Fatal(tag)
		}
	}
}

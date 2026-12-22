// SPDX-License-Identifier: GPL-3.0-or-later

package uitext

import (
	"regexp"
	"strings"
	"testing"
)

func TestLocaleCatalogs(t *testing.T) {
	verbs := regexp.MustCompile("%[-+# 0]*[0-9]*([.][0-9]+)?[vTtbcdoOqxXUeEfFgGsp%]")
	base := catalogs["zh-Hant"]()
	if len(base) == 0 {
		t.Fatal("缺少繁体字典")
	}
	for tag, load := range catalogs {
		entries := load()
		if len(entries) != len(base) {
			t.Errorf("%s 词条数量 %d，期望 %d", tag, len(entries), len(base))
			continue
		}
		for _, names := range []collectionNames{estates, vehicles} {
			for id, key := range names {
				if entries[key] == "" {
					t.Errorf("%s 缺少 %s 的名称 %s", tag, id, key)
				}
			}
		}
		for k := range base {
			v := entries[k]
			if strings.TrimSpace(v) == "" || strings.Join(verbs.FindAllString(k, -1), " ") != strings.Join(verbs.FindAllString(v, -1), " ") {
				t.Errorf("%s 翻译缺失或格式错误 %q => %q", tag, k, v)
			}
		}
	}
}

func TestGameNameCatalogs(t *testing.T) {
	for id, key := range gameNames {
		for tag, load := range catalogs {
			if strings.TrimSpace(load()[key]) == "" {
				t.Errorf("%s 缺少 %s 的名称 %s", tag, id, key)
			}
		}
	}
}

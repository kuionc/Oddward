// SPDX-License-Identifier: GPL-3.0-or-later

package uitext

import "strings"

// 房产和载具各自匹配展示编号。旧记录可能只有名称，接口还会省略车型名外的引号。
type collectionNames map[string]string

func (names collectionNames) display(id, source string) string {
	key := names[strings.ToLower(strings.TrimSpace(id))]
	if key == "" && source != "" {
		for _, candidate := range names {
			if candidate == source || strings.TrimSuffix(strings.TrimPrefix(candidate, "「"), "」") == source {
				key = candidate
				break
			}
		}
	}
	if key == "" {
		return source
	}
	return Localize(key)
}

func EstateName(id, source string) string  { return estates.display(id, source) }
func VehicleName(id, source string) string { return vehicles.display(id, source) }

var estates = collectionNames{
	"bigword_l_1":   "维纳公寓",
	"bigword_l_2":   "闲野雅筑",
	"bigword_ll_1":  "伊登公寓",
	"bigword_ll_2":  "天景空馆",
	"bigword_ll_3":  "天骏公阁",
	"bigword_lll_1": "金都云邸",
	"bigword_lll_2": "峰林别墅",
}

var vehicles = collectionNames{
	"vehicle002":        "Griffin",
	"vehicle002_oneoff": "Griffin（暂用）",
	"vehicle003":        "G3",
	"vehicle003_oneoff": "G3（暂用）",
	"vehicle004":        "Griffin Volante",
	"vehicle004_oneoff": "Griffin Volante（暂用）",
	"vehicle006":        "B100",
	"vehicle007":        "C2000",
	"vehicle007_oneoff": "C2000（暂用）",
	"vehicle007a":       "C2000",
	"vehicle007c":       "C2000",
	"vehicle008":        "M1000",
	"vehicle008_oneoff": "M1000（暂用）",
	"vehicle009":        "Ori-LV01",
	"vehicle009a_kuba":  "Ori-LV01",
	"vehicle009b":       "Ori-LV01",
	"vehicle009c":       "Ori-LV01",
	"vehicle010":        "Novis ST-X 950",
	"vehicle012":        "Dominus S",
	"vehicle013":        "「旧时光」",
	"vehicle014":        "Draco",
	"vehicle015":        "Rover A1",
	"vehicle015a":       "Rover A1",
	"vehicle016":        "LaVelox",
	"vehicle017":        "Pursuit V8",
	"vehicle018":        "ST79",
	"vehicle020":        "Enforcer",
	"vehicle021":        "Pendragon",
	"vehicle023":        "K01",
	"vehicle024":        "Blizzard-V4",
	"vehicle026":        "Porsche 918 Spyder",
	"vehicle027":        "SW01 RS",
	"vehicle030":        "「冲向明天！」",
	"vehicle031":        "Rover A1",
	"vehicle031a_kuba":  "Ori-LV03",
	"vehicle031b":       "Ori-TT01",
	"vehicle032":        "Rover A1",
	"vehicle037":        "Porsche 911 Turbo (930)",
	"vehicle038":        "Porsche Taycan Turbo GT with Weissach Package",
	"vehicle039":        "Draco",
	"vehicle043":        "「热风」",
	"vehicle044":        "Tide",
	"vehicle045":        "「坦途」",
	"vehicle047":        "「试作型陆地霸者001」",
	"vehicle054":        "OFFLINE",
	"vehicle055":        "「划向明天！」",
	"vehicle059":        "奇迹花车",
	"vehicle060a":       "A001",
	"vehicle060b":       "E001",
	"vehicle060c":       "C001",
}

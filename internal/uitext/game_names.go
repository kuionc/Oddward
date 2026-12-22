// SPDX-License-Identifier: GPL-3.0-or-later

package uitext

import (
	"strings"

	"github.com/egoist/mygo/i18n"
)

// GameName 仅用于已收录的角色和弧盘。保留来源名称以兼容新版本和未识别编号。
// 角色名和弧盘名按编号查找，避免将同名玩家或账号当成游戏道具。
func GameName(id, source string) string {
	key, ok := gameNames[strings.ToLower(id)]
	if !ok {
		return source
	}
	if source == "" {
		source = key
	}
	if load := catalogs[i18n.Locale()]; load != nil {
		if name := load()[key]; name != "" {
			return name
		}
	}
	return source
}

// 键为游戏编号，值为简中词典键。弧盘编号在不同来源中大小写可能不同。
var gameNames = map[string]string{
	"1003":                    "早雾",
	"1004":                    "安魂曲",
	"1008":                    "翳",
	"1010":                    "娜娜莉",
	"1019":                    "薄荷",
	"1020":                    "哈尼娅",
	"1021":                    "埃德嘉",
	"1023":                    "白藏",
	"1025":                    "哈索尔",
	"1033":                    "阿德勒",
	"1036":                    "残虹",
	"1039":                    "法帝娅",
	"1042":                    "黑羽",
	"1046":                    "异能者(男)",
	"1051":                    "异能者(女)",
	"1052":                    "浔",
	"1054":                    "达芙蒂尔",
	"1055":                    "九原",
	"1057":                    "明音凛",
	"1070":                    "海月",
	"1071":                    "卡厄斯",
	"1072":                    "灵可",
	"1073":                    "小吱",
	"1074":                    "Exe",
	"1075":                    "伊洛伊",
	"1076":                    "真红",
	"1078":                    "妮夏",
	"1090":                    "曳尔沐",
	"fork_appliance":          "「电音」狂欢",
	"fork_arachne":            "永恒圆舞曲",
	"fork_bitgame":            "引爆全场",
	"fork_bittercake":         "良药苦口",
	"fork_blackbook":          "漆黑青春妄想",
	"fork_blastcandy":         "无畏之绵",
	"fork_bopu":               "光波眩晕，迷走狂欢",
	"fork_boxingcandy":        "不屈之绵",
	"fork_butterfly":          "现实避难所",
	"fork_castle":             "扭曲之城的呼唤",
	"fork_crowbar":            "时间大盗",
	"fork_demonblade":         "噬心诡刃",
	"fork_door":               "错误的门",
	"fork_dustbin":            "危险游戏",
	"fork_ellie":              "花匣剧场",
	"fork_elyms":              "静候彩铃",
	"fork_exe":                "虚线彼方",
	"fork_goldrecord":         "远行者之声",
	"fork_goldwool":           "众人追寻之物",
	"fork_jiaojuan":           "闪耀的每一天",
	"fork_jingmotingyuan":     "茶花会",
	"fork_kite":               "当心头顶",
	"fork_knightcandy":        "凶猛之绵",
	"fork_koinobori":          "终有时",
	"fork_lingganzhongjiezhe": "灵感大逃杀",
	"fork_lunarphase":         "穿过胭红蜃景",
	"fork_mamen":              "思考喵",
	"fork_mofeikesi":          "好狗狗走四方",
	"fork_moon":               "「银河暂留」",
	"fork_motorcandy":         "极速之绵",
	"fork_nakupeda":           "千金难买你开心",
	"fork_nestbird":           "面具下的泪",
	"fork_nitsa":              "e8=Q#",
	"fork_nonos":              "成功的第一步",
	"fork_oulaquantao":        "欧拉欧拉！",
	"fork_paperplane":         "开始净空",
	"fork_policerat":          "海特洛的安宁",
	"fork_prism":              "月的对跖点",
	"fork_prokaryon":          "「我们。」",
	"fork_rishi":              "休息日",
	"fork_rose":               "「最后一朵玫瑰」",
	"fork_snowman":            "愚者种春",
	"fork_spider":             "挂你在心口难开",
	"fork_thiefcandy":         "灵敏之绵",
	"fork_tigertally":         "预备备",
	"fork_time":               "行进于时间之外",
	"fork_tuansanlang":        "该死的邂逅",
	"fork_twinbirds":          "罪与罚",
	"fork_vine":               "笑口常开",
	"fork_whale":              "鲸之歌",
	"fork_worldrain":          "「倾世之雨」",
	"fork_wuhuakuang":         "被遗忘者",
	"fork_wushoutieyu":        "焰魂狂飙",
	"fork_yaodao":             "拔刀",
	"fork_yuren":              "勿忘伞",
}

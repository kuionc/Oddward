// SPDX-License-Identifier: GPL-3.0-or-later
package telemetry

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

var cloudSensitive = regexp.MustCompile(`(?i)[\p{Cc}]|@|https?:|[a-z]:[\\/]|[0-9]{7,}|bearer[\s\p{Z}\x{FEFF}]|(?:token|password|密码|验证码)[\s\p{Z}\x{FEFF}]*[=:：]`)

var diagnostic = regexp.MustCompile(`^win=\d{1,6};arch=amd64;events=D\d{1,3}\.M\d{1,3}(,D\d{1,3}\.M\d{1,3}){0,5}(;stack=[A-Za-z0-9._-]{1,80}(,[A-Za-z0-9._-]{1,80}){0,7})?$`)

// ValidReport 在预览和发送前执行相同的字段检查。
func (c *Client) ValidReport(message, details string) bool {
	return utf8.ValidString(message) && utf8.RuneCountInString(message) <= 500 &&
		!cloudSensitive.MatchString(message) && (details == "" || diagnostic.MatchString(details))
}

var logLine = regexp.MustCompile(`^T-(?:[0-5]\d\d|600)s (?:D\d{1,3}\.M\d{1,3}|(?:launcher|settings|database|gallery|playtime|update|background|branding|news|wish|tray|folder|browser|download|game|voice|checkin|network|storage|wiki|icon|logging) (?:start|timeout|denied|missing|space|busy|integrity|network|cancelled|failed|maintenance|auth|interrupted|http[45]\d\d))$`)

func validLog(text string) bool {
	if text == "" {
		return true
	}
	if len(text) > 24000 || strings.Count(text, "\n") >= maxLines {
		return false
	}
	for line := range strings.SplitSeq(text, "\n") {
		if !logLine.MatchString(line) {
			return false
		}
	}
	return true
}

// SPDX-License-Identifier: GPL-3.0-or-later
package telemetry

import (
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"
)

const maxLines = 500
const window = 10 * time.Minute

type entry struct {
	at    time.Time
	event string
}

// Journal 仅缓存白名单事件，原始消息不进入缓冲区。
type Journal struct {
	mu      sync.Mutex
	entries []entry
}

func (j *Journal) add(now time.Time, event string) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if len(j.entries) == maxLines {
		j.entries = j.entries[1:]
	}
	j.entries = append(j.entries, entry{now, event})
}

var sources = map[string]string{
	"application icon unavailable":          "icon",
	"background unavailable":                "background",
	"static background unavailable":         "background",
	"custom static background unavailable":  "background",
	"official background video replacement": "background",
	"official background video unavailable": "background",
	"official background":                   "background",
	"branding cache unavailable":            "branding",
	"community wiki cache unavailable":      "wiki",
	"could not mark version healthy":        "update",
	"could not remove old versions":         "update",
	"gallery backend unavailable":           "gallery",
	"launcher database close":               "database",
	"launcher file log unavailable":         "logging",
	"logo unavailable":                      "branding",
	"news artwork unavailable":              "news",
	"playtime backend unavailable":          "playtime",
	"playtime begin session":                "playtime",
	"save launcher window choices":          "settings",
	"settings unreadable, using defaults":   "settings",
	"slogan unavailable":                    "branding",
	"tray unavailable":                      "tray",
	"wish item images unavailable":          "wish",
}

var timestamp = regexp.MustCompile(`^\d{4}/\d\d/\d\d \d\d:\d\d:\d\d `)

func (j *Journal) Write(p []byte) (int, error) {
	line, _, _ := strings.Cut(string(p), "\n")
	line = timestamp.ReplaceAllString(line, "")
	name, err, _ := strings.Cut(line, ": ")
	switch {
	case strings.HasPrefix(line, "oddward started version="):
		j.add(time.Now(), "launcher start")
	case strings.HasPrefix(line, "open folder "):
		j.add(time.Now(), "folder failed")
	case line == "open external url failed":
		j.add(time.Now(), "browser failed")
	case strings.HasPrefix(name, "playtime finish session "):
		j.Failure("playtime", "", err)
	case sources[name] != "":
		j.Failure(sources[name], "", err)
	}
	return len(p), nil
}

var reasons = []struct {
	code    string
	pattern *regexp.Regexp
}{
	{"space", regexp.MustCompile(`disk-full|no space|disk full|空间不足`)},
	{"denied", regexp.MustCompile(`permission|access is denied|拒绝访问|权限`)},
	{"timeout", regexp.MustCompile(`timeout|timed out|deadline exceeded|超时`)},
	{"busy", regexp.MustCompile(`in use|locked|busy|占用`)},
	{"missing", regexp.MustCompile(`not found|no such file|找不到|文件不存在`)},
	{"integrity", regexp.MustCompile(`checksum|hash mismatch|校验|损坏|验签`)},
	{"network", regexp.MustCompile(`connection|network|dns|网络|连接`)},
	{"cancelled", regexp.MustCompile(`cancel|取消`)},
	{"maintenance", regexp.MustCompile(`maintenance|维护中`)},
	{"auth", regexp.MustCompile(`authentication|重新关联|登录失效`)},
	{"interrupted", regexp.MustCompile(`interrupted|中断`)},
}
var httpCode = regexp.MustCompile(`(?:http(?: status)?[ :]+|状态码[ :：]*)([45][0-9]{2})\b`)

func classify(message string) string {
	text := strings.ToLower(message)
	if m := httpCode.FindStringSubmatch(text); m != nil {
		return "http" + m[1]
	}
	for _, r := range reasons {
		if r.pattern.MatchString(text) {
			return r.code
		}
	}
	return "failed"
}
func (j *Journal) Failure(part, previous, current string) {
	if current != "" && previous != current {
		j.add(time.Now(), part+" "+classify(current))
	}
}
func (j *Journal) Phase(d, m uint8) {
	j.add(time.Now(), fmt.Sprintf("D%d.M%d", d, m))
}

// 打开预览时冻结时间和内容，重试沿用同一份文本。
func (j *Journal) Snapshot(d, m uint8) string {
	j.mu.Lock()
	defer j.mu.Unlock()
	now := time.Now()
	lines := make([]string, 0, len(j.entries)+1)
	for _, item := range j.entries {
		age := now.Sub(item.at)
		if age >= 0 && age <= window {
			lines = append(lines, fmt.Sprintf("T-%03ds %s", int(age/time.Second), item.event))
		}
	}
	lines = append(lines, fmt.Sprintf("T-000s D%d.M%d", d, m))
	if len(lines) > maxLines {
		lines = lines[len(lines)-maxLines:]
	}
	return strings.Join(lines, "\n")
}

func (j *Journal) Clear() {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.entries = nil
}

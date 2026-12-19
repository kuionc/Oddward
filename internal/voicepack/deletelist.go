// SPDX-License-Identifier: GPL-3.0-or-later

package voicepack

import (
	"bufio"
	"bytes"
	"strings"

	"github.com/nerv-base/Oddward/internal/gameres"
)

const maxDeleteListBytes = 2 << 20

// ParseDeleteList 严格解析 managerestagdelete.data。
// 文件为空时返回空集合；出现超限、NUL、遍历或无法规范化的行时失败关闭。
func ParseDeleteList(data []byte) (map[string]bool, error) {
	if len(data) > maxDeleteListBytes {
		return nil, ErrDeleteListUnreadable
	}
	if bytes.IndexByte(data, 0) >= 0 {
		return nil, ErrDeleteListUnreadable
	}
	out := map[string]bool{}
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 0, 4096), 8192)
	for sc.Scan() {
		line := strings.TrimSpace(strings.TrimPrefix(sc.Text(), "\ufeff"))
		if line == "" {
			continue
		}
		if len(line) > 4096 {
			return nil, ErrDeleteListUnreadable
		}
		p := strings.ReplaceAll(line, `\`, "/")
		p = strings.TrimLeft(p, "/")
		if p == "" {
			continue
		}
		for part := range strings.SplitSeq(p, "/") {
			if part == "." || part == ".." {
				return nil, ErrDeleteListUnreadable
			}
		}
		lower := strings.ToLower(p)
		switch {
		case strings.HasPrefix(lower, "client/windowsnoeditor/"):
		case strings.HasPrefix(lower, "windowsnoeditor/"):
			p = "Client/" + p
		case strings.HasPrefix(lower, "ht/content/"):
			p = "Client/WindowsNoEditor/" + p
		case strings.HasPrefix(lower, "client/"):
			return nil, ErrDeleteListUnreadable
		default:
			p = ContentPrefix + p
		}
		norm, err := gameres.NormalizePath(p)
		if err != nil {
			return nil, ErrDeleteListUnreadable
		}
		out[strings.ToUpper(norm)] = true
	}
	if err := sc.Err(); err != nil {
		return nil, ErrDeleteListUnreadable
	}
	return out, nil
}

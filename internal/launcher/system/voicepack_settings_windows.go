// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package system

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/nerv-base/Oddward/internal/voicepack"
	"golang.org/x/sys/windows"
)

const voiceSettingsRelFromLocalAppData = `HT\Saved\Config\Windows\GameUserSettings.ini`

// resolveVoiceSettingsPath 解析 Windows 宿主机上的 GameUserSettings.ini 路径。
// 若调用方显式指定了 overridePath（如测试注入），则直接使用它。
func resolveVoiceSettingsPath(overridePath, _ string, _ string) (string, error) {
	p := strings.TrimSpace(overridePath)
	if p == "" {
		localAppData := strings.TrimSpace(os.Getenv("LOCALAPPDATA"))
		if localAppData == "" {
			return "", voicepack.ErrSettingsMissing
		}
		p = filepath.Join(localAppData, voiceSettingsRelFromLocalAppData)
	}
	if !filepath.IsAbs(p) || len(filepath.VolumeName(p)) != 2 || strings.ContainsAny(p, "\x00\r\n") {
		return "", voicepack.ErrPathUnsafe
	}
	clean := filepath.Clean(p)
	if err := checkAncestorsNoReparse(clean); err != nil {
		return "", err
	}
	return clean, nil
}

// checkAncestorsNoReparse 逐级向上检查路径及其父目录，拒绝符号链接、junction 与其他重解析点。
func checkAncestorsNoReparse(clean string) error {
	for cur := clean; ; cur = filepath.Dir(cur) {
		fi, err := os.Lstat(cur)
		if err != nil {
			if !errors.Is(err, os.ErrNotExist) {
				return err
			}
		} else {
			if downloadReparse(fi) {
				return voicepack.ErrPathUnsafe
			}
			if cur != clean && !fi.IsDir() {
				return voicepack.ErrPathUnsafe
			}
			if cur == clean && !fi.Mode().IsRegular() {
				return voicepack.ErrPathUnsafe
			}
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
	}
	return nil
}

func atomicReplaceFile(srcPath, dstPath string) error {
	from, err := windows.UTF16PtrFromString(srcPath)
	if err != nil {
		return err
	}
	to, err := windows.UTF16PtrFromString(dstPath)
	if err != nil {
		return err
	}
	return windows.MoveFileEx(from, to, windows.MOVEFILE_REPLACE_EXISTING|windows.MOVEFILE_WRITE_THROUGH)
}

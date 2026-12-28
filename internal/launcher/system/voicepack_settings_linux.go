// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package system

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/nerv-base/Oddward/internal/cnlogin/launch"
	"github.com/nerv-base/Oddward/internal/voicepack"
)

// resolveVoiceSettingsPath 在 Proton 前缀内定位 GameUserSettings.ini。
// 优先使用启动游戏时的显式前缀，否则从游戏根目录推断前缀；存在多个
// Wine 用户设置文件或路径不安全时失败关闭。
func resolveVoiceSettingsPath(overridePath, gameRoot, prefix string) (string, error) {
	if p := strings.TrimSpace(overridePath); p != "" {
		return validateLinuxVoiceSettingsPath(p)
	}
	if prefix = strings.TrimSpace(prefix); prefix == "" {
		prefix = launch.InferPrefix(gameRoot)
	}
	if prefix == "" {
		return "", voicepack.ErrSettingsMissing
	}
	var matches []string
	for _, driveC := range []string{filepath.Join(prefix, "drive_c"), filepath.Join(prefix, "pfx", "drive_c")} {
		if info, err := os.Stat(driveC); err != nil || !info.IsDir() {
			continue
		}
		users := filepath.Join(driveC, "users")
		entries, err := os.ReadDir(users)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		for _, entry := range entries {
			userDir := filepath.Join(users, entry.Name())
			info, err := os.Lstat(userDir)
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil {
				return "", err
			}
			if !info.IsDir() || downloadReparse(info) {
				continue
			}
			candidate := filepath.Join(userDir, "AppData", "Local", "HT", "Saved", "Config", "Windows", "GameUserSettings.ini")
			if _, err := os.Lstat(candidate); errors.Is(err, os.ErrNotExist) {
				continue
			} else if err != nil {
				return "", err
			}
			clean, err := validateLinuxVoiceSettingsPath(candidate)
			if err != nil {
				return "", err
			}
			matches = append(matches, clean)
		}
	}
	switch len(matches) {
	case 0:
		return "", voicepack.ErrSettingsMissing
	case 1:
		return matches[0], nil
	default:
		return "", voicepack.ErrSettingsAmbiguous
	}
}

func validateLinuxVoiceSettingsPath(p string) (string, error) {
	if !filepath.IsAbs(p) || strings.HasPrefix(p, "//") || strings.ContainsAny(p, "\x00\r\n") {
		return "", voicepack.ErrPathUnsafe
	}
	clean := filepath.Clean(p)
	if err := checkAncestorsNoReparse(clean); err != nil {
		return "", err
	}
	return clean, nil
}

// checkAncestorsNoReparse 检查路径及所有父目录，拒绝符号链接、非普通文件和越界路径。
func checkAncestorsNoReparse(clean string) error {
	if !filepath.IsAbs(clean) || strings.HasPrefix(clean, "//") || strings.ContainsAny(clean, "\x00\r\n") {
		return voicepack.ErrPathUnsafe
	}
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
	dir := filepath.Dir(dstPath)
	if filepath.Dir(srcPath) != dir {
		return errors.New("语音设置临时文件不在目标目录内")
	}
	if err := checkAncestorsNoReparse(dstPath); err != nil {
		return err
	}
	if _, err := downloadDirectory(dir, false); err != nil {
		return err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	if err := root.Rename(filepath.Base(srcPath), filepath.Base(dstPath)); err != nil {
		return err
	}
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	return errors.Join(d.Sync(), d.Close())
}

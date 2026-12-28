// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package system

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/nerv-base/Oddward/internal/voicepack"
	"golang.org/x/sys/windows"
)

const (
	voiceSettingsRelFromLocalAppData = `HT\Saved\Config\Windows\GameUserSettings.ini`
	maxVoiceSettingsFileBytes        = 4 << 20
)

// resolveVoiceSettingsPath 解析 GameUserSettings.ini 路径。
// 若调用方显式指定了 overridePath（如测试注入），则直接使用它。
func resolveVoiceSettingsPath(overridePath string) (string, error) {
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

func readVoiceSettingsFile(path string) ([]byte, *voicepack.SettingsDoc, error) {
	if err := checkAncestorsNoReparse(path); err != nil {
		if errors.Is(err, voicepack.ErrPathUnsafe) {
			return nil, nil, err
		}
		return nil, nil, voicepack.ErrSettingsMissing
	}
	dir := filepath.Dir(path)
	name := filepath.Base(path)
	root, err := os.OpenRoot(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil, voicepack.ErrSettingsMissing
		}
		return nil, nil, err
	}
	defer root.Close()
	data, err := readBoundedRegularFile(root, name, maxVoiceSettingsFileBytes)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil, voicepack.ErrSettingsMissing
		}
		if errors.Is(err, voicepack.ErrPathUnsafe) {
			return nil, nil, err
		}
		return nil, nil, voicepack.ErrSettingsFormat
	}
	doc, err := voicepack.ParseGameUserSettings(data)
	if err != nil {
		return nil, nil, err
	}
	return data, doc, nil
}

func readBoundedRegularFile(root *os.Root, rel string, limit int64) ([]byte, error) {
	info, err := root.Lstat(rel)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || downloadReparse(info) {
		return nil, voicepack.ErrPathUnsafe
	}
	if info.Size() > limit {
		return nil, voicepack.ErrPathUnsafe
	}
	f, err := root.Open(rel)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !os.SameFile(info, opened) || !opened.Mode().IsRegular() {
		return nil, voicepack.ErrPathUnsafe
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, voicepack.ErrPathUnsafe
	}
	return data, nil
}

// writeFileSyncAtomic 在 dir 内以独占随机临时文件写入 data、fsync，再原子替换 targetName。
func writeFileSyncAtomic(dir, targetName string, data []byte) error {
	tmpName := ".oddward-vp-" + rand.Text() + ".tmp"
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	f, err := root.OpenFile(tmpName, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	tmpFull := filepath.Join(dir, tmpName)
	destFull := filepath.Join(dir, targetName)
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpFull)
		}
	}()
	_, writeErr := f.Write(data)
	if writeErr == nil {
		writeErr = f.Sync()
	}
	if err := errors.Join(writeErr, f.Close()); err != nil {
		return err
	}
	if err := atomicReplaceFile(tmpFull, destFull); err != nil {
		return err
	}
	cleanup = false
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

func backupSettingsBytes(backupDir string, raw []byte) (string, error) {
	if err := os.MkdirAll(backupDir, 0700); err != nil {
		return "", err
	}
	if _, err := downloadDirectory(backupDir, false); err != nil {
		return "", err
	}
	const backupName = "GameUserSettings.ini.bak"
	if err := writeFileSyncAtomic(backupDir, backupName, raw); err != nil {
		return "", err
	}
	backupPath := filepath.Join(backupDir, backupName)
	verify, err := os.ReadFile(backupPath)
	if err != nil || !bytes.Equal(verify, raw) {
		return "", errors.New("设置文件备份校验失败")
	}
	return backupPath, nil
}

// writeGameUserSettingsSafe 备份、复核未并发改动、原子替换并重读校验 AudioCulture，
// 任一步失败均立即用备份恢复原文件。
func writeGameUserSettingsSafe(
	ctx context.Context,
	settingsPath string,
	backupPath string,
	raw []byte,
	doc *voicepack.SettingsDoc,
	target voicepack.Language,
	injectWriteErr func() error,
) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	updated, err := doc.WithAudioCulture(target)
	if err != nil {
		return err
	}
	if err := checkAncestorsNoReparse(settingsPath); err != nil {
		return err
	}
	current, _, err := readVoiceSettingsFile(settingsPath)
	if err != nil {
		return err
	}
	if !bytes.Equal(current, raw) {
		return errors.New("设置文件在修改前已被其他程序变更，请刷新后重试")
	}
	dir := filepath.Dir(settingsPath)
	name := filepath.Base(settingsPath)
	restore := func(cause error) error {
		bakData, rerr := os.ReadFile(backupPath)
		if rerr != nil || !bytes.Equal(bakData, raw) {
			return fmt.Errorf("%w（备份校验失败，请手动检查 %s）", cause, backupPath)
		}
		if werr := writeFileSyncAtomic(dir, name, bakData); werr != nil {
			return fmt.Errorf("%w（恢复原设置失败：%v）", cause, werr)
		}
		after, rerr := os.ReadFile(settingsPath)
		if rerr != nil || !bytes.Equal(after, raw) {
			return fmt.Errorf("%w（恢复后字节校验不一致）", cause)
		}
		return cause
	}
	if injectWriteErr != nil {
		if err := injectWriteErr(); err != nil {
			return restore(err)
		}
	}
	if err := writeFileSyncAtomic(dir, name, updated); err != nil {
		return restore(err)
	}
	after, _, err := readVoiceSettingsFile(settingsPath)
	if err != nil {
		return restore(err)
	}
	if err := doc.VerifyUpdated(after, target); err != nil {
		return restore(err)
	}
	return nil
}

// restoreSettingsFromBackup 在崩溃恢复阶段将备份原子写回 GameUserSettings.ini。
func restoreSettingsFromBackup(settingsPath, backupPath string) error {
	if settingsPath == "" || backupPath == "" {
		return errors.New("缺少设置恢复路径")
	}
	if err := checkAncestorsNoReparse(settingsPath); err != nil {
		return err
	}
	bakData, err := os.ReadFile(backupPath)
	if err != nil {
		return err
	}
	if _, err := voicepack.ParseGameUserSettings(bakData); err != nil {
		return err
	}
	return writeFileSyncAtomic(filepath.Dir(settingsPath), filepath.Base(settingsPath), bakData)
}

func pruneVoiceSettingsBackups(root string, keep int) error {
	entries, err := os.ReadDir(root)
	if err != nil {
		return err
	}
	type dirItem struct {
		name string
		mod  int64
	}
	var dirs []dirItem
	for _, e := range entries {
		if !e.IsDir() || !strings.HasPrefix(e.Name(), "vp-") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		dirs = append(dirs, dirItem{name: e.Name(), mod: info.ModTime().UnixNano()})
	}
	if len(dirs) <= keep {
		return nil
	}
	sort.Slice(dirs, func(i, j int) bool { return dirs[i].mod > dirs[j].mod })
	for _, old := range dirs[keep:] {
		_ = os.RemoveAll(filepath.Join(root, old.name))
	}
	return nil
}

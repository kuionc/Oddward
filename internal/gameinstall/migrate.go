//go:build windows

// SPDX-License-Identifier: GPL-3.0-or-later
package gameinstall

import (
	"context"
	"crypto/rand"
	"errors"
	"io/fs"
	"maps"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/nerv-base/Oddward/internal/gamelocate"
	"golang.org/x/sys/windows"
)

var migrationBranch = regexp.MustCompile(`^PC_[0-9]+(_FHD|_HD)?$`)

// InspectMigrationRoot 核对国服正式分支和选取层级。
func InspectMigrationRoot(ctx context.Context, root string) (gamelocate.Installation, error) {
	found, err := gamelocate.Inspect(ctx, root)
	if err != nil {
		return found, err
	}
	if found.SelectedKind != gamelocate.SelectedRoot || !strings.EqualFold(found.Root, root) || !migrationBranch.MatchString(found.Branch) {
		return found, gamelocate.ErrNotInstallation
	}
	return found, nil
}

// CheckMigrationRoots 在创建工作锁之前排除卷别名、联接和相互嵌套的目录。
func CheckMigrationRoots(source, target, stateRoot string) error {
	var paths []string
	for _, name := range []string{source, target, stateRoot} {
		if err := txnAbsoluteSafe(name); err != nil {
			return err
		}
		drive, err := windows.UTF16PtrFromString(filepath.VolumeName(name) + string(filepath.Separator))
		if err != nil {
			return err
		}
		if kind := windows.GetDriveType(drive); kind != windows.DRIVE_FIXED && kind != windows.DRIVE_REMOVABLE {
			return ErrUnsafeTarget
		}
		resolved, err := resolveMigrationPath(name)
		if err != nil {
			return err
		}
		for _, prev := range paths {
			if migrationPathsOverlap(prev, resolved) {
				return ErrUnsafeTarget
			}
		}
		paths = append(paths, resolved)
	}
	return nil
}

// 断点仅记录两端目录身份和随机工作目录。重试时以源树重新计算清单，逐文件完整复核。
type migrationJournal struct {
	Source, Target, SourceID, TargetID, Token string
	Publishing                                bool
}

func (s *Store) migrationJournal(source, target string) (migrationJournal, error) {
	j := migrationJournal{Source: source, Target: target}
	var err error
	j.SourceID, err = installRootFileID(source)
	if err != nil {
		return j, err
	}
	j.TargetID, err = installRootFileID(target)
	if err != nil {
		return j, err
	}
	if j.SourceID == "unknown" || j.TargetID == "unknown" {
		return j, ErrUnsafeTarget
	}
	root, err := os.OpenRoot(s.stateRoot)
	if err != nil {
		return j, err
	}
	defer root.Close()
	name := migrationName(target)
	if err := txnSafe(root, name, true); err != nil {
		return j, err
	}
	data, err := stateReadBounded(root, name)
	if errors.Is(err, os.ErrNotExist) {
		return j, nil
	}
	if err != nil {
		return j, err
	}
	var saved migrationJournal
	if stateDecodeJSON(data, &saved) != nil || len(saved.Token) != 26 || strings.ContainsAny(saved.Token, "./\\:") {
		return j, ErrInvalidState
	}
	j.Token, j.Publishing = saved.Token, saved.Publishing
	if j != saved {
		return j, ErrStaleState
	}
	return j, nil
}

func migrationName(target string) string {
	key, _ := InstallKey(target)
	return key + "/migration.json"
}

// BeginMigration 必须持有两端启动锁。首次选取的目标必须为空，先写断点再创建目标工作锁。
func (s *Store) BeginMigration(source, target string) error {
	j, err := s.migrationJournal(source, target)
	if err != nil {
		return err
	}
	if j.Token != "" {
		return nil
	}
	root, err := os.OpenRoot(target)
	if err != nil {
		return err
	}
	defer root.Close()
	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return err
	}
	if len(entries) > 0 {
		return errors.New("请选择空文件夹")
	}
	j.Token = rand.Text()
	return s.stateWrite(migrationName(target), j, nil)
}

// FinishMigration 仅在设置提交成功后回收本任务断点，清理失败不改变提交结果。
func (s *Store) FinishMigration(target string) {
	root, err := os.OpenRoot(s.stateRoot)
	if err == nil {
		defer root.Close()
		_ = root.Remove(migrationName(target))
	}
}

const migrationPointer = "Client/WindowsNoEditor/HT/Binaries/Win64/GameLauncher.config"

type migrationTree map[string]txnStamp

// 仅纳入游戏和启动器目录，忽略下载工作区及官启暂存。目录以零值标识。
func scanMigration(ctx context.Context, root *os.Root, source bool) (migrationTree, error) {
	tree := migrationTree{}
	err := fs.WalkDir(root.FS(), ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if name == "." {
			return nil
		}
		info, err := root.Lstat(name)
		if err != nil {
			return err
		}
		if txnReparse(info) || strings.ContainsAny(name, "\\:") || strings.HasSuffix(name, ".") || strings.HasSuffix(name, " ") {
			return ErrUnsafeTarget
		}
		if strings.EqualFold(name, ".oddward") && d.IsDir() {

			return fs.SkipDir
		}
		if source {
			if !strings.Contains(name, "/") && !strings.EqualFold(name, "Client") && !strings.EqualFold(name, "NTELauncher") {
				if d.IsDir() {
					return fs.SkipDir
				}
				if _, err := txnStatStamp(root, name); err != nil {
					return err
				}
				return nil
			}
			if d.IsDir() && strings.EqualFold(name, "NTELauncher/UserData/Patcher/PatcherSDK/tmp") {
				return fs.SkipDir
			}
			if !d.IsDir() && (strings.EqualFold(filepath.Ext(name), ".part") || strings.EqualFold(filepath.Ext(name), ".tmp")) {
				return nil
			}
		}
		if d.IsDir() {
			tree[name] = txnStamp{}
			return nil
		}
		st, err := txnStatStamp(root, name)
		if err != nil {
			return err
		}
		tree[name] = st
		return nil
	})
	return tree, err
}

func migrationSize(name, target string, st txnStamp) int64 {
	if strings.EqualFold(name, migrationPointer) {
		return int64(len(migrationBridge(target)))
	}
	return st.Size
}

func migrationBridge(target string) string {
	return filepath.ToSlash(filepath.Join(target, "NTELauncher", "WPGameClientSDK_64.dll"))
}

// CopyMigration 在两端工作锁下执行。发布中断时，已移动的顶层目录和暂存目录共同组成待复核副本。
func (s *Store) CopyMigration(ctx context.Context, source, target string, space func(string) (int64, error), progress func(int64, int64), guard func() error) error {
	j, err := s.migrationJournal(source, target)
	if err != nil {
		return err
	}
	if j.Token == "" {
		return ErrInvalidState
	}
	src, err := os.OpenRoot(source)
	if err != nil {
		return err
	}
	defer src.Close()
	dst, err := os.OpenRoot(target)
	if err != nil {
		return err
	}
	defer dst.Close()
	stageName := ".oddward/migrate-" + j.Token
	if err := dst.Mkdir(stageName, 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	if err := txnSafe(dst, stageName, false); err != nil {
		return err
	}
	stage, err := dst.OpenRoot(stageName)
	if err != nil {
		return err
	}
	defer stage.Close()
	tree, err := scanMigration(ctx, src, true)
	if err != nil {
		return err
	}
	published, err := scanMigration(ctx, dst, false)
	if err != nil {
		return err
	}
	staged, err := scanMigration(ctx, stage, false)
	if err != nil {
		return err
	}
	if _, err := stage.Lstat(".oddward"); !errors.Is(err, os.ErrNotExist) {
		return ErrUnsafeTarget
	}
	if len(published) > 0 && !j.Publishing {
		return ErrUnsafeTarget
	}
	for name, st := range published {
		if _, ok := staged[name]; ok {
			return ErrUnsafeTarget
		}
		staged[name] = st
	}
	for name, st := range staged {
		old, ok := tree[name]
		if !ok || (old == txnStamp{}) != (st == txnStamp{}) || st.Size != migrationSize(name, target, old) {
			return ErrUnsafeTarget
		}
	}
	record, err := s.ReadInstall(source)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	expected := map[string]InstallTarget{}
	for _, t := range record.Targets {
		expected[strings.ToUpper(t.Path)] = t
	}
	var total, needed int64
	for name, st := range tree {
		size := migrationSize(name, target, st)
		if size < 0 || size > math.MaxInt64-total {
			return ErrInvalidState
		}
		total += size
		if _, ok := staged[name]; !ok {
			needed += size
		}
	}
	free, err := space(target)
	if err != nil {
		return err
	}
	if free < needed || free-needed < 256<<20 {
		return errors.New("迁移目标可用空间不足")
	}
	var done int64
	emit := func(n int64) {
		done += n
		if progress != nil {
			progress(done, total)
		}
	}
	emit(0)
	copyJob := migrationCopy{source: src, destination: dst, stage: stage, stageName: stageName, target: target, emit: emit}
	for name, st := range tree {
		if err := ctx.Err(); err != nil {
			return err
		}
		out := stage
		if _, ok := published[name]; ok {
			out = dst
		}
		if st == (txnStamp{}) {
			staged[name] = st
			if err := out.MkdirAll(name, 0700); err != nil {
				return err
			}
			continue
		}
		key := strings.ToUpper(name)
		_, exists := staged[name]
		checked, err := copyJob.file(ctx, out, name, st, expected[key], exists)
		if err != nil {
			return err
		}
		delete(expected, key)
		staged[name] = checked
	}
	if len(expected) != 0 {
		return ErrStaleState
	}
	if err := guard(); err != nil {
		return err
	}
	current, err := scanMigration(ctx, src, true)
	if err != nil {
		return err
	}
	if !maps.Equal(current, tree) {
		return ErrStaleState
	}
	j.Publishing = true
	if err := s.stateWrite(migrationName(target), j, nil); err != nil {
		return err
	}
	// 最后才发布 Client，防止半成品被当作可启动安装。
	for _, dir := range []string{"NTELauncher", "Client"} {
		if err := ctx.Err(); err != nil {
			return err
		}
		if _, err := stage.Lstat(dir); errors.Is(err, os.ErrNotExist) {
			continue
		} else if err != nil {
			return err
		}
		if _, err := dst.Lstat(dir); !errors.Is(err, os.ErrNotExist) {
			return ErrUnsafeTarget
		}
		if err := migrationMove(dst, stageName+"/"+dir, dir); err != nil {
			return err
		}
	}
	stage.Close()
	if err := dst.Remove(stageName); err != nil {
		return err
	}
	result, err := scanMigration(ctx, dst, false)
	if err != nil {
		return err
	}
	if !maps.Equal(result, staged) {
		return ErrStaleState
	}
	if saved, err := s.migrationJournal(source, target); err != nil || saved != j {
		return ErrStaleState
	}
	found, err := InspectMigrationRoot(ctx, target)
	if err != nil {
		return err
	}
	if record.Branch != "" && record.Branch != found.Branch {
		return ErrUnsafeTarget
	}
	if record.InstallKey != "" {
		record.Root = target
		record.RootFileID = j.TargetID
		record.InstallKey, err = InstallKey(target)
		if err != nil {
			return err
		}
		return s.writeInstall(ctx, record)
	}
	return nil
}

// migrationPathsOverlap 按 Windows 大写序语义判断两个路径是否相同或存在包含关系。
func migrationPathsOverlap(a, b string) bool {
	return txnPathsOverlap(strings.ToUpper(filepath.Clean(a)), strings.ToUpper(filepath.Clean(b)))
}

// resolveMigrationPath 校验绝对本地盘符路径所有已存在前缀均非重解析点且为目录，
// 并返回基于已打开句柄解析出的卷 GUID 规范路径（保留尚不存在的尾部段）。
func resolveMigrationPath(name string) (string, error) {
	if !filepath.IsAbs(name) {
		return "", ErrUnsafeTarget
	}
	clean := filepath.Clean(name)
	volume := filepath.VolumeName(clean)
	if len(volume) != 2 || strings.HasPrefix(clean, `\\`) {
		return "", ErrUnsafeTarget
	}
	current := volume + string(filepath.Separator)
	parts := strings.Split(strings.TrimPrefix(clean, current), string(filepath.Separator))
	existing := current
	var missing []string
	for _, part := range parts {
		if part == "" {
			continue
		}
		if len(missing) > 0 {
			missing = append(missing, part)
			continue
		}
		next := filepath.Join(current, part)
		st, err := os.Lstat(next)
		if errors.Is(err, os.ErrNotExist) {
			missing = append(missing, part)
			continue
		}
		if err != nil {
			return "", err
		}
		if txnReparse(st) || !st.IsDir() {
			return "", ErrUnsafeTarget
		}
		current = next
		existing = next
	}
	root, err := os.OpenRoot(existing)
	if err != nil {
		return "", err
	}
	defer root.Close()
	guid, err := txnGUIDRootPath(root)
	if err != nil {
		return "", err
	}
	if len(missing) == 0 {
		return guid, nil
	}
	return filepath.Join(append([]string{guid}, missing...)...), nil
}

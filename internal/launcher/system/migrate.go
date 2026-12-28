// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package system

import (
	"context"
	"errors"
	"runtime"
	"strings"

	"github.com/nerv-base/Oddward/internal/gamedl"
	"github.com/nerv-base/Oddward/internal/gameinstall"

	"github.com/nerv-base/Oddward/internal/launchsettings"
)

var errMigrationBusy = errors.New("请先完成或取消下载、校验、预下载或语音包任务")

// MigrateGame 在后台同步执行。中断后重新选择同一目标可继续，只有返回成功才切换界面路径。
func (b *GameDownloadBackend) MigrateGame(ctx context.Context, source, target string, progress func(done, total int64)) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if b.Settings == nil || b.DB == nil {
		return gameinstall.ErrInvalidState
	}
	for _, root := range []string{source, target} {
		if _, err := downloadDirectory(root, false); err != nil {
			return err
		}
	}
	if err := gameinstall.CheckMigrationRoots(source, target, b.StateRoot); err != nil {
		return err
	}
	if _, err := gameinstall.InspectMigrationRoot(ctx, source); err != nil {
		return err
	}
	settings, err := b.Settings.Load(ctx)
	if err != nil {
		return err
	}
	if settings.GameRoot != "" && !strings.EqualFold(settings.GameRoot, source) {
		return gameinstall.ErrStaleState
	}
	if err := b.guard(ctx, true); err != nil {
		return err
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	for _, root := range []string{source, target} {
		lock, err := acquireDownloadMutation(root)
		if err != nil {
			return err
		}
		defer lock.Close()
	}
	store, err := b.installStore()
	if err != nil {
		return err
	}
	guard := func() error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := b.guard(ctx, true); err != nil {
			return err
		}
		for _, root := range []string{source, target} {
			if err := b.migrationIdle(ctx, store, root); err != nil {
				return err
			}
		}
		return nil
	}
	if err := guard(); err != nil {
		return err
	}
	src, err := acquireDownloadWork(source)
	if err != nil {
		return err
	}
	defer src.Close()
	if err := store.BeginMigration(source, target); err != nil {
		return err
	}
	dst, err := acquireDownloadWork(target)
	if err != nil {
		return err
	}
	defer dst.Close()
	if err := guard(); err != nil {
		return err
	}
	if err := store.CopyMigration(ctx, source, target, b.space, progress, guard); err != nil {
		return err
	}
	if err := guard(); err != nil {
		return err
	}
	// 在设置锁内核对旧值，保留迁移期间修改的其他偏好。取消子上下文可阻止写回过期值。
	saveCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	changed := false
	err = b.Settings.Update(saveCtx, func(s *launchsettings.Settings) {
		if !strings.EqualFold(s.GameRoot, settings.GameRoot) {
			changed = true
			cancel()
			return
		}
		s.GameRoot = target
	})
	if changed {
		return gameinstall.ErrStaleState
	}
	if err != nil {
		return err
	}
	store.FinishMigration(target)
	return nil
}

func (b *GameDownloadBackend) migrationIdle(ctx context.Context, store *gameinstall.Store, root string) error {
	if b.getPlan(root) != nil {
		return errMigrationBusy
	}
	status, err := store.TransactionStatus(ctx, root, downloadWork(root))
	if err != nil {
		return err
	}
	if status.LaunchBlocked || status.Resume || status.Action != "" {
		return gameinstall.ErrRecoveryRequired
	}
	key, err := gameinstall.InstallKey(root)
	if err != nil {
		return err
	}
	if err := b.ensureDownloadTaskRoot(key); err != nil {
		return err
	}
	tasks, err := gamedl.NewStore(b.DB, b.taskRoot(key))
	if err != nil {
		return err
	}
	defer tasks.Close()
	records, err := tasks.List(ctx)
	if err != nil {
		return err
	}
	for _, task := range records {
		if task.InstallKey != key || task.State == gamedl.StateDone || task.State == gamedl.StateStale {
			continue
		}
		// 已提交的资源和语音包也会留有历史暂存行，预下载以独立记录为准。
		if task.State == gamedl.StateStaged && (task.ID == status.TxnID || task.Purpose == "voice-pack" || task.Kind == gamedl.TaskPreloadFiles) {
			continue
		}
		return errMigrationBusy
	}
	preloads, err := b.preloadRecords(ctx, root)
	if err != nil {
		return err
	}
	for _, p := range preloads {
		if p.State != gameinstall.PreloadStale && p.State != gameinstall.PreloadAvailable {
			return errMigrationBusy
		}
	}
	voice := &VoicePackBackend{DB: b.DB}
	pending, err := voice.listUnfinishedVoiceTxns(ctx, key)
	if err != nil {
		return err
	}
	if len(pending) > 0 {
		return errMigrationBusy
	}
	return nil
}

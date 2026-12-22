// SPDX-License-Identifier: GPL-3.0-or-later

package launcher

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"time"

	"github.com/nerv-base/Oddward/internal/launcher/state"
)

type LibraryServices struct {
	ScreenshotFolder  func(context.Context, string) (string, error)
	PickLibraryTarget func(context.Context) (string, error)
	MigrateGame       func(context.Context, string, string, func(int64, int64)) error
	WorldInstall      func(context.Context, string, string, bool, func(int64, int64)) (int64, int64, error)
	GameUsage         func(context.Context, string) ([5]int64, [5]int64, error)
	CheckConnectivity func(context.Context) [4]bool
}

type libraryRuntime struct {
	cancel context.CancelFunc
	out    chan state.Event
	work   sync.WaitGroup
	saving atomic.Int32
}

func (s *Shell) applyLibrary(f state.Effect) {
	if f.Kind == state.StopLibraryTask {
		if s.library.cancel != nil {
			s.library.cancel()
		}
		return
	}
	ctx, cancel := context.WithCancel(s.ctx)
	s.library.cancel = cancel
	services := s.LibraryServices
	out := s.library.out
	s.library.work.Add(1)
	go func() {
		defer s.library.work.Done()
		defer cancel()
		ev := state.Event{Kind: state.LibraryFinished, Token: f.Token}
		var err error
		var last atomic.Int64
		progress := func(done, total int64) {
			now := time.Now().UnixMilli()
			prev := last.Load()
			if now-prev < 125 || !last.CompareAndSwap(prev, now) {
				return
			}
			select {
			case out <- state.Event{Kind: state.LibraryProgress, Token: f.Token, Downloaded: done, Total: total}:
				s.wake()
			default:
			}
		}
		switch {
		case f.Kind == state.PickLibraryTarget:
			ev.Kind = state.LibraryPicked
			if services.PickLibraryTarget == nil {
				err = errors.New("目录选择器不可用")
			} else {
				ev.Path, err = services.PickLibraryTarget(ctx)
			}
		case f.LibraryTask == state.LibraryMigrate && services.MigrateGame != nil:
			if s.library.saving.Load() != 0 {
				err = errors.New("正在保存游戏设置，请稍后重试")
			} else {
				err = services.MigrateGame(ctx, f.Source, f.Path, progress)
			}
		case f.LibraryTask == state.LibraryWorld && services.WorldInstall != nil:
			ev.LibraryResult.Reuse, ev.LibraryResult.Download, err = services.WorldInstall(ctx, f.Source, f.Path, f.Confirmed, progress)
		case f.LibraryTask == state.LibraryScreenshots && services.ScreenshotFolder != nil:
			ev.Path, err = services.ScreenshotFolder(ctx, f.Source)
		case f.LibraryTask == state.LibraryUsage && services.GameUsage != nil:
			ev.LibraryResult.Logical, ev.LibraryResult.Allocated, err = services.GameUsage(ctx, f.Source)
		case f.LibraryTask == state.LibraryProbe && services.CheckConnectivity != nil:
			ev.LibraryResult.Services = services.CheckConnectivity(ctx)
			err = ctx.Err()
		default:
			err = errors.New("当前构建缺少该服务")
		}
		if errors.Is(err, context.Canceled) {
			ev.Message = Localize("操作已取消")
		} else if err != nil {
			ev.Message = state.BriefError(err)
		}
		select {
		case out <- ev:
			s.wake()
		case <-s.ctx.Done():
		}
	}()
}

func (s *Shell) syncLibrary() {
	for {
		select {
		case e := <-s.library.out:
			s.Dispatch(e)
		default:
			return
		}
	}
}

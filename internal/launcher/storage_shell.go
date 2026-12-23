// SPDX-License-Identifier: GPL-3.0-or-later

package launcher

import (
	"context"

	"github.com/nerv-base/Oddward/internal/launcher/state"
)

func (s *Shell) applyStorageEffect(f state.Effect) bool {
	switch f.Kind {
	case state.EffectStorageScan:
		s.beginStorageScan(f.Token)
	case state.EffectStorageClear:
		s.beginStorageClear(f.Token, f.StorageKind)
	default:
		return false
	}
	return true
}

func (s *Shell) beginStorageScan(token uint64) {
	if s.StorageBackend == nil {
		s.Dispatch(state.Event{Kind: state.StorageScanFailed, Token: token, Message: Localize("当前环境不支持存储统计")})
		return
	}
	backend, ctx, wake := s.StorageBackend, s.ctx, s.wake
	go func() {
		usage, err := backend.Scan(ctx)
		if ctx.Err() != nil {
			return
		}
		ev := state.Event{Kind: state.StorageScanned, Token: token, Storage: state.StoragePayload{Usage: usage}}
		if err != nil {
			ev = state.Event{Kind: state.StorageScanFailed, Token: token, Message: state.BriefError(err)}
		}
		s.postStorage(ctx, wake, ev)
	}()
}

func (s *Shell) beginStorageClear(token uint64, kind state.StorageCacheKind) {
	if s.StorageBackend == nil {
		s.Dispatch(state.Event{Kind: state.StorageClearFailed, Token: token, Message: Localize("当前环境不支持缓存清理")})
		return
	}
	backend, ctx, wake := s.StorageBackend, s.ctx, s.wake
	go func() {
		freed, after, hasAfter, err := backend.Clear(ctx, kind)
		if ctx.Err() != nil {
			return
		}
		ev := state.Event{
			Kind:  state.StorageCleared,
			Token: token,
			Storage: state.StoragePayload{
				Kind:       kind,
				Usage:      after,
				FreedBytes: freed,
				HasUsage:   hasAfter,
			},
		}
		if err != nil {
			ev = state.Event{
				Kind:    state.StorageClearFailed,
				Token:   token,
				Message: state.BriefError(err),
				Storage: state.StoragePayload{
					Kind:       kind,
					Usage:      after,
					FreedBytes: freed,
					HasUsage:   hasAfter,
				},
			}
		}
		s.postStorage(ctx, wake, ev)
	}()
}

func (s *Shell) postStorage(ctx context.Context, wake func(), ev state.Event) {
	if ctx.Err() != nil || s.storageOut == nil {
		return
	}
	select {
	case s.storageOut <- ev:
		if wake != nil {
			wake()
		}
	case <-ctx.Done():
	}
}

func (s *Shell) syncStorage() {
	for s.storageOut != nil {
		select {
		case ev := <-s.storageOut:
			if (ev.Kind == state.StorageCleared || (ev.Kind == state.StorageClearFailed && ev.Storage.FreedBytes > 0)) &&
				(ev.Storage.Kind == state.StorageCacheIcons || ev.Storage.Kind == state.StorageCacheAll) {
				s.clearWishIconMemoryCache()
			}
			s.Dispatch(ev)
		default:
			goto done
		}
	}
done:
	if s.StorageBackend == nil {
		return
	}
	if s.Model.Page == state.LauncherSettings && s.Model.SettingsSection == state.SettingsFiles &&
		!s.Model.Storage.Loaded && s.Model.Storage.Phase == state.StorageIdle {
		s.Dispatch(state.Event{Kind: state.StorageScanRequested})
	}
}

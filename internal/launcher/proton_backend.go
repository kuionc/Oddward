// SPDX-License-Identifier: GPL-3.0-or-later

package launcher

import (
	"context"
	"time"

	"github.com/nerv-base/Oddward/internal/launcher/state"
)

const accountBackendProbeTimeout = 3 * time.Second

// ProtonSettingsBackend persists Linux Proton launch settings and detects the
// locally installed Proton and wrapper capabilities. It is nil on Windows.
type ProtonSettingsBackend interface {
	SaveProtonSettings(ctx context.Context, settings state.ProtonSettings) error
	DetectProton(ctx context.Context) (state.ProtonDetection, error)
}

// AccountStorageBackend persists and probes the Linux-only account master-key
// backend selection. It is nil on non-Linux platforms.
type AccountStorageBackend interface {
	SaveAccountStorage(ctx context.Context, backend string) error
	DetectAccountStorage(ctx context.Context) (state.AccountBackendStatus, error)
}

func (s *Shell) applyProtonEffect(f state.Effect) bool {
	switch f.Kind {
	case state.EffectSaveProtonSettings:
		backend, token, settings := s.ProtonBackend, f.Token, f.ProtonSettings
		if backend == nil {
			s.Dispatch(state.Event{Kind: state.ProtonSettingsSaveFailed, Token: token, Message: Localize("当前平台不支持 Proton 设置")})
			return true
		}
		s.startWork(s.workOut, func(ctx context.Context) state.Event {
			if err := backend.SaveProtonSettings(ctx, settings); err != nil {
				return state.Event{Kind: state.ProtonSettingsSaveFailed, Token: token, Message: err.Error()}
			}
			return state.Event{Kind: state.ProtonSettingsSaved, Token: token, ProtonSettings: settings}
		})
		return true
	case state.EffectDetectProtonSettings:
		backend, token := s.ProtonBackend, f.Token
		if backend == nil {
			s.Dispatch(state.Event{Kind: state.ProtonSettingsDetectFailed, Token: token, Message: Localize("当前平台不支持 Proton 设置")})
			return true
		}
		s.startWork(s.workOut, func(ctx context.Context) state.Event {
			detection, err := backend.DetectProton(ctx)
			if err != nil {
				return state.Event{Kind: state.ProtonSettingsDetectFailed, Token: token, Message: err.Error()}
			}
			return state.Event{Kind: state.ProtonSettingsDetected, Token: token, ProtonDetection: detection}
		})
		return true
	case state.EffectSaveAccountBackend:
		backend, token, choice := s.AccountStorageBackend, f.Token, f.AccountBackend
		if backend == nil {
			s.Dispatch(state.Event{Kind: state.AccountBackendSaveFailed, Token: token, Message: Localize("当前平台不支持账号存储设置")})
			return true
		}
		s.cancelAccountDetect()
		s.startWork(s.workOut, func(ctx context.Context) state.Event {
			if err := backend.SaveAccountStorage(ctx, choice); err != nil {
				return state.Event{Kind: state.AccountBackendSaveFailed, Token: token, Message: err.Error()}
			}
			return state.Event{Kind: state.AccountBackendSaved, Token: token, AccountBackend: choice}
		})
		return true
	case state.EffectDetectAccountBackend:
		backend, token := s.AccountStorageBackend, f.Token
		if backend == nil {
			s.Dispatch(state.Event{Kind: state.AccountBackendDetectFailed, Token: token, Message: Localize("当前平台不支持账号存储设置")})
			return true
		}
		probeCtx, cancel := context.WithTimeout(s.ctx, accountBackendProbeTimeout)
		s.setAccountDetectCancel(cancel)
		go func() {
			status, err := backend.DetectAccountStorage(probeCtx)
			var ev state.Event
			if err != nil {
				ev = state.Event{Kind: state.AccountBackendDetectFailed, Token: token, Message: err.Error()}
			} else {
				ev = state.Event{Kind: state.AccountBackendDetected, Token: token, AccountStorage: status}
			}
			select {
			case s.workOut <- ev:
				if wake := s.wake; wake != nil && s.ctx.Err() == nil {
					wake()
				}
			case <-s.ctx.Done():
			}
			cancel()
		}()
		return true
	default:
		return false
	}
}

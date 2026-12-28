// SPDX-License-Identifier: GPL-3.0-or-later

package launcher

import (
	"context"

	"github.com/nerv-base/Oddward/internal/launcher/state"
)

// ProtonSettingsBackend persists Linux Proton launch settings and detects the
// locally installed Proton and wrapper capabilities. It is nil on Windows.
type ProtonSettingsBackend interface {
	SaveProtonSettings(ctx context.Context, settings state.ProtonSettings) error
	DetectProton(ctx context.Context) (state.ProtonDetection, error)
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
	default:
		return false
	}
}

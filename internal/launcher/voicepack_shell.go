// SPDX-License-Identifier: GPL-3.0-or-later

package launcher

import (
	"context"
	"sync"

	"github.com/nerv-base/Oddward/internal/launcher/state"
)

type voicePackWork struct {
	out      chan state.Event
	progress chan state.Event
	mu       sync.Mutex
	cancel   context.CancelFunc
	done     <-chan struct{}
}

func (s *Shell) initVoicePackWork() {
	if s.voicepack.out == nil {
		s.voicepack.out = make(chan state.Event, 8)
		s.voicepack.progress = make(chan state.Event, 1)
	}
}

func (s *Shell) cancelVoicePackWorker() {
	s.voicepack.mu.Lock()
	cancel := s.voicepack.cancel
	s.voicepack.cancel = nil
	s.voicepack.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (s *Shell) applyVoicePackEffect(f state.Effect) bool {
	switch f.Kind {
	case state.EffectVoicePackLoad:
		s.initVoicePackWork()
		s.startVoicePackLoad(f.Token, f.Path)
	case state.EffectVoicePackDownload:
		s.initVoicePackWork()
		s.startVoicePackDownload(f.Token, f.Path, f.VoicePack.Language, f.VoicePack.SwitchAfter)
	case state.EffectVoicePackSwitch:
		s.initVoicePackWork()
		s.startVoicePackSwitch(f.Token, f.Path, f.VoicePack.Language)
	case state.EffectVoicePackPause, state.EffectVoicePackCancel:
		s.cancelVoicePackWorker()
	default:
		return false
	}
	return true
}

func (s *Shell) postVoicePack(ev state.Event, reliable bool) {
	if ev.Kind == 0 || s.ctx.Err() != nil {
		return
	}
	if reliable {
		select {
		case s.voicepack.out <- ev:
		case <-s.ctx.Done():
			return
		}
	} else {
		select {
		case <-s.voicepack.progress:
		default:
		}
		select {
		case s.voicepack.progress <- ev:
		default:
		}
	}
	if s.ctx.Err() == nil {
		s.wake()
	}
}

func (s *Shell) startVoicePackLoad(token uint64, root string) {
	if s.VoicePackBackend == nil {
		s.Dispatch(state.Event{Kind: state.VoicePackLoadFailed, Token: token, Message: "语音包服务不可用"})
		return
	}
	backend, lifetime := s.VoicePackBackend, s.ctx
	go func() {
		snap, err := backend.Load(lifetime, root)
		if lifetime.Err() != nil {
			return
		}
		// Load 即使返回 CatalogError 也同时返回快照（含设置与进程状态），供界面展示具体原因。
		if snap.CatalogError != "" || err == nil {
			s.postVoicePack(state.Event{
				Kind:      state.VoicePackLoaded,
				Token:     token,
				VoicePack: state.VoicePackPayload{Snapshot: snap, HasSnapshot: true},
			}, true)
			return
		}
		s.postVoicePack(state.Event{
			Kind:    state.VoicePackLoadFailed,
			Token:   token,
			Message: state.BriefError(err),
		}, true)
	}()
}

func (s *Shell) startVoicePackDownload(token uint64, root, lang string, switchAfter bool) {
	if s.VoicePackBackend == nil {
		s.Dispatch(state.Event{Kind: state.VoicePackFailed, Token: token, Message: "语音包服务不可用"})
		return
	}
	s.cancelVoicePackWorker()
	ctx, cancel := context.WithCancel(s.ctx)
	s.voicepack.mu.Lock()
	prev := s.voicepack.done
	done := make(chan struct{})
	s.voicepack.cancel = cancel
	s.voicepack.done = done
	s.voicepack.mu.Unlock()

	backend := s.VoicePackBackend
	go func() {
		defer close(done)
		defer cancel()
		if prev != nil {
			select {
			case <-prev:
			case <-ctx.Done():
				return
			}
		}
		if ctx.Err() != nil {
			return
		}
		snap, err := backend.Download(ctx, root, lang, switchAfter, func(pr VoicePackProgress) {
			if ctx.Err() != nil {
				return
			}
			s.postVoicePack(state.Event{
				Kind:  state.VoicePackProgressEvent,
				Token: token,
				VoicePack: state.VoicePackPayload{
					Language:   pr.Language,
					Phase:      pr.Phase,
					Downloaded: pr.Downloaded,
					Total:      pr.Total,
					Rate:       pr.Rate,
					ETASecs:    pr.ETASecs,
				},
			}, false)
		})
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			s.postVoicePack(state.Event{
				Kind:    state.VoicePackFailed,
				Token:   token,
				Message: err.Error(),
				VoicePack: state.VoicePackPayload{
					Snapshot:    snap,
					HasSnapshot: true,
				},
			}, true)
			return
		}
		msg := "语音包已下载并校验完成。"
		if switchAfter {
			msg = "语音包已下载并切换完成。"
		}
		s.postVoicePack(state.Event{
			Kind:    state.VoicePackCompleted,
			Token:   token,
			Message: msg,
			VoicePack: state.VoicePackPayload{
				Snapshot:    snap,
				HasSnapshot: true,
			},
		}, true)
	}()
}

func (s *Shell) startVoicePackSwitch(token uint64, root, lang string) {
	if s.VoicePackBackend == nil {
		s.Dispatch(state.Event{Kind: state.VoicePackFailed, Token: token, Message: "语音包服务不可用"})
		return
	}
	s.cancelVoicePackWorker()
	ctx, cancel := context.WithCancel(s.ctx)
	s.voicepack.mu.Lock()
	prev := s.voicepack.done
	done := make(chan struct{})
	s.voicepack.cancel = cancel
	s.voicepack.done = done
	s.voicepack.mu.Unlock()

	backend := s.VoicePackBackend
	go func() {
		defer close(done)
		defer cancel()
		if prev != nil {
			select {
			case <-prev:
			case <-ctx.Done():
				return
			}
		}
		if ctx.Err() != nil {
			return
		}
		snap, err := backend.Switch(ctx, root, lang)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			s.postVoicePack(state.Event{
				Kind:    state.VoicePackFailed,
				Token:   token,
				Message: err.Error(),
				VoicePack: state.VoicePackPayload{
					Snapshot:    snap,
					HasSnapshot: true,
				},
			}, true)
			return
		}
		s.postVoicePack(state.Event{
			Kind:    state.VoicePackCompleted,
			Token:   token,
			Message: "语音语言已切换，下次启动游戏生效。",
			VoicePack: state.VoicePackPayload{
				Snapshot:    snap,
				HasSnapshot: true,
			},
		}, true)
	}()
}

func (s *Shell) syncVoicePack() {
	if s.voicepack.out != nil {
		for {
			select {
			case ev := <-s.voicepack.progress:
				s.Dispatch(ev)
			case ev := <-s.voicepack.out:
				s.Dispatch(ev)
			default:
				goto drained
			}
		}
	}
drained:
	if s.VoicePackBackend == nil {
		return
	}
	root := s.Model.Managed.Root
	if s.Model.Overlay == state.GameSettings && root != "" &&
		(!s.Model.VoicePack.Loaded || s.Model.VoicePack.Root != root) &&
		!s.Model.VoicePack.Loading && !s.Model.VoicePack.Busy && s.Model.VoicePack.Error == "" {
		s.Dispatch(state.Event{Kind: state.VoicePackLoad, Path: root})
	}
}

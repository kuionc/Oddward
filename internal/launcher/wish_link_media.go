// SPDX-License-Identifier: GPL-3.0-or-later
package launcher

import (
	"context"
	"errors"
	"fmt"
	"github.com/nerv-base/Oddward/internal/gacha"
	"github.com/nerv-base/Oddward/internal/launcher/state"
	"sort"
	"sync/atomic"
)

type wishLinkMedia struct {
	phone, code            string
	roles                  []WishLinkRole
	out                    chan wishLinkResult
	prefOut                chan state.Event
	cancel                 context.CancelFunc
	statusPending, wasWish bool
	wasGeneralSettings     bool
	keepaliveStarted       bool
	autoRecoverBusy        bool
	keepaliveBusy          bool
	stateDirty             atomic.Bool
	status                 string
}
type wishLinkResult struct {
	effect state.Effect
	status *WishLinkStatus
	roles  []WishLinkRole
	report WishImportReport
	err    error
}

func (s *Shell) applyWishLinkEffect(f state.Effect) bool {
	if f.Kind == state.TajiduoSaveAutoRecover || f.Kind == state.TajiduoSaveKeepalive {
		// Persisted by one serialized worker per switch in syncWishLink so rapid
		// clicks settle in order and never cancel an active fetch or link flow.
		s.wake()
		return true
	}
	if f.Kind < state.TajiduoSendSMS || f.Kind > state.WishFetch {
		return false
	}
	if s.wishLink.cancel != nil {
		s.wishLink.cancel()
		s.wishLink.cancel = nil
	}
	ctx, cancel := context.WithCancel(s.ctx)
	s.wishLink.cancel = cancel
	backend, out, wake := s.WishLinkBackend, s.wishLink.out, s.wake
	phone, code := s.wishLink.phone, s.wishLink.code
	if f.Kind == state.TajiduoLogin {
		s.wishLink.code = ""
		s.syncFormSignals()
	}
	if f.Kind == state.TajiduoCancel {
		s.wishLink.phone, s.wishLink.code = "", ""
		s.wishLink.roles = nil
		s.syncFormSignals()
	}
	s.wishLink.status = ""
	go func() {
		defer cancel()
		r := wishLinkResult{effect: f}
		if backend == nil {
			r.err = WishLinkError{Kind: state.WishLinkAccountUnreadable}
		} else {
			switch f.Kind {
			case state.TajiduoSendSMS:
				r.err = backend.SendSMS(ctx, f.Path, phone)
			case state.TajiduoLogin:
				r.err = backend.Login(ctx, f.Path, phone, code)
			case state.TajiduoLoginSaved:
				r.err = backend.LoginSaved(ctx, f.Path)
			case state.TajiduoRoles:
				r.roles, r.err = backend.Roles(ctx, f.Path)
			case state.TajiduoBindRole:
				r.err = backend.Bind(ctx, f.Path, f.RoleID)
			case state.TajiduoComplete:
				r.err = backend.Complete(ctx, f.Path, f.RoleID)
			case state.TajiduoCancel:
				r.err = backend.Cancel(ctx, f.Path)
			case state.TajiduoUnlink:
				r.err = backend.Unlink(ctx, f.Path)
			case state.WishFetch:
				r.report, r.err = backend.Fetch(ctx, f.Path, f.RoleID)
			}
		}
		if ctx.Err() != nil || errors.Is(r.err, context.Canceled) {
			return
		}
		select {
		case out <- r:
			if wake != nil && ctx.Err() == nil {
				wake()
			}
		case <-ctx.Done():
		}
	}()
	return true
}
func (s *Shell) beginWishLinkStatus() {
	if s.WishLinkBackend == nil || s.wishLink.statusPending || s.Model.HomeAccounts.Saving {
		return
	}
	s.wishLink.statusPending = true
	backend, ctx, out, wake, token := s.WishLinkBackend, s.ctx, s.wishLink.out, s.wake, s.Model.Wish.Link.Token
	go func() {
		status, err := backend.Status(ctx)
		if ctx.Err() != nil {
			return
		}
		r := wishLinkResult{effect: state.Effect{Token: token}, status: &status, err: err}
		select {
		case out <- r:
			if wake != nil && ctx.Err() == nil {
				wake()
			}
		case <-ctx.Done():
		}
	}()
}
func (s *Shell) pumpTajiduoSessionPrefs() {
	if s.Model.Closed || s.wishLink.prefOut == nil {
		return
	}
	l := s.Model.Wish.Link
	if !l.CanConfigureSession() {
		return
	}
	writePref := func(busy *bool, want, saved bool, token uint64, savedKind state.EventKind, call func(context.Context, string, bool) error) {
		if *busy || want == saved {
			return
		}
		accountID := l.AccountID
		if s.TajiduoSessionBackend == nil {
			s.Dispatch(state.Event{
				Kind: savedKind, Token: token, WishAccountID: accountID,
				Enabled: saved, WishLinkFailure: state.WishLinkStorage,
			})
			return
		}
		*busy = true
		ctx, out, wake := s.ctx, s.wishLink.prefOut, s.wake
		go func() {
			event := state.Event{Kind: savedKind, Token: token, WishAccountID: accountID, Enabled: want}
			if err := call(ctx, accountID, want); err != nil {
				event.Enabled = saved
				event.WishLinkFailure = wishLinkErrorKind(err)
			}
			if ctx.Err() != nil {
				return
			}
			select {
			case out <- event:
				if wake != nil && ctx.Err() == nil {
					wake()
				}
			case <-ctx.Done():
			}
		}()
	}
	writePref(&s.wishLink.autoRecoverBusy, l.AutoRecover, l.AutoRecoverSaved, l.AutoRecoverToken, state.WishLinkAutoRecoverSaved, func(ctx context.Context, id string, enabled bool) error {
		return s.TajiduoSessionBackend.SetAutoRecover(ctx, id, enabled)
	})
	writePref(&s.wishLink.keepaliveBusy, l.Keepalive, l.KeepaliveSaved, l.KeepaliveToken, state.WishLinkKeepaliveSaved, func(ctx context.Context, id string, enabled bool) error {
		return s.TajiduoSessionBackend.SetKeepalive(ctx, id, enabled)
	})
}

func (s *Shell) syncWishLink() {
	for s.wishLink.prefOut != nil {
		select {
		case ev := <-s.wishLink.prefOut:
			switch ev.Kind {
			case state.WishLinkAutoRecoverSaved:
				s.wishLink.autoRecoverBusy = false
			case state.WishLinkKeepaliveSaved:
				s.wishLink.keepaliveBusy = false
			}
			s.Dispatch(ev)
			continue
		default:
		}
		break
	}
	for {
		select {
		case r := <-s.wishLink.out:
			if r.status != nil {
				s.wishLink.statusPending = false
				if r.err == nil && r.effect.Token == s.Model.Wish.Link.Token {
					s.Dispatch(state.Event{
						Kind:            state.WishLinkStatus,
						WishAccountID:   r.status.AccountID,
						WishRoleID:      r.status.RoleID,
						WishLinked:      r.status.Linked,
						WishRelink:      r.status.NeedsRelink,
						WishAutoRecover: r.status.AutoRecover,
						WishKeepalive:   r.status.Keepalive,
					})
				}
				continue
			}
			if s.Model.Closed || r.effect.Token != s.Model.Wish.Link.Token {
				continue
			}
			if r.effect.Kind == state.TajiduoCancel {
				continue
			}
			e := state.Event{Token: r.effect.Token, WishRoleID: r.effect.RoleID, Now: s.now}
			if r.err != nil {
				e.Kind, e.WishLinkFailure = state.WishLinkFailed, wishLinkErrorKind(r.err)
				if e.WishLinkFailure == state.WishLinkAuth {
					s.wishLink.phone, s.wishLink.code = "", ""
					s.wishLink.roles = nil
				}
			} else {
				switch r.effect.Kind {
				case state.TajiduoSendSMS:
					e.Kind = state.WishLinkSMSDone
				case state.TajiduoLogin, state.TajiduoLoginSaved:
					e.Kind = state.WishLinkLoginDone
				case state.TajiduoRoles:
					s.wishLink.roles = r.roles
					e.Kind = state.WishLinkRolesDone
				case state.TajiduoBindRole:
					e.Kind = state.WishLinkBound
				case state.TajiduoComplete:
					e.Kind = state.WishLinkCompleted
					s.wishLink.phone, s.wishLink.code = "", ""
					s.wishLink.roles = nil
					s.wishLink.status = Localize("已关联塔吉多，点击更新记录获取最近约 6 个月的 S 记录")
				case state.TajiduoUnlink:
					e.Kind = state.WishLinkUnlinked
					s.wishLink.status = Localize("已解除关联，本地档案已保留")
				case state.WishFetch:
					e.Kind = state.WishFetchDone
					e.WishRoleID = r.report.Archive.RoleID
					e.WishNewCount, e.WishOutside, e.WishConflicts = r.report.Report.Added, r.report.Report.Missing, r.report.Report.Conflicts
					s.wish.archive, s.wish.stats = r.report.Archive, gacha.Statistics(r.report.Archive)
					if !containsWishRole(s.wish.roles, e.WishRoleID) {
						s.wish.roles = append(s.wish.roles, e.WishRoleID)
						sort.Strings(s.wish.roles)
					}
					s.wishLink.status = fmt.Sprintf(Localize("更新完成 · 新增 %d 条"), r.report.Report.Added)
				}
			}
			s.Dispatch(e)
		default:
			if !s.wishLink.keepaliveStarted && s.TajiduoSessionBackend != nil && s.Model.NormalMode && !s.Model.DemoPaused && !s.Model.Closed {
				s.wishLink.keepaliveStarted = true
				ctx, wake := s.ctx, s.wake
				s.TajiduoSessionBackend.SetOnStateChange(func() {
					s.wishLink.stateDirty.Store(true)
					if wake != nil && ctx.Err() == nil {
						wake()
					}
				})
				s.TajiduoSessionBackend.StartKeepalive()
			}
			if s.wishLink.stateDirty.Swap(false) {
				s.beginWishLinkStatus()
				if s.CheckInBackend != nil && s.Model.CheckIn.Loaded {
					s.Dispatch(state.Event{Kind: state.CheckInStateRequested, Check: state.CheckInPayload{Enabled: false}})
				}
			}
			onWish := s.Model.Page == state.WishAnalysis
			onGeneral := s.Model.Page == state.LauncherSettings && s.Model.SettingsSection == state.SettingsGeneral
			if (onWish && !s.wishLink.wasWish) || (onGeneral && !s.wishLink.wasGeneralSettings) {
				s.beginWishLinkStatus()
			}
			s.wishLink.wasWish = onWish
			s.wishLink.wasGeneralSettings = onGeneral
			s.pumpTajiduoSessionPrefs()
			return
		}
	}
}
func (s *Shell) wishTajiduoProjection() wishTajiduo {
	l := s.Model.Wish.Link
	status := s.wishLink.status
	if l.Failure != state.WishLinkFailureNone {
		status = wishLinkFailureText(l.Failure)
	}
	mismatch := l.RoleID != "" && s.wish.archive.RoleID != "" && l.RoleID != s.wish.archive.RoleID
	if mismatch {
		status = Localize("当前档案不是塔吉多绑定的角色，请先选择绑定角色")
	}
	return wishTajiduo{
		Linkable: l.AccountID != "", Linked: l.Phase == state.WishLinked, NeedsRelink: l.Phase == state.WishNeedsRelink,
		Fetching: l.Fetch == state.WishFetching, Cooldown: state.WishLinkCooldown(l.CooldownUntil, s.now), RoleID: l.RoleID, RoleMismatch: mismatch,
		Status: status, StatusWarn: l.Failure != state.WishLinkFailureNone || l.Phase == state.WishNeedsRelink || mismatch,
		OnUpdate: func() {
			kind := state.WishFetchRequest
			if l.Phase != state.WishLinked {
				kind = state.WishLinkStart
				s.wishLink.phone, s.wishLink.code = "", ""
				s.wishLink.roles = nil
				s.syncFormSignals()
			}
			s.Dispatch(state.Event{Kind: kind, Now: s.now})
		},
		OnUnlink: func() { s.Dispatch(state.Event{Kind: state.WishLinkUnlink}) },
	}
}

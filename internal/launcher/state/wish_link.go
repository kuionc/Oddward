// SPDX-License-Identifier: GPL-3.0-or-later
package state

import "time"

type WishLinkPhase uint8

const (
	WishLinkNone WishLinkPhase = iota
	WishLinking
	WishLinked
	WishNeedsRelink
)

type WishLinkStep uint8

const (
	WishLinkNotice WishLinkStep = iota
	WishLinkPhone
	WishLinkRole
)

type WishLinkFailure uint8

const (
	WishLinkFailureNone WishLinkFailure = iota
	WishLinkNetwork
	WishLinkAuth
	WishLinkProtocol
	WishLinkChallenge
	WishLinkMismatch
	WishLinkStorage
	WishLinkAccountUnreadable
	WishLinkNoRole
	WishLinkInvalid
	WishLinkRoleMismatch
	WishLinkGameCredential
)

type WishFetchPhase uint8

const (
	WishFetchIdle WishFetchPhase = iota
	WishFetching
	WishFetchFailed
)

// WishLinkState holds public identity and flow data only.
type WishLinkState struct {
	AccountID               string
	RoleID                  string
	Phase                   WishLinkPhase
	ReturnPhase             WishLinkPhase
	Step                    WishLinkStep
	Agreed, Busy, CodeSent  bool
	Token                   uint64
	Failure                 WishLinkFailure
	Fetch                   WishFetchPhase
	CooldownUntil, SMSUntil time.Time
	AutoRecover             bool
	AutoRecoverSaved        bool
	AutoRecoverError        bool
	AutoRecoverToken        uint64
	Keepalive               bool
	KeepaliveSaved          bool
	KeepaliveError          bool
	KeepaliveToken          uint64
}

const (
	WishLinkStart EventKind = 70 + iota
	WishLinkAgree
	WishLinkContinue
	WishLinkUseSaved
	WishLinkCancel
	WishLinkSendSMS
	WishLinkSMSDone
	WishLinkSubmit
	WishLinkLoginDone
	WishLinkRolesDone
	WishLinkBind
	WishLinkBound
	WishLinkSelectBound
	WishLinkCompleted
	WishLinkFailed
	WishLinkUnlink
	WishLinkUnlinked
	WishFetchRequest
	WishFetchDone
	WishLinkStatus
	WishLinkAutoRecoverToggle
	WishLinkAutoRecoverSaved
	WishLinkKeepaliveToggle
	WishLinkKeepaliveSaved
)
const (
	TajiduoSendSMS EffectKind = 70 + iota
	TajiduoLogin
	TajiduoLoginSaved
	TajiduoRoles
	TajiduoBindRole
	TajiduoComplete
	TajiduoCancel
	TajiduoUnlink
	WishFetch
	TajiduoSaveAutoRecover
	TajiduoSaveKeepalive
)

// CanConfigureSession reports whether the active account holds an intact
// Tajiduo link whose opt-in session preferences can be configured.
func (l WishLinkState) CanConfigureSession() bool {
	return l.AccountID != "" && (l.Phase == WishLinked || (l.Phase == WishNeedsRelink && l.RoleID != ""))
}

func WishLinkCooldown(until, now time.Time) int {
	left := until.Sub(now)
	if left <= 0 {
		return 0
	}
	return int((left + time.Second - 1) / time.Second)
}
func reduceWishLink(m Model, e Event) (Model, []Effect, bool) {
	if e.Kind < WishLinkStart || e.Kind > WishLinkKeepaliveSaved {
		return m, nil, false
	}
	if m.Closed {
		return m, nil, true
	}
	l := &m.Wish.Link
	if e.Kind == WishLinkStatus {
		if l.Busy || l.Phase == WishLinking || l.Fetch == WishFetching {
			return m, nil, true
		}
		if l.AccountID != e.WishAccountID {
			*l = WishLinkState{
				Token:            l.Token + 1,
				AutoRecoverToken: l.AutoRecoverToken + 1,
				KeepaliveToken:   l.KeepaliveToken + 1,
			}
		}
		l.AccountID, l.RoleID = e.WishAccountID, e.WishRoleID
		l.Phase = WishLinkNone
		if e.WishLinked {
			l.Phase = WishLinked
		}
		if e.WishRelink {
			l.Phase = WishNeedsRelink
		}
		if !l.CanConfigureSession() {
			l.AutoRecover, l.AutoRecoverSaved, l.AutoRecoverError = false, false, false
			l.Keepalive, l.KeepaliveSaved, l.KeepaliveError = false, false, false
		} else {
			pendingAuto := l.AutoRecover != l.AutoRecoverSaved
			l.AutoRecoverSaved = e.WishAutoRecover
			if !pendingAuto {
				l.AutoRecover = e.WishAutoRecover
				l.AutoRecoverError = false
			}
			pendingKeep := l.Keepalive != l.KeepaliveSaved
			l.KeepaliveSaved = e.WishKeepalive
			if !pendingKeep {
				l.Keepalive = e.WishKeepalive
				l.KeepaliveError = false
			}
		}
		return m, nil, true
	}
	if l.AccountID == "" {
		return m, nil, true
	}
	start := func(kind EffectKind, role string) (Model, []Effect, bool) {
		l.Token++
		l.Busy = true
		l.Failure = WishLinkFailureNone
		return m, []Effect{{Kind: kind, Token: l.Token, Path: l.AccountID, RoleID: role}}, true
	}
	switch e.Kind {
	case WishLinkStart:
		if m.Page == WishAnalysis && m.Overlay == NoOverlay && !l.Busy && !m.Wish.Busy && l.Fetch != WishFetching && m.Wish.Confirm.Kind == WishConfirmNone {
			l.Token++
			l.ReturnPhase = l.Phase
			l.Phase, l.Step, l.Agreed, l.CodeSent, l.Failure = WishLinking, WishLinkNotice, false, false, WishLinkFailureNone
		}
	case WishLinkAgree:
		if l.Phase == WishLinking && l.Step == WishLinkNotice {
			l.Agreed = e.Enabled
		}
	case WishLinkContinue:
		if l.Phase == WishLinking && l.Step == WishLinkNotice && l.Agreed {
			l.Step, l.Failure = WishLinkPhone, WishLinkFailureNone
		}
	case WishLinkUseSaved:
		if l.Phase == WishLinking && l.Step == WishLinkNotice && !l.Busy && l.Agreed {
			return start(TajiduoLoginSaved, "")
		}
	case WishLinkCancel:
		if l.Phase == WishLinking {
			l.Token++
			l.Phase, l.Busy, l.Agreed = l.ReturnPhase, false, false
			return m, []Effect{{Kind: TajiduoCancel, Token: l.Token, Path: l.AccountID}}, true
		}
	case WishLinkSendSMS:
		if l.Phase == WishLinking && l.Step == WishLinkPhone && !l.Busy && WishLinkCooldown(l.SMSUntil, e.Now) == 0 {
			l.SMSUntil = e.Now.Add(time.Minute)
			return start(TajiduoSendSMS, "")
		}
	case WishLinkSubmit:
		if l.Phase == WishLinking && l.Step == WishLinkPhone && !l.Busy {
			return start(TajiduoLogin, "")
		}
	case WishLinkSMSDone, WishLinkLoginDone, WishLinkRolesDone, WishLinkBound, WishLinkCompleted, WishLinkFailed, WishLinkUnlinked, WishFetchDone:
		if e.Token != l.Token || !l.Busy {
			return m, nil, true
		}
		l.Busy = false
		switch e.Kind {
		case WishLinkSMSDone:
			l.CodeSent = true
		case WishLinkLoginDone:
			l.Step = WishLinkRole
			return start(TajiduoRoles, "")
		case WishLinkRolesDone:
			l.Step = WishLinkRole
		case WishLinkBound:
			return start(TajiduoComplete, e.WishRoleID)
		case WishLinkCompleted:
			l.Phase, l.Failure, l.RoleID = WishLinked, WishLinkFailureNone, e.WishRoleID
		case WishLinkUnlinked:
			l.Phase, l.Failure, l.RoleID = WishLinkNone, WishLinkFailureNone, ""
			l.AutoRecover, l.AutoRecoverSaved, l.AutoRecoverError = false, false, false
			l.Keepalive, l.KeepaliveSaved, l.KeepaliveError = false, false, false
			l.AutoRecoverToken++
			l.KeepaliveToken++
			if a := m.alertSlot(l.AccountID); a != nil && a.Percent > 0 {
				*a = EnergyAlert{}
				return m, []Effect{{Kind: PersistStation}}, true
			}
		case WishFetchDone:
			l.Fetch, l.Failure, l.RoleID = WishFetchIdle, WishLinkFailureNone, e.WishRoleID
			m.Wish.RoleID, m.Wish.Phase = e.WishRoleID, WishReady
			m.Wish.ImportReported = true
			m.Wish.NewCount, m.Wish.Outside, m.Wish.Conflicts = e.WishNewCount, e.WishOutside, e.WishConflicts
		case WishLinkFailed:
			l.Failure = e.WishLinkFailure
			if l.Fetch == WishFetching {
				l.Fetch = WishFetchFailed
			}
			if e.WishLinkFailure == WishLinkAuth && l.Phase != WishLinking {
				l.Phase = WishNeedsRelink
			}
		}
	case WishLinkBind, WishLinkSelectBound:
		if l.Phase == WishLinking && l.Step == WishLinkRole && !l.Busy && e.WishRoleID != "" {
			if e.Kind == WishLinkBind {
				return start(TajiduoBindRole, e.WishRoleID)
			}
			return start(TajiduoComplete, e.WishRoleID)
		}
	case WishFetchRequest:
		if m.Page == WishAnalysis && m.Overlay == NoOverlay && l.Phase == WishLinked && !l.Busy && l.Fetch != WishFetching && !m.Wish.Busy && m.Wish.Confirm.Kind == WishConfirmNone && WishLinkCooldown(l.CooldownUntil, e.Now) == 0 {
			role := m.Wish.RoleID
			if role == "" {
				role = l.RoleID
			}
			l.Fetch = WishFetching
			l.CooldownUntil = e.Now.Add(time.Minute)
			return start(WishFetch, role)
		}
	case WishLinkUnlink:
		if l.Phase != WishLinkNone && !l.Busy && m.Wish.Confirm.Kind == WishConfirmNone {
			m.Wish.Confirm = WishConfirmation{Kind: WishConfirmUnlink}
		}
	case WishLinkAutoRecoverToggle:
		if !l.CanConfigureSession() || l.AutoRecover == e.Enabled {
			return m, nil, true
		}
		l.AutoRecoverToken++
		l.AutoRecover = e.Enabled
		l.AutoRecoverError = false
		return m, []Effect{{Kind: TajiduoSaveAutoRecover, Token: l.AutoRecoverToken, Path: l.AccountID, Enabled: e.Enabled}}, true
	case WishLinkAutoRecoverSaved:
		if e.Token == 0 || (e.WishAccountID != "" && e.WishAccountID != l.AccountID) {
			return m, nil, true
		}
		l.AutoRecoverSaved = e.Enabled
		if e.WishLinkFailure != WishLinkFailureNone {
			if e.Token == l.AutoRecoverToken {
				l.AutoRecover = e.Enabled
				l.AutoRecoverError = true
			}
			return m, nil, true
		}
		if e.Token == l.AutoRecoverToken {
			l.AutoRecoverError = false
		}
	case WishLinkKeepaliveToggle:
		if !l.CanConfigureSession() || l.Keepalive == e.Enabled {
			return m, nil, true
		}
		l.KeepaliveToken++
		l.Keepalive = e.Enabled
		l.KeepaliveError = false
		return m, []Effect{{Kind: TajiduoSaveKeepalive, Token: l.KeepaliveToken, Path: l.AccountID, Enabled: e.Enabled}}, true
	case WishLinkKeepaliveSaved:
		if e.Token == 0 || (e.WishAccountID != "" && e.WishAccountID != l.AccountID) {
			return m, nil, true
		}
		l.KeepaliveSaved = e.Enabled
		if e.WishLinkFailure != WishLinkFailureNone {
			if e.Token == l.KeepaliveToken {
				l.Keepalive = e.Enabled
				l.KeepaliveError = true
			}
			return m, nil, true
		}
		if e.Token == l.KeepaliveToken {
			l.KeepaliveError = false
		}
	}
	return m, nil, true
}

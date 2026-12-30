// SPDX-License-Identifier: GPL-3.0-or-later

package launcher

import (
	"context"
	"time"

	"github.com/nerv-base/Oddward/internal/launcher/state"
)

// beginHomeAccounts reads the remembered accounts off the UI thread. The list
// is only a convenience for the home row; the login window remains the only
// place that can add, rename or remove an account.
func (s *Shell) beginHomeAccounts(f state.Effect) {
	if s.HomeAccounts == nil {
		return
	}
	out, wake, parent := s.accountOut, s.wake, s.ctx
	if out == nil {
		return
	}
	s.homeAccountsRead++
	token := s.homeAccountsRead
	s.accountsPending = true
	go func() {
		ctx, cancel := context.WithTimeout(parent, 5*time.Second)
		defer cancel()
		list, current, err := s.HomeAccounts(ctx, token)
		if ctx.Err() != nil {
			return
		}
		e := state.Event{Kind: state.HomeAccountsLoaded, Token: token, Path: current, Accounts: list}
		if err != nil {
			e.Message = state.BriefError(err)
		}
		select {
		case out <- e:
			if wake != nil {
				wake()
			}
		case <-parent.Done():
		}
	}()
}

// rememberHomeAccount makes one saved account the next account the game login
// window proposes. It does not touch the running session.
func (s *Shell) rememberHomeAccount(f state.Effect) {
	s.setRoleAvatar(nil)
	s.checkinLaunch = false
	s.wishLink.statusPending = false
	s.wishLink.phone, s.wishLink.code, s.wishLink.status = "", "", ""
	s.wishLink.roles = nil
	if s.wishLink.cancel != nil {
		s.wishLink.cancel()
	}
	use := s.HomeAccountUse
	if use == nil || f.Path == "" {
		s.Dispatch(state.Event{Kind: state.HomeAccountRemembered, Path: f.Path, Message: Localize("无法切换账号")})
		return
	}
	parent, out, wake := s.ctx, s.accountOut, s.wake
	go func() {
		ctx, cancel := context.WithTimeout(parent, 5*time.Second)
		defer cancel()
		event := state.Event{Kind: state.HomeAccountRemembered, Path: f.Path}
		if err := use(ctx, f.Path); err != nil {
			event.Message = Localize("无法切换账号")
		}
		select {
		case out <- event:
			if wake != nil {
				wake()
			}
		case <-parent.Done():
		}
	}()
}

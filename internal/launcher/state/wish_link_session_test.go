// SPDX-License-Identifier: GPL-3.0-or-later
package state

import "testing"

func TestWishLinkSessionSwitchesDefaultOffAndRejectWhenNotLinked(t *testing.T) {
	m := Initial()
	if m.Wish.Link.AutoRecover || m.Wish.Link.Keepalive {
		t.Fatalf("session switches must default off: %+v", m.Wish.Link)
	}

	// No account selected: toggles must be ignored with no effects.
	for _, kind := range []EventKind{WishLinkAutoRecoverToggle, WishLinkKeepaliveToggle} {
		next, fx := Reduce(m, Event{Kind: kind, Enabled: true})
		if len(fx) != 0 || next.Wish.Link.AutoRecover || next.Wish.Link.Keepalive {
			t.Fatalf("event %v with no account produced fx=%v state=%+v", kind, fx, next.Wish.Link)
		}
	}

	// Saved account exists but not linked: toggles must be ignored.
	m, _ = Reduce(m, Event{Kind: WishLinkStatus, WishAccountID: "acct-1"})
	for _, kind := range []EventKind{WishLinkAutoRecoverToggle, WishLinkKeepaliveToggle} {
		next, fx := Reduce(m, Event{Kind: kind, Enabled: true})
		if len(fx) != 0 || next.Wish.Link.AutoRecover || next.Wish.Link.Keepalive {
			t.Fatalf("event %v when unlinked produced fx=%v state=%+v", kind, fx, next.Wish.Link)
		}
	}

	// Corrupt link (NeedsRelink with empty RoleID): toggles must also be rejected.
	m, _ = Reduce(m, Event{Kind: WishLinkStatus, WishAccountID: "acct-1", WishRelink: true})
	for _, kind := range []EventKind{WishLinkAutoRecoverToggle, WishLinkKeepaliveToggle} {
		next, fx := Reduce(m, Event{Kind: kind, Enabled: true})
		if len(fx) != 0 || next.Wish.Link.AutoRecover || next.Wish.Link.Keepalive {
			t.Fatalf("event %v on corrupt link produced fx=%v state=%+v", kind, fx, next.Wish.Link)
		}
	}
}

func TestWishLinkSessionSwitchesToggleSaveRollbackAndFence(t *testing.T) {
	m := Initial()
	m, _ = Reduce(m, Event{
		Kind: WishLinkStatus, WishAccountID: "acct-1", WishRoleID: "123", WishLinked: true,
		WishAutoRecover: false, WishKeepalive: false,
	})

	// Toggle AutoRecover ON -> emits TajiduoSaveAutoRecover with token.
	m, fx := Reduce(m, Event{Kind: WishLinkAutoRecoverToggle, Enabled: true})
	if !m.Wish.Link.AutoRecover || m.Wish.Link.AutoRecoverSaved {
		t.Fatalf("unexpected auto recover pending state: %+v", m.Wish.Link)
	}
	if len(fx) != 1 || fx[0].Kind != TajiduoSaveAutoRecover || fx[0].Path != "acct-1" || !fx[0].Enabled || fx[0].Token != m.Wish.Link.AutoRecoverToken {
		t.Fatalf("unexpected auto recover effects: %+v", fx)
	}
	tok1 := fx[0].Token

	// A racing WishLinkStatus while save is pending must NOT clobber requested value.
	m, _ = Reduce(m, Event{
		Kind: WishLinkStatus, WishAccountID: "acct-1", WishRoleID: "123", WishLinked: true,
		WishAutoRecover: false, WishKeepalive: false,
	})
	if !m.Wish.Link.AutoRecover {
		t.Fatal("pending AutoRecover toggle was overwritten by racing status")
	}

	// Save failure rolls back AutoRecover to disk value and marks error.
	m, _ = Reduce(m, Event{
		Kind: WishLinkAutoRecoverSaved, Token: tok1, WishAccountID: "acct-1",
		Enabled: false, WishLinkFailure: WishLinkStorage,
	})
	if m.Wish.Link.AutoRecover || m.Wish.Link.AutoRecoverSaved || !m.Wish.Link.AutoRecoverError {
		t.Fatalf("auto recover failure did not roll back: %+v", m.Wish.Link)
	}

	// Retry AutoRecover ON -> clears error and succeeds.
	m, fx = Reduce(m, Event{Kind: WishLinkAutoRecoverToggle, Enabled: true})
	if m.Wish.Link.AutoRecoverError || len(fx) != 1 || fx[0].Token <= tok1 {
		t.Fatalf("auto recover retry failed: fx=%+v state=%+v", fx, m.Wish.Link)
	}
	tok2 := fx[0].Token
	m, _ = Reduce(m, Event{
		Kind: WishLinkAutoRecoverSaved, Token: tok2, WishAccountID: "acct-1", Enabled: true,
	})
	if !m.Wish.Link.AutoRecover || !m.Wish.Link.AutoRecoverSaved || m.Wish.Link.AutoRecoverError {
		t.Fatalf("auto recover save did not settle: %+v", m.Wish.Link)
	}

	// Toggle Keepalive ON, then rapidly OFF -> stale ON answer updates saved only, does not overwrite OFF intent.
	m, fx = Reduce(m, Event{Kind: WishLinkKeepaliveToggle, Enabled: true})
	if len(fx) != 1 || fx[0].Kind != TajiduoSaveKeepalive || !fx[0].Enabled {
		t.Fatalf("unexpected keepalive ON effect: %+v", fx)
	}
	kTok1 := fx[0].Token
	m, fx = Reduce(m, Event{Kind: WishLinkKeepaliveToggle, Enabled: false})
	if len(fx) != 1 || fx[0].Kind != TajiduoSaveKeepalive || fx[0].Enabled || fx[0].Token <= kTok1 {
		t.Fatalf("unexpected keepalive OFF effect: %+v", fx)
	}
	kTok2 := fx[0].Token
	m, _ = Reduce(m, Event{Kind: WishLinkKeepaliveSaved, Token: kTok1, WishAccountID: "acct-1", Enabled: true})
	if m.Wish.Link.Keepalive || !m.Wish.Link.KeepaliveSaved {
		t.Fatalf("stale keepalive ON save clobbered newer OFF intent: %+v", m.Wish.Link)
	}
	m, _ = Reduce(m, Event{Kind: WishLinkKeepaliveSaved, Token: kTok2, WishAccountID: "acct-1", Enabled: false})
	if m.Wish.Link.Keepalive || m.Wish.Link.KeepaliveSaved || m.Wish.Link.KeepaliveError {
		t.Fatalf("keepalive OFF save did not settle: %+v", m.Wish.Link)
	}
}

func TestWishLinkSessionSwitchesAllowedOnNeedsRelinkWithBoundRoleAndResetOnSwitchOrUnlink(t *testing.T) {
	m := Initial()
	// Expired link with intact bound role still permits enabling AutoRecover.
	m, _ = Reduce(m, Event{
		Kind: WishLinkStatus, WishAccountID: "acct-1", WishRoleID: "123", WishRelink: true,
		WishAutoRecover: false, WishKeepalive: true,
	})
	if !m.Wish.Link.Keepalive || !m.Wish.Link.KeepaliveSaved {
		t.Fatalf("expected existing keepalive pref loaded on needs-relink account: %+v", m.Wish.Link)
	}
	m, fx := Reduce(m, Event{Kind: WishLinkAutoRecoverToggle, Enabled: true})
	if len(fx) != 1 || fx[0].Kind != TajiduoSaveAutoRecover || !m.Wish.Link.AutoRecover {
		t.Fatalf("expected AutoRecover toggle allowed on intact needs-relink account: fx=%+v state=%+v", fx, m.Wish.Link)
	}
	pendingTok := fx[0].Token

	// Account switch must reset preferences and fence previous account's in-flight save.
	m, _ = Reduce(m, Event{
		Kind: WishLinkStatus, WishAccountID: "acct-2", WishRoleID: "456", WishLinked: true,
		WishAutoRecover: false, WishKeepalive: false,
	})
	if m.Wish.Link.AutoRecover || m.Wish.Link.Keepalive || m.Wish.Link.AutoRecoverToken <= pendingTok {
		t.Fatalf("account switch did not isolate session prefs: %+v", m.Wish.Link)
	}
	m, _ = Reduce(m, Event{
		Kind: WishLinkAutoRecoverSaved, Token: pendingTok, WishAccountID: "acct-1", Enabled: true,
	})
	if m.Wish.Link.AutoRecover || m.Wish.Link.AutoRecoverSaved {
		t.Fatalf("stale save from acct-1 leaked into acct-2: %+v", m.Wish.Link)
	}

	// Enable both on acct-2, then Unlink -> must reset both flags and fence old tokens.
	m, fx = Reduce(m, Event{Kind: WishLinkAutoRecoverToggle, Enabled: true})
	m, _ = Reduce(m, Event{Kind: WishLinkAutoRecoverSaved, Token: fx[0].Token, WishAccountID: "acct-2", Enabled: true})
	m, fx = Reduce(m, Event{Kind: WishLinkKeepaliveToggle, Enabled: true})
	m, _ = Reduce(m, Event{Kind: WishLinkKeepaliveSaved, Token: fx[0].Token, WishAccountID: "acct-2", Enabled: true})
	prevAutoTok := m.Wish.Link.AutoRecoverToken
	prevKeepTok := m.Wish.Link.KeepaliveToken

	m.Page = WishAnalysis
	m, _ = Reduce(m, Event{Kind: WishLinkUnlink})
	m, fx = Reduce(m, Event{Kind: WishAcceptConfirm})
	if len(fx) != 1 || fx[0].Kind != TajiduoUnlink {
		t.Fatalf("expected TajiduoUnlink effect, got %+v", fx)
	}
	m, _ = Reduce(m, Event{Kind: WishLinkUnlinked, Token: fx[0].Token})
	if m.Wish.Link.AutoRecover || m.Wish.Link.AutoRecoverSaved || m.Wish.Link.Keepalive || m.Wish.Link.KeepaliveSaved {
		t.Fatalf("unlink did not clear session prefs: %+v", m.Wish.Link)
	}
	if m.Wish.Link.AutoRecoverToken <= prevAutoTok || m.Wish.Link.KeepaliveToken <= prevKeepTok {
		t.Fatalf("unlink did not bump pref tokens: %+v", m.Wish.Link)
	}

	// HomeAccountUse must also preserve monotonic pref token fencing.
	m.HomeAccounts.Count = 2
	m.HomeAccounts.Accounts[0] = SavedAccount{ID: "acct-1", Label: "138****0001"}
	m.HomeAccounts.Accounts[1] = SavedAccount{ID: "acct-2", Label: "138****0002"}
	m.HomeAccounts.Current = "acct-2"
	beforeAutoTok := m.Wish.Link.AutoRecoverToken
	beforeKeepTok := m.Wish.Link.KeepaliveToken
	m, _ = Reduce(m, Event{Kind: HomeAccountUse, Index: 0})
	if m.Wish.Link.AutoRecoverToken <= beforeAutoTok || m.Wish.Link.KeepaliveToken <= beforeKeepTok {
		t.Fatalf("HomeAccountUse did not bump pref tokens: %+v", m.Wish.Link)
	}
}

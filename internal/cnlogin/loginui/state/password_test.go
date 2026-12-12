// SPDX-License-Identifier: GPL-3.0-or-later

package state

import (
	"testing"

	"github.com/nerv-base/Oddward/internal/cnlogin/loginui"
)

func TestPasswordTabFlowPrefillCountdownPreservationAndWipe(t *testing.T) {
	m := loginui.Model{
		Screen:             "phone",
		Title:              "手机号登录",
		CanSendSMS:         true,
		CanPassword:        true,
		CanAccountPassword: true,
		Remember:           true,
	}
	st, _ := Reduce(State{}, Event{Kind: EvSnapshot, Model: m})
	if !st.ShowLoginTabs() || st.Form.Tab != TabSMS {
		t.Fatalf("expected SMS tab by default with tabs shown: tab=%v show=%v", st.Form.Tab, st.ShowLoginTabs())
	}

	// Typing a phone on SMS tab prefills Account when switching to Password tab.
	st, _ = Reduce(st, Event{Kind: EvSetPhone, Text: "13800138000"})
	st, _ = Reduce(st, Event{Kind: EvSelectTab, Tab: TabPassword})
	if st.Form.Tab != TabPassword || st.Form.Account != "13800138000" || st.Title() != "密码登录" {
		t.Fatalf("password tab switch mismatch: tab=%v account=%q title=%q", st.Form.Tab, st.Form.Account, st.Title())
	}

	st, _ = Reduce(st, Event{Kind: EvSetPassword, Text: "secret-pass"})
	st, _ = Reduce(st, Event{Kind: EvTogglePasswordVisible})
	if !st.Form.PasswordVisible {
		t.Fatal("password visibility toggle did not activate")
	}

	// Same-screen countdown tick must keep password tab and unsubmitted inputs intact.
	tick := m
	tick.SMSLabel = "55 秒后重发"
	tick.CanSendSMS = false
	st, _ = Reduce(st, Event{Kind: EvSnapshot, Model: tick})
	if st.Form.Tab != TabPassword || st.Form.Account != "13800138000" || st.Form.Password != "secret-pass" || !st.Form.PasswordVisible {
		t.Fatalf("same-screen snapshot lost password state: %+v", st.Form.Tab)
	}

	genBefore := st.FormGen
	st, fx := Reduce(st, Event{Kind: EvClickPrimary})
	if len(fx) != 1 || fx[0].Kind != EffectEmitEvent || fx[0].Event.Kind != "login_password" {
		t.Fatalf("expected login_password effect, got %+v", fx)
	}
	if fx[0].Event.Account != "13800138000" || fx[0].Event.Password != "secret-pass" || !fx[0].Event.Remember {
		t.Fatalf("emitted login_password payload mismatch")
	}
	if st.Form.Account != "" || st.Form.Password != "" || st.Form.PasswordVisible || st.FormGen != genBefore+1 {
		t.Fatal("submitted password credentials were not wiped and FormGen bumped")
	}
}

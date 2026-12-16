// SPDX-License-Identifier: GPL-3.0-or-later

package launcher

import (
	"context"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/nerv-base/Oddward/internal/launcher/state"
)

func TestHomeAccountRowListsAndSwitchesTheNextAccount(t *testing.T) {
	m := normalFixture(state.ManagedReady)
	m.Flow = state.Ready
	s := NewShell(m)
	defer s.Dispose()
	remembered := make(chan string, 1)
	s.HomeAccountUse = func(_ context.Context, id string) error { remembered <- id; return nil }
	s.Dispatch(state.Event{Kind: state.HomeAccountsLoaded, Path: "a", Accounts: []state.SavedAccount{
		{ID: "a", Label: "138****0001"},
		{ID: "b", Label: "夜航星"},
	}})
	if s.Model.HomeAccounts.Count != 2 {
		t.Fatalf("state count = %d", s.Model.HomeAccounts.Count)
	}
	tt := ui.NewTester(s.View, 1280, 720)
	tt.Frame()
	if !tt.HasText("当前账号 138****0001") {
		t.Fatal("account row missing")
	}
	if clickFailed(tt, "当前账号 138****0001") {
		t.Fatal("account row not clickable")
	}
	tt.Frame()
	if !tt.HasText("下次使用的账号") || !tt.HasText("夜航星") {
		t.Fatal("account popup missing")
	}
	if clickFailed(tt, "夜航星") {
		t.Fatal("saved account not clickable")
	}
	tt.Frame()
	if s.Model.HomeAccounts.Current != "b" {
		t.Fatalf("current = %q", s.Model.HomeAccounts.Current)
	}
	if s.Model.HomeAccounts.Open {
		t.Fatal("popup stayed open after choosing")
	}
	select {
	case id := <-remembered:
		if id != "b" {
			t.Fatalf("remembered = %q", id)
		}
	case <-time.After(time.Second):
		t.Fatal("账号选择未保存")
	}
	if !tt.HasText("当前账号 夜航星") {
		t.Fatal("row did not follow the choice")
	}
}

func TestHomeAccountReloadsTajiduoAfterSave(t *testing.T) {
	shell := NewShell(normalFixture(state.ManagedReady))
	defer shell.Dispose()
	shell.HomeAccountUse = func(context.Context, string) error { return nil }
	fake := &checkInFake{snapshot: CheckInSnapshot{AccountID: "fake-account", Linked: true, RoleID: "123"}, role: state.CheckInRole{RoleID: "123"}}
	shell.CheckInBackend = fake
	shell.WishLinkBackend = &fakeWishLinkBackend{}
	shell.checkinStarted, shell.checkinVisit, shell.checkinVisitPage = true, true, state.Home
	shell.Model.CheckIn.AccountID = "old"
	shell.Model.CheckIn.Role.RoleID = "old-role"
	shell.Model.Wish.Link.AccountID = "old"
	shell.Dispatch(state.Event{Kind: state.HomeAccountsLoaded, Path: "old", Accounts: []state.SavedAccount{{ID: "fake-account"}}})
	shell.Dispatch(state.Event{Kind: state.HomeAccountUse})
	tester := ui.NewTester(shell.View, 1280, 720)
	waitCheckIn(t, tester, func() bool {
		return shell.Model.CheckIn.Role.RoleID == "123" && shell.Model.Wish.Link.AccountID == "fake-account"
	})
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if len(fake.loads) != 1 || !fake.loads[0] || len(fake.signs) != 0 {
		t.Fatal("切号只应刷新状态")
	}
}

func TestHomeAccountRowHiddenWithoutSavedAccounts(t *testing.T) {
	m := normalFixture(state.ManagedReady)
	m.Flow = state.Ready
	s := NewShell(m)
	defer s.Dispose()
	tt := ui.NewTester(s.View, 1280, 720)
	tt.Frame()
	if tt.HasText("当前账号") || tt.HasText("下次使用的账号") {
		t.Fatal("empty account row must not render")
	}
}

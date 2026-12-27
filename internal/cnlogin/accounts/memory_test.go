// SPDX-License-Identifier: GPL-3.0-or-later

package accounts

import (
	"errors"
	"fmt"
	"testing"
	"time"
)

func testMemorySecret(uid, token string) Secret {
	return Secret{
		DeviceID:     "0123456789abcdef0123456789abcdef",
		ChannelUID:   uid,
		ChannelToken: token,
	}
}

func TestMemoryStorePrepareCommitAndRollback(t *testing.T) {
	store := NewMemoryStore()
	base := time.Date(2026, 12, 28, 12, 0, 0, 0, time.FixedZone("CST", 8*3600))
	store.now = func() time.Time { return base }
	sec := testMemorySecret("uid-1", "token-1")
	pending, err := store.Prepare(Account{Label: " 主账号 "}, sec)
	if err != nil {
		t.Fatal(err)
	}
	if pending.Account().ID == "" || pending.Account().Label != "主账号" || !pending.Account().SavedAt.Equal(base.UTC()) {
		t.Fatalf("pending account = %+v", pending.Account())
	}
	if list, corrupt, err := store.List(); err != nil || len(list) != 0 || corrupt != 0 {
		t.Fatalf("uncommitted list = %v, %d, %v", list, corrupt, err)
	}
	if _, err := store.Unlock(pending.Account().ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("uncommitted unlock = %v", err)
	}
	if err := pending.Commit(); err != nil {
		t.Fatal(err)
	}
	if err := pending.Commit(); err != nil {
		t.Fatalf("idempotent commit = %v", err)
	}
	if err := pending.Rollback(); err != nil {
		t.Fatalf("rollback after commit = %v", err)
	}
	list, corrupt, err := store.List()
	if err != nil || corrupt != 0 || len(list) != 1 || list[0] != pending.Account() {
		t.Fatalf("committed list = %+v, %d, %v", list, corrupt, err)
	}
	got, err := store.Unlock(pending.Account().ID)
	if err != nil || got != sec {
		t.Fatalf("unlock = %+v, %v", got, err)
	}

	rolled, err := store.Prepare(Account{Label: "临时"}, testMemorySecret("uid-2", "token-2"))
	if err != nil {
		t.Fatal(err)
	}
	if err := rolled.Rollback(); err != nil {
		t.Fatal(err)
	}
	if err := rolled.Rollback(); err != nil {
		t.Fatalf("idempotent rollback = %v", err)
	}
	if err := rolled.Commit(); err == nil {
		t.Fatal("commit after rollback succeeded")
	}
	if list, _, _ := store.List(); len(list) != 1 {
		t.Fatalf("rolled back account visible: %+v", list)
	}
}

func TestMemoryStoreValidationAndLimits(t *testing.T) {
	store := NewMemoryStore()
	valid := testMemorySecret("uid", "token")
	if _, err := store.Prepare(Account{Label: "ok"}, Secret{DeviceID: "short", ChannelUID: "uid", ChannelToken: "token"}); !errors.Is(err, ErrInvalidSecret) {
		t.Fatalf("invalid secret = %v", err)
	}
	if _, err := store.Prepare(Account{}, valid); !errors.Is(err, ErrInvalidLabel) {
		t.Fatalf("new account without label = %v", err)
	}
	for _, label := range []string{"", "   ", "\x00\x1b", "13800138000", string(make([]byte, MaxLabelRunes+1))} {
		if _, err := store.Prepare(Account{Label: label}, valid); !errors.Is(err, ErrInvalidLabel) {
			t.Errorf("label %q error = %v", label, err)
		}
	}
	for i := 0; i < MaxAccounts; i++ {
		pending, err := store.Prepare(Account{Label: fmt.Sprintf("账号 %d", i)}, testMemorySecret(fmt.Sprintf("uid-%d", i), "token"))
		if err != nil {
			t.Fatalf("save %d: %v", i, err)
		}
		if err := pending.Commit(); err != nil {
			t.Fatalf("commit %d: %v", i, err)
		}
	}
	if _, err := store.Prepare(Account{Label: "溢出"}, testMemorySecret("uid-overflow", "token")); !errors.Is(err, ErrTooManyAccounts) {
		t.Fatalf("overflow error = %v", err)
	}
	// A replacement of an existing account is still allowed at the limit.
	if _, err := store.Prepare(Account{}, testMemorySecret("uid-0", "token-new")); err != nil {
		t.Fatalf("duplicate at limit: %v", err)
	}

	if err := store.Rename("missing", "x"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("rename missing = %v", err)
	}
	if err := store.Rename("missing", "13800138000"); !errors.Is(err, ErrInvalidLabel) {
		t.Fatalf("rename invalid label = %v", err)
	}
	if err := store.Remove("missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("remove missing = %v", err)
	}
	if err := store.SetLast("missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("set missing last = %v", err)
	}
}

func TestMemoryStoreDuplicateKeepsIdentityAndLabel(t *testing.T) {
	store := NewMemoryStore()
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	store.now = func() time.Time { return now }
	first, err := store.Prepare(Account{Label: "旧标签"}, testMemorySecret("uid", "token-old"))
	if err != nil {
		t.Fatal(err)
	}
	if err := first.Commit(); err != nil {
		t.Fatal(err)
	}
	now = now.Add(time.Hour)
	second, err := store.Prepare(Account{Label: "新标签"}, testMemorySecret("uid", "token-new"))
	if err != nil {
		t.Fatal(err)
	}
	if second.Account().ID != first.Account().ID || second.Account().Label != "旧标签" || !second.Account().SavedAt.Equal(now) {
		t.Fatalf("duplicate pending = %+v", second.Account())
	}
	// Staged replacement is invisible until commit.
	if secret, err := store.Unlock(first.Account().ID); err != nil || secret.ChannelToken != "token-old" {
		t.Fatalf("before commit unlock = %+v, %v", secret, err)
	}
	if err := second.Commit(); err != nil {
		t.Fatal(err)
	}
	list, _, _ := store.List()
	if len(list) != 1 || list[0].ID != first.Account().ID || list[0].Label != "旧标签" {
		t.Fatalf("list after replacement = %+v", list)
	}
	if secret, err := store.Unlock(first.Account().ID); err != nil || secret.ChannelToken != "token-new" {
		t.Fatalf("after commit unlock = %+v, %v", secret, err)
	}
}

func TestMemoryStoreLastAndListBasic(t *testing.T) {
	store := NewMemoryStore()
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	store.now = func() time.Time { return now }
	commit := func(uid, label string) string {
		t.Helper()
		now = now.Add(time.Minute)
		p, err := store.Prepare(Account{Label: label}, testMemorySecret(uid, "token"))
		if err != nil {
			t.Fatal(err)
		}
		if err := p.Commit(); err != nil {
			t.Fatal(err)
		}
		return p.Account().ID
	}
	first := commit("uid-1", "一")
	if last, err := store.Last(); err != nil || last != first {
		t.Fatalf("sole account last = %q, %v; want %q", last, err, first)
	}
	if list, last, err := store.ListBasic(t.Context()); err != nil || len(list) != 1 || last != first {
		t.Fatalf("sole ListBasic = %+v, %q, %v", list, last, err)
	}
	second := commit("uid-2", "二")
	// Newest first.
	list, _, _ := store.List()
	if len(list) != 2 || list[0].ID != second || list[1].ID != first {
		t.Fatalf("order = %+v", list)
	}
	if last, err := store.Last(); err != nil || last != "" {
		t.Fatalf("ambiguous last = %q, %v", last, err)
	}
	if err := store.SetLast(first); err != nil {
		t.Fatal(err)
	}
	if last, _ := store.Last(); last != first {
		t.Fatalf("remembered last = %q", last)
	}
	if err := store.SetLast(""); err != nil {
		t.Fatal(err)
	}
	if last, _ := store.Last(); last != "" {
		t.Fatalf("explicit none last = %q", last)
	}
	if err := store.SetLast(second); err != nil {
		t.Fatal(err)
	}
	if err := store.Remove(second); err != nil {
		t.Fatal(err)
	}
	if list, _, _ := store.List(); len(list) != 1 || list[0].ID != first {
		t.Fatalf("after remove list = %+v", list)
	}
	if last, _ := store.Last(); last != "" {
		t.Fatalf("removed last account still selected: %q", last)
	}
}

func TestMemoryStoreRenameAndNotice(t *testing.T) {
	store := NewMemoryStore()
	p, err := store.Prepare(Account{Label: "旧"}, testMemorySecret("uid", "token"))
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Commit(); err != nil {
		t.Fatal(err)
	}
	id := p.Account().ID
	if err := store.Rename(id, " 新\x07名字 "); err != nil {
		t.Fatal(err)
	}
	list, _, _ := store.List()
	if len(list) != 1 || list[0].Label != "新名字" {
		t.Fatalf("renamed list = %+v", list)
	}
	if ok, err := store.NoticeAcknowledged(1); err != nil || ok {
		t.Fatalf("initial notice = %v, %v", ok, err)
	}
	if err := store.AcceptNotice(2); err != nil {
		t.Fatal(err)
	}
	if ok, err := store.NoticeAcknowledged(2); err != nil || !ok {
		t.Fatalf("accepted notice = %v, %v", ok, err)
	}
	if ok, err := store.NoticeAcknowledged(1); err != nil || ok {
		t.Fatalf("revision mismatch = %v, %v", ok, err)
	}
	if _, err := store.NoticeAcknowledged(0); !errors.Is(err, ErrInvalidNotice) {
		t.Fatalf("invalid notice lookup = %v", err)
	}
	if err := store.AcceptNotice(0); !errors.Is(err, ErrInvalidNotice) {
		t.Fatalf("invalid accept = %v", err)
	}
}

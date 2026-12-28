// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package system

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nerv-base/Oddward/internal/checkin"
	"github.com/nerv-base/Oddward/internal/cnlogin/accounts"
	"github.com/nerv-base/Oddward/internal/database"
	"github.com/nerv-base/Oddward/internal/database/dbtest"
	"github.com/nerv-base/Oddward/internal/launcher"
	"github.com/nerv-base/Oddward/internal/launcher/state"
	"github.com/nerv-base/Oddward/internal/tajiduo"
)

type sessionLifecycleWorld struct {
	mu sync.Mutex

	refreshMode   string // "ok", "401", "500", "429", "network"
	exchangeMode  string // "ok", "rejected", "429", "center-mismatch", "network"
	boundRoleID   string
	rotations     int
	exchanges     int
	smsCalls      int
	bindCalls     int
	gachaCalls    int
	signCalls     int
	roleHomeCalls int
	rolesEntered  chan struct{}
	releaseRoles  chan struct{}
	lastExchangeD string

	srv       *httptest.Server
	dir       string
	db        *database.DB
	store     *accounts.Store
	client    *tajiduo.Client
	archives  *WishArchives
	records   *checkin.Store
	backend   *TajiduoBackend
	accountID string
	nowMu     sync.Mutex
	now       time.Time
}

func newSessionLifecycleWorld(t *testing.T, linked bool) *sessionLifecycleWorld {
	t.Helper()
	w := &sessionLifecycleWorld{
		refreshMode:  "ok",
		exchangeMode: "ok",
		boundRoleID:  "123",
		now:          time.Now().UTC(),
	}
	w.srv = httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/m/newApi/sendPhoneCaptchaWithOutLogin", "/openApi/sms/new/login":
			w.mu.Lock()
			w.smsCalls++
			w.mu.Unlock()
			rw.WriteHeader(http.StatusInternalServerError)
		case "/usercenter/api/refreshToken":
			w.mu.Lock()
			w.rotations++
			mode := w.refreshMode
			n := w.rotations
			w.mu.Unlock()
			switch mode {
			case "401":
				rw.WriteHeader(http.StatusUnauthorized)
				replyCode(rw, 401, "expired")
			case "429":
				rw.WriteHeader(http.StatusTooManyRequests)
			case "500":
				rw.WriteHeader(http.StatusInternalServerError)
				replyCode(rw, 1009, "server error")
			case "network":
				if conn, _, err := rw.(http.Hijacker).Hijack(); err == nil {
					_ = conn.Close()
				}
			default:
				reply(rw, map[string]any{
					"accessToken":  "access-rot-" + strconv.Itoa(n),
					"refreshToken": "refresh-rot-" + strconv.Itoa(n),
				})
			}
		case "/usercenter/api/login":
			w.mu.Lock()
			w.exchanges++
			mode := w.exchangeMode
			n := w.exchanges
			w.lastExchangeD = r.Header.Get("deviceid")
			w.mu.Unlock()
			switch mode {
			case "rejected":
				replyCode(rw, 1001, "token invalid")
			case "429":
				rw.WriteHeader(http.StatusTooManyRequests)
			case "center-mismatch":
				reply(rw, map[string]any{
					"uid":          "999",
					"accessToken":  "access-rec-" + strconv.Itoa(n),
					"refreshToken": "refresh-rec-" + strconv.Itoa(n),
				})
			case "network":
				if conn, _, err := rw.(http.Hijacker).Hijack(); err == nil {
					_ = conn.Close()
				}
			default:
				reply(rw, map[string]any{
					"uid":          "51",
					"accessToken":  "access-rec-" + strconv.Itoa(n),
					"refreshToken": "refresh-rec-" + strconv.Itoa(n),
				})
			}
		case "/apihub/api/getGameBindRole":
			w.mu.Lock()
			role := w.boundRoleID
			w.mu.Unlock()
			if role == "" {
				reply(rw, map[string]any{"roleId": 0})
				return
			}
			reply(rw, map[string]any{"roleId": role})
		case "/usercenter/api/v2/getGameRoles":
			w.mu.Lock()
			role := w.boundRoleID
			entered, release := w.rolesEntered, w.releaseRoles
			w.rolesEntered, w.releaseRoles = nil, nil
			w.mu.Unlock()
			if entered != nil {
				close(entered)
				<-release
			}
			bindVal := any(0)
			if role != "" {
				bindVal = role
			}
			reply(rw, map[string]any{
				"bindRole": bindVal,
				"roles": []any{
					map[string]any{"roleId": 123, "roleName": "绑定角色"},
					map[string]any{"roleId": 456, "roleName": "其他角色"},
				},
			})
		case "/usercenter/api/bindGameRole":
			w.mu.Lock()
			w.bindCalls++
			w.mu.Unlock()
			reply(rw, true)
		case "/apihub/awapi/yh/gacha":
			w.mu.Lock()
			w.gachaCalls++
			w.mu.Unlock()
			reply(rw, map[string]any{
				"userid": "9_42", "roleid": "123", "luckType": 0, "luckTitle": "合成",
				"gachaDetails": []any{},
			})
		case "/apihub/awapi/yh/characters":
			reply(rw, []any{map[string]any{"id": "11001", "name": "官方角色"}})
		case "/apihub/awapi/yh/roleHome":
			w.mu.Lock()
			w.roleHomeCalls++
			w.mu.Unlock()
			reply(rw, map[string]any{
				"userid": "9_42", "roleid": "123", "rolename": "合成角色",
				"lev": 50, "worldlevel": 8,
				"staminaValue": 100, "staminaMaxValue": 240,
				"citystaminaValue": 60, "citystaminaMaxValue": 120,
				"dayvalue": 80, "weekcopiesremainCnt": 1,
			})
		case "/apihub/awapi/sign", "/apihub/api/signin":
			w.mu.Lock()
			w.signCalls++
			w.mu.Unlock()
			reply(rw, map[string]any{"ok": true})
		case "/apihub/api/getSignState":
			reply(rw, false)
		default:
			t.Errorf("unexpected endpoint %s", r.URL.Path)
			rw.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(w.srv.Close)

	w.dir = t.TempDir()
	w.db = dbtest.OpenAt(t, w.dir)
	store, err := accounts.Open(w.db, filepath.Join(w.dir, "accounts"), tajiduoTestProtector{})
	if err != nil {
		t.Fatal(err)
	}
	w.store = store
	acct, err := store.Save(accounts.Account{Label: "138****0000"}, accounts.Secret{
		DeviceID: strings.Repeat("a", 32), ChannelUID: "42", ChannelToken: "fake-game-token",
	})
	if err != nil {
		t.Fatal(err)
	}
	w.accountID = acct.ID
	if linked {
		// Deliberately use a different DeviceID (simulating SMS link or re-login)
		// to verify P1 recovery atomically syncs DeviceID while enforcing identity invariants.
		if err := store.LinkTajiduo(acct.ID, accounts.TajiduoGrant{
			DeviceID:     "0123456789ABCDEF0123456789ABCDEF",
			CenterUID:    "51",
			RefreshToken: "refresh-initial",
			LaohuUserID:  "42",
			RoleID:       "123",
		}); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.SetLast(acct.ID); err != nil {
		t.Fatal(err)
	}
	client, err := tajiduo.NewClient(tajiduo.Config{
		HTTPClient:   w.srv.Client(),
		BaseURL:      w.srv.URL,
		LaohuBaseURL: w.srv.URL,
		Now:          w.Now,
	})
	if err != nil {
		t.Fatal(err)
	}
	w.client = client
	archives, err := NewWishArchives(w.db, w.dir)
	if err != nil {
		t.Fatal(err)
	}
	w.archives = archives
	records, err := checkin.Open(w.db, filepath.Join(w.dir, "checkin"))
	if err != nil {
		t.Fatal(err)
	}
	w.records = records
	w.backend = NewTajiduoBackend(w.db, w.store, w.client, w.archives, w.records)
	t.Cleanup(w.backend.Close)
	return w
}

func (w *sessionLifecycleWorld) Now() time.Time {
	w.nowMu.Lock()
	defer w.nowMu.Unlock()
	return w.now
}

func (w *sessionLifecycleWorld) Advance(d time.Duration) {
	w.nowMu.Lock()
	w.now = w.now.Add(d)
	w.nowMu.Unlock()
}

func TestTajiduoAutoRecoverDefaultOffAndOptInSuccess(t *testing.T) {
	ctx := t.Context()

	t.Run("default off never calls exchange", func(t *testing.T) {
		w := newSessionLifecycleWorld(t, true)
		w.mu.Lock()
		w.refreshMode = "401"
		w.mu.Unlock()

		status, err := w.backend.Status(ctx)
		if err != nil || !status.Linked || status.AutoRecover || status.Keepalive {
			t.Fatalf("default status = %+v, err=%v", status, err)
		}
		_, err = w.backend.Fetch(ctx, w.accountID, "123")
		var wlErr launcher.WishLinkError
		if !errors.As(err, &wlErr) || wlErr.Kind != state.WishLinkAuth {
			t.Fatalf("Fetch with default-off recovery = %v, want WishLinkAuth", err)
		}
		w.mu.Lock()
		exchanges, sms, binds := w.exchanges, w.smsCalls, w.bindCalls
		w.mu.Unlock()
		if exchanges != 0 || sms != 0 || binds != 0 {
			t.Fatalf("unexpected calls when default off: exchanges=%d sms=%d binds=%d", exchanges, sms, binds)
		}
	})

	t.Run("opt-in recovers same account and bound role and persists across restart", func(t *testing.T) {
		w := newSessionLifecycleWorld(t, true)
		if err := w.backend.SetAutoRecover(ctx, w.accountID, true); err != nil {
			t.Fatalf("SetAutoRecover: %v", err)
		}
		status, err := w.backend.Status(ctx)
		if err != nil || !status.AutoRecover || status.Keepalive {
			t.Fatalf("status after SetAutoRecover = %+v, err=%v", status, err)
		}
		w.mu.Lock()
		w.refreshMode = "401"
		w.mu.Unlock()

		report, err := w.backend.Fetch(ctx, w.accountID, "123")
		if err != nil || report.Archive.RoleID != "123" {
			t.Fatalf("Fetch after opt-in recovery failed: report=%+v err=%v", report, err)
		}
		w.mu.Lock()
		exchanges, sms, binds, device := w.exchanges, w.smsCalls, w.bindCalls, w.lastExchangeD
		w.mu.Unlock()
		if exchanges != 1 || sms != 0 || binds != 0 {
			t.Fatalf("recovery calls = exchanges:%d sms:%d binds:%d", exchanges, sms, binds)
		}
		if device != strings.Repeat("A", 32) {
			t.Fatalf("exchange used device %q, want uppercase saved game device", device)
		}

		// Verify persisted grant uses the recovered refresh token and synced DeviceID,
		// and a restarted backend works seamlessly without re-linking.
		saved, err := w.store.UnlockTajiduo(w.accountID)
		if err != nil {
			t.Fatalf("UnlockTajiduo: %v", err)
		}
		if saved.RefreshToken != "refresh-rec-1" || saved.DeviceID != strings.Repeat("A", 32) || saved.RoleID != "123" {
			t.Fatalf("persisted grant after recovery = %+v", saved)
		}
		w.mu.Lock()
		w.refreshMode = "ok"
		w.mu.Unlock()
		restarted := NewTajiduoBackend(w.db, w.store, w.client, w.archives, w.records)
		defer restarted.Close()
		if _, err := restarted.RoleStatus(ctx); err != nil {
			t.Fatalf("restarted backend RoleStatus failed: %v", err)
		}
	})
}

func TestTajiduoAutoRecoverSafetyFallbacks(t *testing.T) {
	ctx := t.Context()

	cases := []struct {
		name         string
		exchangeMode string
		boundRoleID  string
		wantKind     state.WishLinkFailure
	}{
		{"credential rejected", "rejected", "123", state.WishLinkAuth},
		{"challenge stops immediately", "429", "123", state.WishLinkChallenge},
		{"center uid mismatch", "center-mismatch", "123", state.WishLinkMismatch},
		{"role drifted", "ok", "456", state.WishLinkMismatch},
		{"role unbound", "ok", "", state.WishLinkNoRole},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := newSessionLifecycleWorld(t, true)
			if err := w.backend.SetAutoRecover(ctx, w.accountID, true); err != nil {
				t.Fatal(err)
			}
			w.mu.Lock()
			w.refreshMode = "401"
			w.exchangeMode = tc.exchangeMode
			w.boundRoleID = tc.boundRoleID
			w.mu.Unlock()

			_, err := w.backend.Fetch(ctx, w.accountID, "123")
			var wlErr launcher.WishLinkError
			if !errors.As(err, &wlErr) || wlErr.Kind != tc.wantKind {
				t.Fatalf("Fetch(%s) = %v, want %v", tc.name, err, tc.wantKind)
			}
			// Second attempt must not loop or send SMS or bind role.
			_, _ = w.backend.Fetch(ctx, w.accountID, "123")
			w.mu.Lock()
			exchanges, sms, binds, gachaCalls := w.exchanges, w.smsCalls, w.bindCalls, w.gachaCalls
			w.mu.Unlock()
			if exchanges != 1 || sms != 0 || binds != 0 || gachaCalls != 0 {
				t.Fatalf("%s: exchanges=%d sms=%d binds=%d gacha=%d", tc.name, exchanges, sms, binds, gachaCalls)
			}
			// Original persisted grant must remain unchanged.
			saved, err := w.store.UnlockTajiduo(w.accountID)
			if err != nil || saved.RefreshToken != "refresh-initial" {
				t.Fatalf("%s mutated stored grant: %+v %v", tc.name, saved, err)
			}
			status, err := w.backend.Status(ctx)
			if err != nil || !status.NeedsRelink {
				t.Fatalf("%s did not mark NeedsRelink: %+v %v", tc.name, status, err)
			}
		})
	}
}

func TestTajiduoAutoRecoverSkippedOnNonAuthAndClearedOnUnlink(t *testing.T) {
	ctx := t.Context()
	w := newSessionLifecycleWorld(t, true)
	if err := w.backend.SetAutoRecover(ctx, w.accountID, true); err != nil {
		t.Fatal(err)
	}
	if err := w.backend.SetKeepalive(ctx, w.accountID, true); err != nil {
		t.Fatal(err)
	}
	// Non-auth refresh failure (500 / protocol) must NOT trigger credential recovery.
	w.mu.Lock()
	w.refreshMode = "500"
	w.mu.Unlock()
	if _, err := w.backend.Fetch(ctx, w.accountID, "123"); err == nil {
		t.Fatal("expected error on 500")
	}
	w.mu.Lock()
	exchanges := w.exchanges
	w.mu.Unlock()
	if exchanges != 0 {
		t.Fatalf("non-auth error triggered %d credential exchanges", exchanges)
	}

	// Unlinking must clear both per-account opt-in preferences.
	if err := w.backend.Unlink(ctx, w.accountID); err != nil {
		t.Fatal(err)
	}
	// Re-link and verify both default back to false.
	if err := w.store.LinkTajiduo(w.accountID, accounts.TajiduoGrant{
		DeviceID:     strings.Repeat("A", 32),
		CenterUID:    "51",
		RefreshToken: "refresh-relinked",
		LaohuUserID:  "42",
		RoleID:       "123",
	}); err != nil {
		t.Fatal(err)
	}
	status, err := w.backend.Status(ctx)
	if err != nil || !status.Linked || status.AutoRecover || status.Keepalive {
		t.Fatalf("preferences survived unlink: %+v err=%v", status, err)
	}
}

func TestTajiduoKeepaliveDisabledDoesNothing(t *testing.T) {
	w := newSessionLifecycleWorld(t, true)
	cfg := DefaultKeepaliveConfig()
	cfg.Interval = 5 * time.Millisecond
	cfg.PollInterval = 2 * time.Millisecond
	cfg.WakeSettle = 0
	cfg.Now = w.Now
	w.backend.SetKeepaliveConfig(cfg)
	w.backend.StartKeepalive()
	w.Advance(24 * time.Hour)
	time.Sleep(30 * time.Millisecond)

	w.mu.Lock()
	total := w.rotations + w.exchanges + w.gachaCalls + w.signCalls + w.roleHomeCalls
	w.mu.Unlock()
	if total != 0 {
		t.Fatalf("disabled keepalive sent %d requests", total)
	}
}

func TestTajiduoKeepaliveIntervalSleepWakeBackoffAndDecoupling(t *testing.T) {
	ctx := t.Context()
	w := newSessionLifecycleWorld(t, true)

	type waitReq struct {
		d  time.Duration
		ch chan time.Time
	}
	waits := make(chan waitReq, 16)
	var stateChanges atomic.Int32

	cfg := DefaultKeepaliveConfig()
	cfg.Interval = 12 * time.Hour
	cfg.PollInterval = 1 * time.Minute
	cfg.WakeJump = 2 * time.Minute
	cfg.WakeSettle = 15 * time.Second
	cfg.BackoffMin = 1 * time.Minute
	cfg.BackoffMax = 4 * time.Minute
	cfg.Now = w.Now
	cfg.After = func(d time.Duration) <-chan time.Time {
		ch := make(chan time.Time, 1)
		waits <- waitReq{d: d, ch: ch}
		return ch
	}
	w.backend.SetKeepaliveConfig(cfg)
	w.backend.SetOnStateChange(func() { stateChanges.Add(1) })
	if err := w.backend.SetKeepalive(ctx, w.accountID, true); err != nil {
		t.Fatal(err)
	}
	w.backend.StartKeepalive()

	nextWait := func(t *testing.T) waitReq {
		t.Helper()
		select {
		case req := <-waits:
			return req
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for keepalive timer")
			return waitReq{}
		}
	}

	// 1) Initial wait must respect PollInterval (not firing immediately since just linked).
	req := nextWait(t)
	if req.d != time.Minute {
		t.Fatalf("initial wait = %v, want 1m", req.d)
	}

	// 2) Simulate system sleep/hibernation jump of 13 hours -> must trigger WakeSettle (15s),
	// then refresh ONCE without touching gacha, sign-in, or roleHome.
	w.Advance(13 * time.Hour)
	req.ch <- w.Now()
	settle := nextWait(t)
	if settle.d != 15*time.Second {
		t.Fatalf("wake settle wait = %v, want 15s", settle.d)
	}
	w.Advance(15 * time.Second)
	settle.ch <- w.Now()

	// Next poll wait proves the refresh completed and scheduled the next 12h cycle.
	req = nextWait(t)
	if req.d != time.Minute {
		t.Fatalf("post-refresh wait = %v, want 1m", req.d)
	}
	w.mu.Lock()
	rot, gachaCalls, signCalls, roleCalls := w.rotations, w.gachaCalls, w.signCalls, w.roleHomeCalls
	w.mu.Unlock()
	if rot != 1 || gachaCalls != 0 || signCalls != 0 || roleCalls != 0 {
		t.Fatalf("keepalive coupled or wrong count: rot=%d gacha=%d sign=%d role=%d", rot, gachaCalls, signCalls, roleCalls)
	}

	// 3) Network error triggers capped exponential backoff: 1m -> 2m -> 4m -> 4m.
	w.mu.Lock()
	w.refreshMode = "network"
	w.mu.Unlock()
	w.Advance(12 * time.Hour)
	req.ch <- w.Now()
	// Sleep jump triggers settle first.
	settle = nextWait(t)
	if settle.d != 15*time.Second {
		t.Fatalf("second wake settle = %v, want 15s", settle.d)
	}
	w.Advance(15 * time.Second)
	settle.ch <- w.Now()

	for _, wantBackoff := range []time.Duration{1 * time.Minute, 2 * time.Minute, 4 * time.Minute} {
		// Wait in 1m poll slices until dueAt is reached.
		var totalWait time.Duration
		for totalWait < wantBackoff {
			bReq := nextWait(t)
			totalWait += bReq.d
			w.Advance(bReq.d)
			bReq.ch <- w.Now()
		}
		if totalWait != wantBackoff {
			t.Fatalf("total backoff wait = %v, want %v", totalWait, wantBackoff)
		}
	}

	// 4) Fourth network failure must stay capped at BackoffMax (4m). Wait for the
	// first slice of that capped wait so the prior attempt has finished before
	// switching the mock server to 401.
	firstCapped := nextWait(t)
	w.mu.Lock()
	w.refreshMode = "401"
	w.mu.Unlock()
	totalWait := firstCapped.d
	w.Advance(firstCapped.d)
	firstCapped.ch <- w.Now()
	for totalWait < 4*time.Minute {
		bReq := nextWait(t)
		totalWait += bReq.d
		w.Advance(bReq.d)
		bReq.ch <- w.Now()
	}
	if totalWait != 4*time.Minute {
		t.Fatalf("capped backoff wait = %v, want 4m", totalWait)
	}
	deadline := time.Now().Add(2 * time.Second)
	for stateChanges.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if stateChanges.Load() == 0 {
		t.Fatal("keepalive terminal auth failure did not notify state change")
	}
	w.mu.Lock()
	totalRot := w.rotations
	w.mu.Unlock()
	if totalRot != 6 {
		t.Fatalf("total keepalive rotations = %d, want 6 (1 ok + 4 network + 1 terminal 401)", totalRot)
	}
	select {
	case extra := <-waits:
		t.Fatalf("keepalive continued scheduling after terminal auth failure: %v", extra.d)
	case <-time.After(30 * time.Millisecond):
	}
}

func TestTajiduoKeepaliveCancelsOnSwitchAndClose(t *testing.T) {
	ctx := t.Context()
	w := newSessionLifecycleWorld(t, true)
	other, err := w.store.Save(accounts.Account{Label: "139****0000"}, accounts.Secret{
		DeviceID: strings.Repeat("b", 32), ChannelUID: "43", ChannelToken: "other-game-token",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := w.store.SetLast(w.accountID); err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{}, 1)
	cfg := DefaultKeepaliveConfig()
	cfg.Now = w.Now
	cfg.After = func(d time.Duration) <-chan time.Time {
		select {
		case started <- struct{}{}:
		default:
		}
		return make(chan time.Time) // blocks until ctx cancelled
	}
	w.backend.SetKeepaliveConfig(cfg)
	if err := w.backend.SetKeepalive(ctx, w.accountID, true); err != nil {
		t.Fatal(err)
	}
	w.backend.StartKeepalive()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("keepalive did not start")
	}

	// Switch to unlinked account -> keepalive must cancel cleanly.
	if err := w.store.SetLast(other.ID); err != nil {
		t.Fatal(err)
	}
	w.backend.AccountChanged()
	w.backend.Close() // Close waits on keepaliveWG; returns immediately only if goroutine exited.
}

func TestTajiduoAccountSwitchDuringRecoveryPersistsRecoveredGrant(t *testing.T) {
	ctx := t.Context()
	w := newSessionLifecycleWorld(t, true)
	other, err := w.store.Save(accounts.Account{Label: "139****0000"}, accounts.Secret{
		DeviceID: strings.Repeat("b", 32), ChannelUID: "43", ChannelToken: "other-game-token",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := w.store.SetLast(w.accountID); err != nil {
		t.Fatal(err)
	}
	if err := w.backend.SetAutoRecover(ctx, w.accountID, true); err != nil {
		t.Fatal(err)
	}

	entered, release := make(chan struct{}), make(chan struct{})
	w.mu.Lock()
	w.refreshMode = "401"
	w.rolesEntered, w.releaseRoles = entered, release
	w.mu.Unlock()

	done := make(chan error, 1)
	go func() { _, err := w.backend.RoleStatus(ctx); done <- err }()
	<-entered

	// Switch to Account B while P1 recovery already exchanged game credentials
	// and is completing read-only role verification.
	if err := w.store.SetLast(other.ID); err != nil {
		close(release)
		t.Fatal(err)
	}
	w.backend.AccountChanged()
	select {
	case err := <-done:
		if err == nil {
			close(release)
			t.Fatal("account switch during recovery returned old account data")
		}
	case <-time.After(time.Second):
		close(release)
		t.Fatal("account switch did not cancel waiting caller during recovery")
	}

	// Now allow recovery verification to finish and verify Account A persisted
	// the recovered DeviceID + RefreshToken cleanly without needing another exchange.
	w.mu.Lock()
	w.refreshMode = "ok"
	w.mu.Unlock()
	close(release)

	if err := w.store.SetLast(w.accountID); err != nil {
		t.Fatal(err)
	}
	w.backend.AccountChanged()
	if _, err := w.backend.RoleStatus(ctx); err != nil {
		t.Fatalf("switched-back account failed after recovery during switch: %v", err)
	}
	saved, err := w.store.UnlockTajiduo(w.accountID)
	if err != nil {
		t.Fatal(err)
	}
	defer saved.Wipe()
	if saved.DeviceID != strings.Repeat("A", 32) {
		t.Fatalf("recovered DeviceID not persisted: got %s, want %s", saved.DeviceID, strings.Repeat("A", 32))
	}
	w.mu.Lock()
	exchanges := w.exchanges
	w.mu.Unlock()
	if exchanges != 1 {
		t.Fatalf("exchanges = %d, want 1 (recovered token should have persisted instead of re-exchanging)", exchanges)
	}
}

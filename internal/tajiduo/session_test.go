package tajiduo

import (
	"context"
	"errors"
	"net/http"
	"sync/atomic"
	"testing"
	"time"
)

func TestDoReadRetryBoundary(t *testing.T) {
	for _, failure := range []error{nil, ErrAuthExpired, ErrNetwork, ErrChallengeRequired, ErrProtocolChanged, ErrIdentityMismatch, ErrNoBoundRole, context.Canceled} {
		var rotations atomic.Int32
		client := fakeClient(t, func(writer http.ResponseWriter, request *http.Request) {
			rotations.Add(1)
			refreshed(writer)
		})
		initial := testAccess()
		initial.ExpiresAt = testTime.Add(time.Hour)
		session := NewSessionWithOptions(client, testGrant(), func(Grant) error { return nil }, SessionOptions{InitialAccess: initial})
		calls := 0
		got, err := DoRead(t.Context(), session, func(ctx context.Context, access Access) (bool, error) {
			calls++
			if failure == nil && calls == 1 {
				return false, ErrAuthExpired
			}
			return failure == nil, failure
		})
		retry := failure == nil || errors.Is(failure, ErrAuthExpired)
		if !errors.Is(err, failure) || got != (failure == nil) || (retry && (calls != 2 || rotations.Load() != 1)) || (!retry && (calls != 1 || rotations.Load() != 0)) {
			t.Errorf("读取边界错误：%v，调用 %d 次，轮换 %d 次", failure, calls, rotations.Load())
		}
		if retry && (session.InvalidateAccess(initial.Token) || session.InvalidateAccess("") || (session.CachedAccess().Token != "") != got) {
			t.Error("旧令牌的失效操作影响了新会话")
		}
	}
}

func TestDoReadDoesNotReplaySameAccess(t *testing.T) {
	initial := testAccess()
	initial.ExpiresAt = testTime.Add(time.Hour)
	client := fakeClient(t, func(writer http.ResponseWriter, request *http.Request) {
		reply(writer, map[string]any{"accessToken": initial.Token, "refreshToken": "rotated"})
	})
	session := NewSessionWithOptions(client, testGrant(), func(Grant) error { return nil }, SessionOptions{InitialAccess: initial})
	calls := 0
	_, err := DoRead(t.Context(), session, func(context.Context, Access) (bool, error) {
		calls++
		return false, ErrAuthExpired
	})
	if !errors.Is(err, ErrAuthExpired) || calls != 1 || session.CachedAccess().Token != "" {
		t.Fatal("不能重用已被拒绝的令牌")
	}
}

func TestSessionRefreshWindow(t *testing.T) {
	var rotations atomic.Int32
	client := fakeClient(t, func(writer http.ResponseWriter, request *http.Request) {
		if rotations.Add(1) == 2 {
			reply(writer, map[string]any{"accessToken": "second", "refreshToken": "next"})
			return
		}
		refreshed(writer)
	})
	session := NewSession(client, testGrant(), func(Grant) error { return nil })
	now := testTime
	client.now = func() time.Time { return now }
	if _, err := session.Access(t.Context()); err != nil {
		t.Fatal(err)
	}
	now = now.Add(55*time.Minute - time.Nanosecond)
	if _, err := session.Access(t.Context()); err != nil || rotations.Load() != 1 {
		t.Fatal("过早刷新")
	}
	now = now.Add(time.Nanosecond)
	results := make(chan error, 10)
	for range 10 {
		go func() {
			_, err := session.Access(t.Context())
			results <- err
		}()
	}
	for range 10 {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
	if rotations.Load() != 2 {
		t.Fatalf("进入窗口后累计轮换次数：%d", rotations.Load())
	}
}

func TestSessionInitiatorCancellation(t *testing.T) {
	started, resume := make(chan struct{}), make(chan struct{})
	var rotations, commits atomic.Int32
	client := fakeClient(t, func(writer http.ResponseWriter, request *http.Request) {
		if rotations.Add(1) == 1 {
			close(started)
			<-resume
		}
		refreshed(writer)
	})
	session := NewSession(client, testGrant(), func(Grant) error { commits.Add(1); return nil })
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { _, err := session.Access(ctx); done <- err }()
	<-started
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("发起方取消：%v", err)
		}
	case <-time.After(time.Second):
		t.Error("发起方仍在等待轮换")
	}
	close(resume)
	if _, err := session.Access(t.Context()); err != nil || rotations.Load() != 1 || commits.Load() != 1 {
		t.Fatal("发起方取消导致轮换丢失或重复")
	}
}

func TestSessionRecoverOnRefreshExpired(t *testing.T) {
	var refreshes, recovers, persists atomic.Int32
	client := fakeClient(t, func(writer http.ResponseWriter, request *http.Request) {
		refreshes.Add(1)
		writer.WriteHeader(http.StatusUnauthorized)
	})
	expired := testGrant()
	recoveredGrant := Grant{
		DeviceID:     "0123456789ABCDEF0123456789ABCDEF",
		CenterUID:    expired.CenterUID,
		RefreshToken: "refresh-recovered-secret",
		LaohuUserID:  expired.LaohuUserID,
		RoleID:       expired.RoleID,
	}
	recoveredAccess := Access{
		Token:       "access-recovered-secret",
		DeviceID:    recoveredGrant.DeviceID,
		CenterUID:   recoveredGrant.CenterUID,
		LaohuUserID: recoveredGrant.LaohuUserID,
		RoleID:      recoveredGrant.RoleID,
		ExpiresAt:   testTime.Add(time.Hour),
	}
	var gotExpired, gotRecovered Grant
	session := NewSessionWithOptions(client, expired, func(Grant) error {
		t.Error("normal persist should not run on recovery")
		return nil
	}, SessionOptions{
		Recover: func(ctx context.Context, g Grant) (Grant, Access, error) {
			recovers.Add(1)
			if g != expired {
				t.Errorf("unexpected expired grant: %+v", g)
			}
			return recoveredGrant, recoveredAccess, nil
		},
		PersistRecovered: func(exp, rec Grant) error {
			persists.Add(1)
			gotExpired, gotRecovered = exp, rec
			return nil
		},
	})
	access, err := session.Access(t.Context())
	if err != nil {
		t.Fatalf("Access after recovery failed: %v", err)
	}
	if access.Token != recoveredAccess.Token || session.Grant() != recoveredGrant || session.NeedsRelink() {
		t.Fatalf("unexpected recovered state: access=%v grant=%v relink=%v", access, session.Grant(), session.NeedsRelink())
	}
	if gotExpired != expired || gotRecovered != recoveredGrant {
		t.Fatal("PersistRecovered received wrong grants")
	}
	if refreshes.Load() != 1 || recovers.Load() != 1 || persists.Load() != 1 {
		t.Fatalf("counts refresh=%d recover=%d persist=%d", refreshes.Load(), recovers.Load(), persists.Load())
	}
	// Cached recovered access must be reused without extra refresh or recovery.
	access2, err := session.Access(t.Context())
	if err != nil || access2.Token != recoveredAccess.Token || refreshes.Load() != 1 || recovers.Load() != 1 {
		t.Fatalf("cached recovered access not reused: err=%v refreshes=%d recovers=%d", err, refreshes.Load(), recovers.Load())
	}
}

func TestSessionRecoverSkippedOnNonAuthErrors(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
		want   error
	}{
		{"challenge", http.StatusTooManyRequests, `{}`, ErrChallengeRequired},
		{"protocol", http.StatusOK, `{"code":1009,"msg":"bad"}`, ErrProtocolChanged},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var recovers atomic.Int32
			client := fakeClient(t, func(writer http.ResponseWriter, request *http.Request) {
				writer.WriteHeader(tc.status)
				_, _ = writer.Write([]byte(tc.body))
			})
			session := NewSessionWithOptions(client, testGrant(), func(Grant) error { return nil }, SessionOptions{
				Recover: func(context.Context, Grant) (Grant, Access, error) {
					recovers.Add(1)
					return Grant{}, Access{}, nil
				},
			})
			if _, err := session.Access(t.Context()); !errors.Is(err, tc.want) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
			if recovers.Load() != 0 {
				t.Fatalf("recover called %d times on non-auth error", recovers.Load())
			}
		})
	}
}

func TestSessionRecoverFailuresAndPersistFailure(t *testing.T) {
	t.Run("persist failure never claims success", func(t *testing.T) {
		client := fakeClient(t, func(writer http.ResponseWriter, request *http.Request) {
			writer.WriteHeader(http.StatusUnauthorized)
		})
		g := testGrant()
		recG := g
		recG.RefreshToken = "refresh-rec"
		recA := Access{Token: "access-rec", DeviceID: recG.DeviceID, CenterUID: recG.CenterUID, LaohuUserID: recG.LaohuUserID, RoleID: recG.RoleID, ExpiresAt: testTime.Add(time.Hour)}
		var calls atomic.Int32
		session := NewSessionWithOptions(client, g, nil, SessionOptions{
			Recover: func(context.Context, Grant) (Grant, Access, error) {
				calls.Add(1)
				return recG, recA, nil
			},
			PersistRecovered: func(Grant, Grant) error {
				return errors.New("disk full")
			},
		})
		a, err := session.Access(t.Context())
		if !errors.Is(err, ErrNeedsRelink) || a.Token != "" || !session.NeedsRelink() {
			t.Fatalf("persist failure must return empty access and ErrNeedsRelink: access=%v err=%v relink=%v", a, err, session.NeedsRelink())
		}
		if session.Grant() != g {
			t.Fatal("in-memory grant mutated after failed recovery persistence")
		}
		// Must be terminal and not retry.
		if a2, err2 := session.Access(t.Context()); !errors.Is(err2, ErrNeedsRelink) || a2.Token != "" || calls.Load() != 1 {
			t.Fatalf("retried after recovery persist failure: access=%v err=%v calls=%d", a2, err2, calls.Load())
		}
	})

	for _, tc := range []struct {
		name     string
		recErr   error
		wantErr  error
		terminal bool
	}{
		{"credential rejected", ErrCredentialRejected, ErrAuthExpired, true},
		{"challenge", ErrChallengeRequired, ErrChallengeRequired, true},
		{"mismatch", ErrIdentityMismatch, ErrIdentityMismatch, true},
		{"no role", ErrNoBoundRole, ErrNoBoundRole, true},
		{"network", ErrNetwork, ErrNetwork, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var recovers atomic.Int32
			client := fakeClient(t, func(writer http.ResponseWriter, request *http.Request) {
				writer.WriteHeader(http.StatusUnauthorized)
			})
			session := NewSessionWithOptions(client, testGrant(), func(Grant) error { return nil }, SessionOptions{
				Recover: func(context.Context, Grant) (Grant, Access, error) {
					recovers.Add(1)
					return Grant{}, Access{}, tc.recErr
				},
			})
			for range 2 {
				_, err := session.Access(t.Context())
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("got %v, want %v", err, tc.wantErr)
				}
			}
			if session.NeedsRelink() != tc.terminal {
				t.Fatalf("NeedsRelink = %v, want %v", session.NeedsRelink(), tc.terminal)
			}
			wantCalls := int32(2)
			if tc.terminal {
				wantCalls = 1
			}
			if recovers.Load() != wantCalls {
				t.Fatalf("recovers = %d, want %d", recovers.Load(), wantCalls)
			}
		})
	}
}

func TestSessionReloadAdoptsRecoveredDeviceID(t *testing.T) {
	var usedDevice string
	client := fakeClient(t, func(writer http.ResponseWriter, request *http.Request) {
		usedDevice = request.Header.Get("deviceid")
		refreshed(writer)
	})
	oldGrant := testGrant()
	reloaded := oldGrant
	reloaded.DeviceID = "0123456789ABCDEF0123456789ABCDEF"
	reloaded.RefreshToken = "refresh-from-other-process"
	session := NewSessionWithOptions(client, oldGrant, func(Grant) error { return nil }, SessionOptions{
		Reload: func(context.Context, Grant) (Grant, error) { return reloaded, nil },
	})
	access, err := session.Access(t.Context())
	if err != nil {
		t.Fatalf("Access failed after cross-process DeviceID recovery: %v", err)
	}
	if usedDevice != reloaded.DeviceID || access.DeviceID != reloaded.DeviceID || session.Grant().DeviceID != reloaded.DeviceID {
		t.Fatalf("did not adopt recovered DeviceID: used=%s access=%s grant=%s", usedDevice, access.DeviceID, session.Grant().DeviceID)
	}
}

func TestSessionRefreshNowCoalescesAndRespectsTerminal(t *testing.T) {
	var rotations atomic.Int32
	client := fakeClient(t, func(writer http.ResponseWriter, request *http.Request) {
		if rotations.Add(1) == 1 {
			refreshed(writer)
			return
		}
		writer.WriteHeader(http.StatusUnauthorized)
	})
	initial := testAccess()
	initial.ExpiresAt = testTime.Add(time.Hour)
	session := NewSessionWithOptions(client, testGrant(), func(Grant) error { return nil }, SessionOptions{InitialAccess: initial})
	// Even though initial access is still fresh locally, RefreshNow performs one rotation.
	if err := session.RefreshNow(t.Context()); err != nil {
		t.Fatalf("RefreshNow failed: %v", err)
	}
	if rotations.Load() != 1 || session.CachedAccess().Token != "access-new-secret" {
		t.Fatalf("rotations=%d token=%s", rotations.Load(), session.CachedAccess().Token)
	}
	// Second RefreshNow hits 401 -> terminal; third RefreshNow must not send another request.
	if err := session.RefreshNow(t.Context()); !errors.Is(err, ErrAuthExpired) {
		t.Fatalf("expected ErrAuthExpired, got %v", err)
	}
	if err := session.RefreshNow(t.Context()); !errors.Is(err, ErrAuthExpired) || rotations.Load() != 2 {
		t.Fatalf("terminal RefreshNow retried: err=%v rotations=%d", err, rotations.Load())
	}
}

func TestSessionLifecycleCancelStillPersistsRotatedGrant(t *testing.T) {
	started, resume := make(chan struct{}), make(chan struct{})
	persisted, finished := make(chan Grant, 1), make(chan struct{})
	client := fakeClient(t, func(writer http.ResponseWriter, request *http.Request) {
		close(started)
		<-resume
		refreshed(writer)
	})
	lifeCtx, cancelLife := context.WithCancel(t.Context())
	session := NewSessionWithOptions(client, testGrant(), func(next Grant) error {
		persisted <- next
		return nil
	}, SessionOptions{
		LifecycleCtx: lifeCtx,
		CommitCtx:    t.Context(),
		BeginRefresh: func() (func(), bool) {
			return func() { close(finished) }, true
		},
	})
	done := make(chan error, 1)
	go func() {
		_, err := session.Access(t.Context())
		done <- err
	}()
	<-started
	cancelLife()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("caller error = %v, want context.Canceled", err)
		}
	case <-time.After(time.Second):
		t.Fatal("caller did not cancel promptly on LifecycleCtx cancellation")
	}
	close(resume)
	select {
	case got := <-persisted:
		if got.RefreshToken != "refresh-new-secret" {
			t.Fatalf("persisted wrong refresh token: %+v", got)
		}
	case <-time.After(time.Second):
		t.Fatal("rotated grant was not persisted after LifecycleCtx cancellation")
	}
	select {
	case <-finished:
	case <-time.After(time.Second):
		t.Fatal("BeginRefresh finish hook did not run")
	}
	if session.CachedAccess().Token != "" {
		t.Fatal("cancelled session exposed cached access token")
	}
	if session.NeedsRelink() {
		t.Fatal("lifecycle cancellation marked session terminal")
	}
}

func TestSessionLifecycleCancelBeforeRefreshSkipsNetwork(t *testing.T) {
	var hits, commits atomic.Int32
	client := fakeClient(t, func(writer http.ResponseWriter, request *http.Request) {
		hits.Add(1)
		refreshed(writer)
	})
	lockEntered := make(chan struct{})
	lifeCtx, cancelLife := context.WithCancel(t.Context())
	session := NewSessionWithOptions(client, testGrant(), func(Grant) error {
		commits.Add(1)
		return nil
	}, SessionOptions{
		LifecycleCtx: lifeCtx,
		CommitCtx:    t.Context(),
		LockRefresh: func(ctx context.Context) (func(), error) {
			close(lockEntered)
			<-ctx.Done()
			return nil, ctx.Err()
		},
	})
	done := make(chan error, 1)
	go func() {
		_, err := session.Access(t.Context())
		done <- err
	}()
	<-lockEntered
	cancelLife()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("got %v, want context.Canceled", err)
		}
	case <-time.After(time.Second):
		t.Fatal("did not abort while waiting on LockRefresh")
	}
	if hits.Load() != 0 || commits.Load() != 0 {
		t.Fatalf("expected zero network/persist calls, got hits=%d commits=%d", hits.Load(), commits.Load())
	}
}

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

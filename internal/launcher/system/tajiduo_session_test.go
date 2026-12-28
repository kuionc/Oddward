//go:build windows

package system

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nerv-base/Oddward/internal/cnlogin/accounts"
	"github.com/nerv-base/Oddward/internal/launcher/state"
)

func TestTajiduoInstancesRefreshInOrder(t *testing.T) {
	world := newCheckInWorld(t, true)
	otherStore, err := accounts.Open(world.db, filepath.Join(world.dir, "accounts"), tajiduoTestProtector{})
	if err != nil {
		t.Fatal(err)
	}
	other := NewTajiduoBackend(world.db, otherStore, world.backend.client, nil, nil)
	defer other.Close()
	started, resume := make(chan struct{}), make(chan struct{})
	world.mu.Lock()
	world.refreshEntered, world.releaseRefresh = started, resume
	world.mu.Unlock()
	done := make(chan error, 2)
	go func() { _, err := world.backend.RoleStatus(t.Context()); done <- err }()
	<-started
	go func() { _, err := other.RoleStatus(t.Context()); done <- err }()
	select {
	case <-done:
		close(resume)
		t.Fatal("第二实例未等待第一实例提交")
	case <-time.After(100 * time.Millisecond):
	}
	close(resume)
	for range 2 {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	restarted := NewTajiduoBackend(world.db, otherStore, world.backend.client, nil, nil)
	defer restarted.Close()
	if _, err := restarted.RoleStatus(t.Context()); err != nil || world.count(func() int { return world.rotations }) != 3 {
		t.Fatal("重启后未使用上次提交的续期凭据")
	}
}

func TestTajiduoAccountSwitchDuringRefresh(t *testing.T) {
	world := newCheckInWorld(t, true)
	other, err := world.store.Save(accounts.Account{Label: "B"}, accounts.Secret{
		DeviceID: strings.Repeat("b", 32), ChannelUID: "43", ChannelToken: "synthetic",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := world.store.SetLast(world.accountID); err != nil {
		t.Fatal(err)
	}
	started, resume := make(chan struct{}), make(chan struct{})
	world.mu.Lock()
	world.refreshEntered, world.releaseRefresh = started, resume
	world.mu.Unlock()
	done := make(chan error, 1)
	go func() { _, err := world.backend.RoleStatus(t.Context()); done <- err }()
	<-started
	if err := world.store.SetLast(other.ID); err != nil {
		close(resume)
		t.Fatal(err)
	}
	world.backend.AccountChanged()
	select {
	case err := <-done:
		if err == nil {
			close(resume)
			t.Fatal("切号后返回旧账号数据")
		}
	case <-time.After(time.Second):
		close(resume)
		t.Fatal("切号未取消旧轮换")
	}
	status, err := world.backend.Status(t.Context())
	if err != nil || status.AccountID != other.ID || status.Linked {
		close(resume)
		t.Fatal("新账号继承了旧关联")
	}

	// Switch back to the original account while the detached rotation is still
	// finishing, then release the server response: the rotated refresh token
	// must be persisted so the original account can continue refreshing without
	// needing relink.
	if err := world.store.SetLast(world.accountID); err != nil {
		close(resume)
		t.Fatal(err)
	}
	world.backend.AccountChanged()
	switchedBack := make(chan error, 1)
	go func() { _, err := world.backend.RoleStatus(t.Context()); switchedBack <- err }()
	close(resume)
	select {
	case err := <-switchedBack:
		if err != nil {
			t.Fatalf("切回原账号后无法继续续期：%v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("切回原账号后刷新超时")
	}
	if world.count(func() int { return world.rotations }) != 2 {
		t.Fatalf("切回原账号后轮换次数 = %d, want 2", world.count(func() int { return world.rotations }))
	}
	saved, err := world.store.UnlockTajiduo(world.accountID)
	if err != nil {
		t.Fatal(err)
	}
	defer saved.Wipe()
	if saved.RefreshToken != "fake-rotated-2" {
		t.Fatalf("切回原账号后落库凭据异常: got %q, want fake-rotated-2", saved.RefreshToken)
	}
}

func TestTajiduoCloseDuringRefreshPersistsRotatedGrant(t *testing.T) {
	world := newCheckInWorld(t, true)
	started, resume := make(chan struct{}), make(chan struct{})
	world.mu.Lock()
	world.refreshEntered, world.releaseRefresh = started, resume
	world.mu.Unlock()

	done := make(chan error, 1)
	go func() { _, err := world.backend.RoleStatus(t.Context()); done <- err }()
	<-started

	closed := make(chan struct{})
	go func() {
		world.backend.Close()
		close(closed)
	}()

	select {
	case err := <-done:
		if err == nil {
			close(resume)
			t.Fatal("退出时旧请求不应返回角色数据")
		}
	case <-time.After(time.Second):
		close(resume)
		t.Fatal("退出未立即取消等待中的请求")
	}

	// Release the server response while Close is draining in-flight rotations.
	close(resume)
	select {
	case <-closed:
	case <-time.After(2 * time.Second):
		t.Fatal("Close 未在轮换落库后及时返回")
	}

	// A fresh backend after restart must reuse the persisted rotated token.
	restarted := NewTajiduoBackend(world.db, world.store, world.backend.client, nil, nil)
	defer restarted.Close()
	if _, err := restarted.RoleStatus(t.Context()); err != nil {
		t.Fatalf("重启后无法使用退出期间落库的新凭据：%v", err)
	}
	if world.count(func() int { return world.rotations }) != 2 {
		t.Fatalf("重启后轮换次数 = %d, want 2", world.count(func() int { return world.rotations }))
	}
}

func TestTajiduoCloseDuringHungRefreshRespectsGraceTimeout(t *testing.T) {
	world := newCheckInWorld(t, true)
	world.backend.closeGrace = 120 * time.Millisecond
	started, resume := make(chan struct{}), make(chan struct{})
	t.Cleanup(func() { close(resume) })
	world.mu.Lock()
	world.refreshEntered, world.releaseRefresh = started, resume
	world.mu.Unlock()

	done := make(chan error, 1)
	go func() { _, err := world.backend.RoleStatus(t.Context()); done <- err }()
	<-started

	closed := make(chan struct{})
	go func() {
		world.backend.Close()
		close(closed)
	}()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("退出时挂起请求不应成功")
		}
	case <-time.After(time.Second):
		t.Fatal("退出未立即取消请求")
	}
	select {
	case <-closed:
	case <-time.After(time.Second):
		t.Fatal("服务端挂死时 Close 未按宽限超时返回")
	}
}

func TestTajiduoConcurrentSignsQueueLocally(t *testing.T) {
	world := newCheckInWorld(t, true)
	started, resume := make(chan struct{}), make(chan struct{})
	world.mu.Lock()
	world.refreshEntered, world.releaseRefresh = started, resume
	world.mu.Unlock()
	done := make(chan bool, 2)
	sign := func(kind state.CheckInKind) {
		out, err := world.backend.Sign(t.Context(), world.accountID, kind, false)
		done <- err == nil && out.Result == state.CheckResultSuccess
	}
	go sign(state.CheckGame)
	<-started
	go sign(state.CheckCommunity)
	select {
	case <-done:
		close(resume)
		t.Fatal("同一启动器的第二项签到被拒绝")
	case <-time.After(250 * time.Millisecond):
	}
	close(resume)
	for range 2 {
		if !<-done {
			t.Error("同一启动器的两项签到未串行完成")
		}
	}
}

func TestTajiduoReadRecovery(t *testing.T) {
	for _, path := range []string{"/apihub/awapi/yh/roleHome", "/apihub/api/getSignState"} {
		world := newCheckInWorld(t, true)
		world.mu.Lock()
		world.rejectPath = path
		world.mu.Unlock()
		if _, err := world.backend.RoleStatus(t.Context()); err != nil {
			t.Error(err)
		}
		snapshot, err := world.backend.CheckInState(t.Context(), true)
		if err != nil || snapshot.NeedsRelink || snapshot.Fail != state.CheckInFailureNone || world.count(func() int { return world.rotations }) != 2 {
			t.Errorf("读取未恢复：%s", path)
		}
	}
}

func TestTajiduoSignAuthNeverReplays(t *testing.T) {
	for kind, path := range map[state.CheckInKind]string{state.CheckGame: "/apihub/awapi/sign", state.CheckCommunity: "/apihub/api/signin"} {
		world := newCheckInWorld(t, true)
		world.mu.Lock()
		world.rejectPath = path
		world.mu.Unlock()
		out, err := world.backend.Sign(t.Context(), world.accountID, kind, false)
		if err != nil || out.Result != state.CheckResultFailed || out.Failure != state.CheckInFailureNone || out.Detail == "" {
			t.Errorf("写入被拒后未提示手动重试：%v", err)
		}
		world.mu.Lock()
		if world.rotations != 2 || world.rejections != 1 || world.gamePosts+world.community != 0 {
			t.Error("写入被重放或未刷新")
		}
		world.mu.Unlock()
	}
}

func TestTajiduoUnlinkDuringRotation(t *testing.T) {
	world := newCheckInWorld(t, true)
	started, resume := make(chan struct{}), make(chan struct{})
	world.mu.Lock()
	world.refreshEntered, world.releaseRefresh = started, resume
	world.mu.Unlock()
	done := make(chan error, 1)
	go func() { _, err := world.backend.RoleStatus(t.Context()); done <- err }()
	<-started
	unlinked := make(chan error, 1)
	go func() { unlinked <- world.backend.Unlink(t.Context(), world.accountID) }()
	select {
	case err := <-unlinked:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(time.Second):
		t.Error("解除关联被网络请求阻塞")
	}
	close(resume)
	if err := <-done; err == nil {
		t.Error("失效请求返回了角色信息")
	}
	// Drain any detached refresh persistence attempt and confirm the unlinked
	// attachment and mirror were not resurrected.
	world.backend.Close()
	if _, err := world.store.UnlockTajiduo(world.accountID); !errors.Is(err, accounts.ErrNoTajiduo) {
		t.Error("解除关联后仍有附件")
	}
	if _, err := os.Stat(filepath.Join(world.dir, "accounts", world.accountID+".tjd")); !errors.Is(err, os.ErrNotExist) {
		t.Error("解除关联后仍有镜像")
	}
}

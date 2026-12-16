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
	defer close(resume)
	if err := world.store.SetLast(other.ID); err != nil {
		t.Fatal(err)
	}
	world.backend.AccountChanged()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("切号后返回旧账号数据")
		}
	case <-time.After(time.Second):
		t.Fatal("切号未取消旧轮换")
	}
	status, err := world.backend.Status(t.Context())
	if err != nil || status.AccountID != other.ID || status.Linked {
		t.Fatal("新账号继承了旧关联")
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
	if _, err := world.store.UnlockTajiduo(world.accountID); !errors.Is(err, accounts.ErrNoTajiduo) {
		t.Error("解除关联后仍有附件")
	}
	if _, err := os.Stat(filepath.Join(world.dir, "accounts", world.accountID+".tjd")); !errors.Is(err, os.ErrNotExist) {
		t.Error("解除关联后仍有镜像")
	}
}

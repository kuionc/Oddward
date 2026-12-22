// SPDX-License-Identifier: GPL-3.0-or-later

package state

import "testing"

func TestLibraryMigrationConfirmation(t *testing.T) {
	m := InitialNormal()
	m.Overlay = GameSettings
	m.Managed = ManagedState{Root: "source", Phase: ManagedReady}
	m, fx := Reduce(m, Event{Kind: LibraryMigrate})
	if len(fx) != 1 {
		t.Fatal("没有选择迁移目标")
	}
	token := fx[0].Token
	m, fx = Reduce(m, Event{Kind: LibraryPicked, Token: token, Path: "target"})
	if len(fx) != 0 || m.Managed.Root != "source" {
		t.Fatal("未经确认开始迁移")
	}
	m, fx = Reduce(m, Event{Kind: LibraryConfirm})
	if len(fx) != 1 {
		t.Fatal("无法确认")
	}
	if next, fx := Reduce(m, Event{Kind: InstallVerifyRequest}); len(fx) > 0 || next.Download != m.Download {
		t.Fatal("同时校验")
	}
	stale, _ := Reduce(m, Event{Kind: LibraryFinished, Token: token})
	if stale.Managed.Root != "source" {
		t.Fatal("接受过期回调")
	}
	m, _ = Reduce(m, Event{Kind: LibraryFinished, Token: fx[0].Token})
	if m.Managed.Root != "target" {
		t.Fatal("未更新目录")
	}
}

func TestWorldPlanAndCancel(t *testing.T) {
	m := InitialNormal()
	m.Overlay = GameSettings
	m.Managed.Phase = ManagedUnlocated
	m, fx := Reduce(m, Event{Kind: LibraryWorld})
	if len(fx) != 1 {
		t.Fatal("独立下载应允许无来源")
	}
	m, fx = Reduce(m, Event{Kind: LibraryPicked, Token: fx[0].Token, Path: "target"})
	if len(fx) != 1 || fx[0].Confirmed {
		t.Fatal("没有预览")
	}
	m, fx = Reduce(m, Event{Kind: LibraryFinished, Token: fx[0].Token, LibraryResult: LibraryResult{Download: 123}})
	if len(fx) != 0 || !m.Library.Confirm || m.Library.Result.Download != 123 {
		t.Fatal("没有确认")
	}
	m, fx = Reduce(m, Event{Kind: LibraryConfirm})
	if len(fx) != 1 || !fx[0].Confirmed {
		t.Fatal("未执行")
	}
	m, fx = Reduce(m, Event{Kind: LibraryCancel})
	if !m.Library.Busy || fx[0].Kind != StopLibraryTask {
		t.Fatal("取消应等待结果")
	}
	m, _ = Reduce(m, Event{Kind: LibraryFinished, Token: m.Library.Token, Message: "已取消"})
	if m.Library.Busy || m.Managed.Root != "" {
		t.Fatal("取消后目录错误")
	}
}

func TestUsageDismissIgnoresLateResult(t *testing.T) {
	m := InitialNormal()
	m.Overlay = GameSettings
	m.Managed.Root = "source"
	m, fx := Reduce(m, Event{Kind: LibraryUsage})
	token := fx[0].Token
	m, _ = Reduce(m, Event{Kind: Dismiss})
	m, _ = Reduce(m, Event{Kind: OpenOverlay, Overlay: GameSettings})
	m, _ = Reduce(m, Event{Kind: LibraryFinished, Token: token})
	if m.Library.DialogOpen() {
		t.Fatal("重新打开游戏管理不应弹出此前的占用统计")
	}
}

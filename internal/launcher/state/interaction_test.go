// SPDX-License-Identifier: GPL-3.0-or-later

package state

import (
	"testing"
	"time"
)

func TestGalleryFilmMode(t *testing.T) {
	m := Model{Page: Gallery}
	m, _ = Reduce(m, Event{Kind: GallerySetViewMode, Gallery: GalleryPayload{ViewMode: GalleryViewFilm}})
	if m.Gallery.ViewMode != GalleryViewFilm {
		t.Fatal("不能切换到底片")
	}
}

func TestUndoFinishedPlayTime(t *testing.T) {
	now := time.Unix(100, 0)
	m := Model{Overlay: OverlayPlayTime}
	m.PlayTime.ConfirmDeleteID = 17
	m, fx := Reduce(m, Event{Kind: PlayTimeConfirmDelete})
	m, _ = Reduce(m, Event{Kind: PlayTimeDeleted, Token: fx[0].Token, Now: now, PlayTime: PlayTimePayload{SessionID: 17}})
	undo := Event{Kind: PlayTimeUndo, Now: now.Add(time.Second)}
	pending, fx := Reduce(m, undo)
	if len(fx) != 1 || fx[0].PlayTime.SessionID != 17 || !pending.PlayTime.Busy {
		t.Fatal("未发起恢复")
	}
	if _, fx = Reduce(pending, undo); len(fx) != 0 {
		t.Fatal("重复恢复")
	}
	undo.Now = now.Add(10 * time.Second)
	if _, fx = Reduce(m, undo); len(fx) != 0 {
		t.Fatal("已过期")
	}
}

func TestEnergyThresholdOnFreshSample(t *testing.T) {
	m := Model{Page: LauncherSettings}
	m.CheckIn = CheckInState{Linked: true, AccountID: "a", RoleID: "role"}
	m, fx := Reduce(m, Event{Kind: StationThreshold, StationIndex: 90})
	if len(fx) != 1 {
		t.Fatal("未保存提醒")
	}
	sample := func(value int, stamp int64) bool {
		m.CheckIn.StatusToken++
		prev := m
		role := CheckInRole{RoleID: "role", Stamina: value, StaminaMax: 200, FetchedAt: time.Unix(stamp, 0)}
		m, _ = Reduce(m, Event{Kind: CheckInStatusLoaded, Token: m.CheckIn.StatusToken, Check: CheckInPayload{Role: role}})
		m.CollectNotice(&prev, role.FetchedAt)
		return m.Station.Notices != prev.Station.Notices
	}
	if sample(100, 1) || !sample(185, 2) || sample(190, 3) || sample(80, 1) || sample(191, 4) {
		t.Fatal("重复或过期读数触发提醒")
	}
	if sample(90, 5) || !sample(180, 6) {
		t.Fatal("未再次越线")
	}
	m.CheckIn.AccountID = "b"
	if sample(10, 7) || sample(199, 8) {
		t.Fatal("串账号")
	}
}

func TestPlayTimeUndoAfterReopen(t *testing.T) {
	now := time.Unix(100, 0)
	m := Model{PlayTime: PlayTimeState{UndoID: 1, UndoUntil: now.Add(time.Second)}}
	m, _ = Reduce(m, Event{Kind: PlayTimeOpen, Now: now})
	if m.PlayTime.Notice == "" {
		t.Fatal("再次打开无法撤销")
	}
}

func TestVerificationBelongsToRoot(t *testing.T) {
	m := InitialNormal()
	m.Managed.Root = "source"
	m.Download.Request = 1
	m.Download.operation = downloadOperationVerify
	_, fx := Reduce(m, Event{Kind: InstallVerified, Token: 1, Message: "1.6", Now: time.Unix(100, 0)})
	for _, f := range fx {
		if f.Kind == PersistStation {
			return
		}
	}
	t.Fatal("未记录本次成功校验")
}

func TestNoticeTimeAndReadState(t *testing.T) {
	m := InitialNormal()
	m.Station.Notifications = true
	m.Station.NightQuiet = true
	now := time.Date(2026, 12, 22, 23, 45, 0, 0, time.Local)
	before := m
	m.Download.Phase = DownloadDone
	if _, show := m.CollectNotice(&before, now); show {
		t.Fatal("夜间通知应静默")
	}
	before = m
	m.Managed.Phase = ManagedFailed
	m.CollectNotice(&before, now.Add(time.Hour))
	if m.Station.UnreadCount() != 2 || m.Station.Notices[1].At != now {
		t.Fatal("跨日后未保留通知时间或顺序")
	}
	m.Overlay = NotificationCenter
	m, _ = Reduce(m, Event{Kind: StationRead, StationIndex: 1})
	if m.Station.UnreadCount() != 1 || m.Station.Notices[0].Read {
		t.Fatal("单条已读误改其他通知")
	}
}

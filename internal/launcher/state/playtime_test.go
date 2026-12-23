// SPDX-License-Identifier: GPL-3.0-or-later

package state

import (
	"testing"
	"time"
)

func TestPlayTimeLoadDuringStorageScan(t *testing.T) {
	scanning, scan := Reduce(InitialNormal(), Event{Kind: StorageScanRequested})
	loading, load := Reduce(scanning, Event{Kind: PlayTimeLoad})
	if !loading.PlayTime.Loading || loading.Storage != scanning.Storage || loading.Storage.Phase != StorageScanning {
		t.Fatalf("unexpected concurrent load: playtime=%+v storage=%+v", loading.PlayTime, loading.Storage)
	}
	if len(scan) != 1 || len(load) != 1 || scan[0].Kind != EffectStorageScan || load[0].Kind != EffectPlayTimeLoad || scan[0].Kind == load[0].Kind {
		t.Fatalf("expected independent effects: scan=%+v load=%+v", scan, load)
	}
}

func TestPlayTimeOpenPeriodStepDeleteAndExportRules(t *testing.T) {
	now := time.Date(2026, 12, 16, 18, 0, 0, 0, time.Local)
	m := InitialNormal()

	// Opening playtime overlay requests a load initialized to current year/month.
	m, fx := Reduce(m, Event{Kind: PlayTimeOpen, Now: now})
	if m.Overlay != OverlayPlayTime || !m.PlayTime.Loading || m.PlayTime.SelectedYear != 2026 || m.PlayTime.SelectedMonth != 12 {
		t.Fatalf("after PlayTimeOpen: overlay=%v state=%+v", m.Overlay, m.PlayTime)
	}
	if len(fx) != 1 || fx[0].Kind != EffectPlayTimeLoad || fx[0].PlayTime.Year != 2026 || fx[0].PlayTime.Month != 12 {
		t.Fatalf("expected EffectPlayTimeLoad, got %+v", fx)
	}

	// Stale token load is ignored.
	m, _ = Reduce(m, Event{Kind: PlayTimeLoaded, Token: fx[0].Token - 1, PlayTime: PlayTimePayload{Running: true}})
	if m.PlayTime.Loaded || m.PlayTime.ActiveRunning {
		t.Fatal("stale load token was not ignored")
	}

	// Matching load completes cleanly.
	started := now.Add(-15 * time.Minute)
	m, _ = Reduce(m, Event{Kind: PlayTimeLoaded, Token: fx[0].Token, PlayTime: PlayTimePayload{Running: true, StartedAt: started}})
	if !m.PlayTime.Loaded || m.PlayTime.Loading || !m.PlayTime.ActiveRunning || !m.PlayTime.ActiveStartedAt.Equal(started) {
		t.Fatalf("after PlayTimeLoaded: %+v", m.PlayTime)
	}

	// Switching calendar mode to month & stepping forward rolls Dec 2026 -> Jan 2027.
	m, fx = Reduce(m, Event{Kind: PlayTimeSelectCalendarMode, Now: now, PlayTime: PlayTimePayload{CalendarMode: PlayTimeCalMonth}})
	if m.PlayTime.CalendarMode != PlayTimeCalMonth || len(fx) != 1 || fx[0].Kind != EffectPlayTimeLoad {
		t.Fatalf("calendar mode switch: state=%+v fx=%+v", m.PlayTime, fx)
	}
	m, fx = Reduce(m, Event{Kind: PlayTimeStepPeriod, PlayTime: PlayTimePayload{Step: 1}})
	if m.PlayTime.SelectedYear != 2027 || m.PlayTime.SelectedMonth != 1 || len(fx) != 1 || fx[0].PlayTime.Month != 1 {
		t.Fatalf("month rollover failed: year=%d month=%d fx=%+v", m.PlayTime.SelectedYear, m.PlayTime.SelectedMonth, fx)
	}
	m, _ = Reduce(m, Event{Kind: PlayTimeStepPeriod, PlayTime: PlayTimePayload{Step: -1}})
	if m.PlayTime.SelectedYear != 2026 || m.PlayTime.SelectedMonth != 12 {
		t.Fatalf("month rollback failed: year=%d month=%d", m.PlayTime.SelectedYear, m.PlayTime.SelectedMonth)
	}

	// Delete confirmation guards Dismiss first, then confirms and reloads.
	m, fx = Reduce(m, Event{Kind: PlayTimeRequestDelete, PlayTime: PlayTimePayload{SessionID: 42}})
	if m.PlayTime.ConfirmDeleteID != 42 || len(fx) != 0 {
		t.Fatalf("request delete: state=%+v fx=%+v", m.PlayTime, fx)
	}
	m, _ = Reduce(m, Event{Kind: Dismiss})
	if m.Overlay != OverlayPlayTime || m.PlayTime.ConfirmDeleteID != 0 {
		t.Fatalf("first dismiss must cancel delete confirm without closing dialog: overlay=%v confirm=%d", m.Overlay, m.PlayTime.ConfirmDeleteID)
	}
	m, _ = Reduce(m, Event{Kind: PlayTimeRequestDelete, PlayTime: PlayTimePayload{SessionID: 42}})
	m, fx = Reduce(m, Event{Kind: PlayTimeConfirmDelete})
	if !m.PlayTime.Busy || m.PlayTime.ConfirmDeleteID != 0 || len(fx) != 1 || fx[0].Kind != EffectPlayTimeDelete || fx[0].PlayTime.SessionID != 42 {
		t.Fatalf("confirm delete: state=%+v fx=%+v", m.PlayTime, fx)
	}
	m, fx = Reduce(m, Event{Kind: PlayTimeDeleted, Token: fx[0].Token})
	if m.PlayTime.Busy || m.PlayTime.Notice == "" || len(fx) != 1 || fx[0].Kind != EffectPlayTimeLoad {
		t.Fatalf("deleted must reload snapshot: state=%+v fx=%+v", m.PlayTime, fx)
	}

	// Export flow: pick -> cancel clears busy; pick -> path triggers export.
	m, fx = Reduce(m, Event{Kind: PlayTimeRequestExport, PlayTime: PlayTimePayload{ExportFormat: PlayTimeExportCSV}})
	if !m.PlayTime.Busy || len(fx) != 1 || fx[0].Kind != EffectPlayTimePickExport || fx[0].PlayTime.ExportFormat != PlayTimeExportCSV {
		t.Fatalf("request export: state=%+v fx=%+v", m.PlayTime, fx)
	}
	m, fx = Reduce(m, Event{Kind: PlayTimeExportPicked, Token: fx[0].Token, Path: ""})
	if m.PlayTime.Busy || len(fx) != 0 {
		t.Fatalf("cancelled export pick must reset busy: state=%+v fx=%+v", m.PlayTime, fx)
	}
	m, fx = Reduce(m, Event{Kind: PlayTimeRequestExport, PlayTime: PlayTimePayload{ExportFormat: PlayTimeExportJSON}})
	m, fx = Reduce(m, Event{Kind: PlayTimeExportPicked, Token: fx[0].Token, Path: `C:\tmp\out.json`})
	if len(fx) != 1 || fx[0].Kind != EffectPlayTimeExport || fx[0].PlayTime.Path != `C:\tmp\out.json` {
		t.Fatalf("export picked: fx=%+v", fx)
	}
	m, _ = Reduce(m, Event{Kind: PlayTimeExported, Token: fx[0].Token})
	if m.PlayTime.Busy || m.PlayTime.NoticeIsError || m.PlayTime.Notice == "" {
		t.Fatalf("exported state: %+v", m.PlayTime)
	}

	// Dismiss closes dialog cleanly when no delete confirmation is open.
	m, _ = Reduce(m, Event{Kind: Dismiss})
	if m.Overlay != NoOverlay {
		t.Fatalf("dismiss must close OverlayPlayTime, got %v", m.Overlay)
	}
}

func TestPlayTimeConcurrentLoadDoesNotStrandBusyOrErrorBanner(t *testing.T) {
	now := time.Date(2026, 12, 16, 18, 0, 0, 0, time.Local)
	m := InitialNormal()
	m, fx := Reduce(m, Event{Kind: PlayTimeOpen, Now: now})
	m, _ = Reduce(m, Event{Kind: PlayTimeLoaded, Token: fx[0].Token})

	// 1) Interleaved PlayTimeLoad during delete must NOT drop PlayTimeDeleted or strand Busy.
	m, _ = Reduce(m, Event{Kind: PlayTimeRequestDelete, PlayTime: PlayTimePayload{SessionID: 99}})
	m, delFX := Reduce(m, Event{Kind: PlayTimeConfirmDelete})
	if !m.PlayTime.Busy || len(delFX) != 1 || delFX[0].Kind != EffectPlayTimeDelete {
		t.Fatalf("expected delete effect: state=%+v fx=%+v", m.PlayTime, delFX)
	}
	// Backend notify() or midnight tick fires PlayTimeLoad before PlayTimeDeleted arrives.
	m, loadFX := Reduce(m, Event{Kind: PlayTimeLoad, Now: now})
	m, _ = Reduce(m, Event{Kind: PlayTimeLoaded, Token: loadFX[0].Token})
	m, reloadFX := Reduce(m, Event{Kind: PlayTimeDeleted, Token: delFX[0].Token})
	if m.PlayTime.Busy || m.PlayTime.Notice == "" || len(reloadFX) != 1 || reloadFX[0].Kind != EffectPlayTimeLoad {
		t.Fatalf("interleaved load stranded delete Busy: state=%+v fx=%+v", m.PlayTime, reloadFX)
	}

	// 2) Interleaved PlayTimeLoad during export pick & write must NOT drop export completion.
	m, expFX := Reduce(m, Event{Kind: PlayTimeRequestExport, PlayTime: PlayTimePayload{ExportFormat: PlayTimeExportJSON}})
	m, loadFX = Reduce(m, Event{Kind: PlayTimeLoad, Now: now})
	m, _ = Reduce(m, Event{Kind: PlayTimeLoaded, Token: loadFX[0].Token})
	m, writeFX := Reduce(m, Event{Kind: PlayTimeExportPicked, Token: expFX[0].Token, Path: `C:\tmp\playtime.json`})
	if len(writeFX) != 1 || writeFX[0].Kind != EffectPlayTimeExport {
		t.Fatalf("interleaved load dropped PlayTimeExportPicked: state=%+v fx=%+v", m.PlayTime, writeFX)
	}
	m, loadFX = Reduce(m, Event{Kind: PlayTimeLoad, Now: now})
	m, _ = Reduce(m, Event{Kind: PlayTimeLoaded, Token: loadFX[0].Token})
	m, _ = Reduce(m, Event{Kind: PlayTimeExported, Token: writeFX[0].Token})
	if m.PlayTime.Busy || m.PlayTime.NoticeIsError || m.PlayTime.Notice == "" {
		t.Fatalf("interleaved load stranded export Busy: %+v", m.PlayTime)
	}

	// 3) PlayTimeClearNotice must also dismiss a load Error banner.
	m, failLoadFX := Reduce(m, Event{Kind: PlayTimeLoad, Now: now})
	m, _ = Reduce(m, Event{Kind: PlayTimeLoadFailed, Token: failLoadFX[0].Token, Message: "读取失败"})
	if m.PlayTime.Error != "读取失败" {
		t.Fatalf("expected load error, got %q", m.PlayTime.Error)
	}
	m, _ = Reduce(m, Event{Kind: PlayTimeClearNotice})
	if m.PlayTime.Error != "" || m.PlayTime.Notice != "" || m.PlayTime.NoticeIsError {
		t.Fatalf("PlayTimeClearNotice must clear Error too: %+v", m.PlayTime)
	}
}

func TestFormatPlayTimeHelpers(t *testing.T) {
	source := func(v string) string { return v }
	if got := FormatPlayTimePill(0, source); got != "0 分钟" {
		t.Fatalf("pill 0 = %q", got)
	}
	if got := FormatPlayTimePill(45*time.Second, source); got != "< 1 分钟" {
		t.Fatalf("pill 45s = %q", got)
	}
	if got := FormatPlayTimePill(42*time.Minute, source); got != "42 分钟" {
		t.Fatalf("pill 42m = %q", got)
	}
	if got := FormatPlayTimePill(12*time.Hour+30*time.Minute, source); got != "12.5 小时" {
		t.Fatalf("pill 12.5h = %q", got)
	}
	if got := FormatPlayTimePill(128*time.Hour+40*time.Minute, source); got != "128 小时" {
		t.Fatalf("pill 128h = %q", got)
	}
	if got := FormatPlayTimeLive(14*time.Minute + 7*time.Second); got != "14:07" {
		t.Fatalf("live 14m7s = %q", got)
	}
	if got := FormatPlayTimeLive(2*time.Hour + 5*time.Minute); got != "2h 05m" {
		t.Fatalf("live 2h5m = %q", got)
	}
	if got := FormatPlayTimeFull(2*time.Hour+15*time.Minute, source); got != "2 小时 15 分钟" {
		t.Fatalf("full 2h15m = %q", got)
	}
	if got := FormatPlayTimeShort(2*time.Hour + 5*time.Minute); got != "2h 5m" {
		t.Fatalf("short 2h5m = %q", got)
	}
}

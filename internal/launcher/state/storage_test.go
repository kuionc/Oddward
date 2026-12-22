// SPDX-License-Identifier: GPL-3.0-or-later

package state

import "testing"

func TestStorageScanAndClearLifecycle(t *testing.T) {
	m := Initial()
	m.Page = LauncherSettings
	m.SettingsSection = SettingsFiles

	// Requesting a scan enters StorageScanning and emits one fenced effect.
	next, fx := Reduce(m, Event{Kind: StorageScanRequested})
	if next.Storage.Phase != StorageScanning || len(fx) != 1 || fx[0].Kind != EffectStorageScan || fx[0].Token == 0 {
		t.Fatalf("scan start = %+v fx=%+v", next.Storage, fx)
	}
	tok := fx[0].Token

	// Duplicate scan or clear while scanning is ignored.
	if dup, dupFx := Reduce(next, Event{Kind: StorageScanRequested}); len(dupFx) != 0 || dup.Storage.Token != tok {
		t.Fatalf("duplicate scan must be ignored: %+v fx=%+v", dup.Storage, dupFx)
	}
	if clr, clrFx := Reduce(next, Event{Kind: StorageClearRequested, Storage: StoragePayload{Kind: StorageCacheAll}}); len(clrFx) != 0 || clr.Storage.Phase != StorageScanning {
		t.Fatalf("clear during scan must be ignored: %+v fx=%+v", clr.Storage, clrFx)
	}

	// Stale token is ignored.
	usage := StorageUsage{
		CoreBytes:  12 << 20,
		OtherBytes: 3 << 20,
		CacheBytes: [StorageCacheKinds]int64{40 << 20, 10 << 20, 5 << 20, 2 << 20, 1 << 20},
		CacheFiles: [StorageCacheKinds]int{3, 42, 18, 9, 4},
	}
	if stale, _ := Reduce(next, Event{Kind: StorageScanned, Token: tok + 99, Storage: StoragePayload{Usage: usage}}); stale.Storage.Loaded {
		t.Fatal("stale scan response must be dropped")
	}

	// Matching scan settles into StorageReady with real byte counts.
	next, _ = Reduce(next, Event{Kind: StorageScanned, Token: tok, Storage: StoragePayload{Usage: usage}})
	if next.Storage.Phase != StorageReady || !next.Storage.Loaded || next.Storage.Usage != usage {
		t.Fatalf("scanned state = %+v", next.Storage)
	}
	if got, want := next.Storage.Usage.TotalCacheBytes(), int64(58<<20); got != want {
		t.Fatalf("TotalCacheBytes = %d, want %d", got, want)
	}
	if got, want := next.Storage.Usage.TotalBytes(), int64(73<<20); got != want {
		t.Fatalf("TotalBytes = %d, want %d", got, want)
	}

	// Clearing a single category emits EffectStorageClear with that target.
	next, fx = Reduce(next, Event{Kind: StorageClearRequested, Storage: StoragePayload{Kind: StorageCacheMedia}})
	if next.Storage.Phase != StorageClearing || next.Storage.ClearingKind != StorageCacheMedia || len(fx) != 1 || fx[0].Kind != EffectStorageClear || fx[0].StorageKind != StorageCacheMedia {
		t.Fatalf("clear start = %+v fx=%+v", next.Storage, fx)
	}
	clearTok := fx[0].Token

	// Clearing again while in flight is ignored.
	if dup, dupFx := Reduce(next, Event{Kind: StorageClearRequested, Storage: StoragePayload{Kind: StorageCacheIcons}}); len(dupFx) != 0 || dup.Storage.Token != clearTok {
		t.Fatalf("concurrent clear must be ignored: %+v fx=%+v", dup.Storage, dupFx)
	}

	// Completion updates usage and records freed bytes.
	after := usage
	after.CacheBytes[StorageCacheMedia] = 0
	after.CacheFiles[StorageCacheMedia] = 0
	next, _ = Reduce(next, Event{Kind: StorageCleared, Token: clearTok, Storage: StoragePayload{Kind: StorageCacheMedia, Usage: after, FreedBytes: 40 << 20}})
	if next.Storage.Phase != StorageReady || !next.Storage.ClearedOnce || next.Storage.LastCleared != 40<<20 || next.Storage.Usage != after {
		t.Fatalf("after clear = %+v", next.Storage)
	}

	// Refreshing after a clear resets the stale "已释放" notice.
	refresh, refreshFx := Reduce(next, Event{Kind: StorageScanRequested})
	if refresh.Storage.ClearedOnce || refresh.Storage.LastCleared != 0 || len(refreshFx) != 1 {
		t.Fatalf("refresh must reset ClearedOnce/LastCleared: %+v fx=%+v", refresh.Storage, refreshFx)
	}

	// Clearing logs independently emits EffectStorageClear for StorageCacheLogs.
	logsClear, logsFx := Reduce(next, Event{Kind: StorageClearRequested, Storage: StoragePayload{Kind: StorageCacheLogs}})
	if logsClear.Storage.Phase != StorageClearing || logsClear.Storage.ClearingKind != StorageCacheLogs || len(logsFx) != 1 || logsFx[0].Kind != EffectStorageClear || logsFx[0].StorageKind != StorageCacheLogs {
		t.Fatalf("logs clear start = %+v fx=%+v", logsClear.Storage, logsFx)
	}

	// Requesting clear on an already-empty category is a no-op.
	if noop, noopFx := Reduce(next, Event{Kind: StorageClearRequested, Storage: StoragePayload{Kind: StorageCacheMedia}}); len(noopFx) != 0 || noop.Storage.Phase != StorageReady {
		t.Fatalf("empty category clear should be no-op: %+v fx=%+v", noop.Storage, noopFx)
	}
}

func TestStorageFailurePreservesLastMeasuredUsage(t *testing.T) {
	m := Initial()
	m.Page = LauncherSettings
	m.SettingsSection = SettingsFiles
	m, fx := Reduce(m, Event{Kind: StorageScanRequested})
	usage := StorageUsage{CoreBytes: 1024, CacheBytes: [StorageCacheKinds]int64{2048, 0, 0, 0, 0}}
	m, _ = Reduce(m, Event{Kind: StorageScanned, Token: fx[0].Token, Storage: StoragePayload{Usage: usage}})

	m, fx = Reduce(m, Event{Kind: StorageClearRequested, Storage: StoragePayload{Kind: StorageCacheAll}})
	m, _ = Reduce(m, Event{Kind: StorageClearFailed, Token: fx[0].Token, Message: "部分文件正在使用"})
	if m.Storage.Phase != StorageFailed || !m.Storage.Loaded || m.Storage.Usage != usage || m.Storage.Error != "部分文件正在使用" {
		t.Fatalf("failed clear without fresh usage should preserve last usage: %+v", m.Storage)
	}

	// When a partial clear fails AFTER re-measuring disk usage (HasUsage=true),
	// the UI must immediately reflect the fresh post-clear bytes.
	partialUsage := StorageUsage{CoreBytes: 1024, CacheBytes: [StorageCacheKinds]int64{512, 0, 0, 0, 0}}
	m, fx = Reduce(m, Event{Kind: StorageClearRequested, Storage: StoragePayload{Kind: StorageCacheAll}})
	m, _ = Reduce(m, Event{Kind: StorageClearFailed, Token: fx[0].Token, Message: "仍有文件占用", Storage: StoragePayload{Usage: partialUsage, HasUsage: true}})
	if m.Storage.Phase != StorageFailed || !m.Storage.Loaded || m.Storage.Usage != partialUsage || m.Storage.Error != "仍有文件占用" {
		t.Fatalf("partial failed clear should update displayed usage: %+v", m.Storage)
	}
}

func TestStorageRejectsInvalidKind(t *testing.T) {
	m := Initial()
	m.Storage.Loaded = true
	m.Storage.Phase = StorageReady
	m.Storage.Usage.CacheBytes[StorageCacheIcons] = 4096
	next, fx := Reduce(m, Event{Kind: StorageClearRequested, Storage: StoragePayload{Kind: StorageCacheKinds}})
	if len(fx) != 0 || next.Storage.Phase != StorageReady {
		t.Fatalf("invalid cache kind must be ignored: %+v fx=%+v", next.Storage, fx)
	}
}

func TestStoragePreviewCancel(t *testing.T) {
	m := InitialNormal()
	m.Page = LauncherSettings
	m.SettingsSection = SettingsFiles
	m.Storage.Loaded = true
	m.Storage.Usage.CacheBytes[StorageCacheLogs] = 42
	next, fx := Reduce(m, Event{Kind: StoragePreviewClear, Storage: StoragePayload{Kind: StorageCacheLogs}})
	if len(fx) != 0 || !next.Storage.Confirming {
		t.Fatal("应先展示清理确认")
	}
	next, fx = Reduce(next, Event{Kind: Dismiss})
	if len(fx) != 0 || next != m {
		t.Fatal("取消清理应返回文件设置")
	}
	if next, fx = Reduce(next, Event{Kind: StorageConfirmClear}); len(fx) != 0 || next != m {
		t.Fatal("已取消的确认不能清理缓存")
	}
}

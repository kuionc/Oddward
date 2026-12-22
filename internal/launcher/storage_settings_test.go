// SPDX-License-Identifier: GPL-3.0-or-later

package launcher

import (
	"context"
	"errors"
	"image/color"
	"sync"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/nerv-base/Oddward/internal/launcher/state"
)

type fakeStorageBackend struct {
	mu           sync.Mutex
	usage        state.StorageUsage
	scans        int
	clears       []state.StorageCacheKind
	err          error
	partialAfter bool
}

func (f *fakeStorageBackend) Scan(_ context.Context) (state.StorageUsage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.scans++
	return f.usage, f.err
}

func (f *fakeStorageBackend) Clear(_ context.Context, kind state.StorageCacheKind) (int64, state.StorageUsage, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.clears = append(f.clears, kind)
	if f.err != nil {
		if f.partialAfter && kind.Valid() {
			freed := f.usage.CacheBytes[kind] / 2
			f.usage.CacheBytes[kind] -= freed
			return freed, f.usage, true, f.err
		}
		return 0, state.StorageUsage{}, false, f.err
	}
	freed := f.usage.ClearableBytes(kind)
	if kind == state.StorageCacheAll {
		f.usage.CacheBytes = [state.StorageCacheKinds]int64{}
		f.usage.CacheFiles = [state.StorageCacheKinds]int{}
	} else if kind.Valid() {
		f.usage.CacheBytes[kind] = 0
		f.usage.CacheFiles[kind] = 0
	}
	return freed, f.usage, true, nil
}

func (f *fakeStorageBackend) snapshot() (scans int, clears []state.StorageCacheKind) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.scans, append([]state.StorageCacheKind(nil), f.clears...)
}

func TestSettingsFilesScansUsageAndClearsCaches(t *testing.T) {
	m := normalFixture(state.ManagedReady)
	m.ReducedMotion = true
	s := NewShell(m)
	defer s.Dispose()
	s.DataDir = `C:\Users\demo\AppData\Roaming\Oddward`
	s.LocalDataDir = `C:\Users\demo\AppData\Local\Oddward`
	s.LogsDir = `C:\Users\demo\AppData\Local\Oddward\logs`
	var openedFolder string
	s.OpenFolder = func(path string) { openedFolder = path }
	if pixels, err := decodeWishIcon(bannerTestImage(t, 24, 24, false, color.RGBA{90, 160, 220, 255})); err == nil {
		s.wishIcons.remember("1001", ui.NewBitmap(pixels))
	}
	fake := &fakeStorageBackend{
		usage: state.StorageUsage{
			CoreBytes:  18 << 20,
			OtherBytes: 2 << 20,
			CacheBytes: [state.StorageCacheKinds]int64{
				48 << 20, // media
				24 << 20, // gallery thumbs
				6 << 20,  // icons
				4 << 20,  // news & release notes
				2 << 20,  // launcher diagnostic logs
			},
			CacheFiles: [state.StorageCacheKinds]int{3, 84, 36, 12, 4},
		},
	}
	s.StorageBackend = fake

	tt := ui.NewTester(s.View, 1280, 720)
	if err := tt.Click("启动器设置"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("文件"); err != nil {
		t.Fatal(err)
	}

	waitCheckIn(t, tt, func() bool {
		return s.Model.Storage.Loaded && s.Model.Storage.Phase == state.StorageReady
	})
	tt.Frame()

	for _, want := range []string{"存储占用与缓存", "104.0 MB", "背景媒体缓存", "相册缩略图缓存", "角色与物品图标缓存", "公告与更新缓存", "运行日志", "核心数据（受保护）"} {
		if !tt.HasText(want) {
			t.Fatalf("settings files missing %q", want)
		}
	}

	// Clear only launcher diagnostic logs.
	if err := tt.Click("清理运行日志"); err != nil {
		t.Fatalf("could not click logs clear button: %v", err)
	}
	if _, ok := tt.AccessByRole(ui.RoleAlertDialog, "确认清理"); !ok || clickFailed(tt, "确认清理缓存") {
		t.Fatal("清理前必须确认")
	}
	waitCheckIn(t, tt, func() bool {
		_, clears := fake.snapshot()
		return len(clears) == 1 && s.Model.Storage.Phase == state.StorageReady
	})
	tt.Frame()
	if s.Model.Storage.Usage.CacheBytes[state.StorageCacheLogs] != 0 || s.Model.Storage.LastCleared != 2<<20 {
		t.Fatalf("after logs clear = %+v", s.Model.Storage)
	}

	// Clear only background media cache.
	if err := tt.Click("清理背景媒体缓存"); err != nil {
		t.Fatalf("could not click media cache clear button: %v", err)
	}
	if _, ok := tt.AccessByRole(ui.RoleAlertDialog, "确认清理"); !ok || clickFailed(tt, "确认清理缓存") {
		t.Fatal("清理前必须确认")
	}
	waitCheckIn(t, tt, func() bool {
		_, clears := fake.snapshot()
		return len(clears) == 2 && s.Model.Storage.Phase == state.StorageReady
	})
	tt.Frame()
	if s.Model.Storage.Usage.CacheBytes[state.StorageCacheMedia] != 0 || s.Model.Storage.LastCleared != 48<<20 {
		t.Fatalf("after media clear = %+v", s.Model.Storage)
	}
	if !tt.HasText("已释放 48.0 MB") {
		t.Fatal("missing freed-space feedback after clearing media cache")
	}

	// Clear all remaining caches; memory icon cache must also be flushed.
	if err := tt.Click("清理全部缓存"); err != nil {
		t.Fatalf("could not click clear-all button: %v", err)
	}
	if _, ok := tt.AccessByRole(ui.RoleAlertDialog, "确认清理"); !ok || clickFailed(tt, "确认清理缓存") {
		t.Fatal("清理前必须确认")
	}
	waitCheckIn(t, tt, func() bool {
		_, clears := fake.snapshot()
		return len(clears) == 3 && s.Model.Storage.Phase == state.StorageReady
	})
	tt.Frame()
	if s.Model.Storage.Usage.TotalCacheBytes() != 0 {
		t.Fatalf("remaining cache bytes = %d, want 0", s.Model.Storage.Usage.TotalCacheBytes())
	}
	if len(s.wishIcons.cache) != 0 {
		t.Fatal("clearing icon caches did not flush in-memory wish icon bitmaps")
	}
	if btn, ok := tt.AccessByRole(ui.RoleButton, "清理全部缓存"); !ok || !btn.Disabled {
		t.Fatalf("clear-all button should be disabled once caches are empty: ok=%v btn=%+v", ok, btn)
	}

	// Clicking 刷新 clears the previous "已释放" notice and re-scans.
	if err := tt.Click("刷新"); err != nil {
		t.Fatalf("could not click refresh button: %v", err)
	}
	waitCheckIn(t, tt, func() bool {
		scans, _ := fake.snapshot()
		return scans == 2 && s.Model.Storage.Phase == state.StorageReady
	})
	tt.Frame()
	if s.Model.Storage.ClearedOnce || tt.HasText("已释放") {
		t.Fatal("clicking refresh did not clear previous freed-space notice")
	}

	// Scroll to the folder locations card and open the logs folder.
	tt.Scroll(ui.Point{X: 760, Y: 400}, 0, 480)
	tt.Frame()
	if err := tt.Click("打开运行日志文件夹"); err != nil {
		t.Fatalf("could not click open logs folder button: %v", err)
	}
	if openedFolder != s.LogsDir {
		t.Fatalf("openedFolder = %q, want %q", openedFolder, s.LogsDir)
	}

	// Scroll back to top and verify high-contrast & reduce-transparency remain accessible.
	tt.Scroll(ui.Point{X: 760, Y: 400}, 0, -480)
	tt.Frame()
	for _, prefs := range []ui.Preferences{{HighContrast: true}, {ReduceTransparency: true}} {
		tt.SetPreferences(prefs)
		tt.Frame()
		if _, ok := tt.AccessByRole(ui.RoleButton, "刷新"); !ok {
			t.Fatalf("prefs %+v: refresh storage button unreachable", prefs)
		}
	}
}

func TestSettingsFilesPartialClearFailureUpdatesDisplayedUsage(t *testing.T) {
	m := normalFixture(state.ManagedReady)
	m.ReducedMotion = true
	s := NewShell(m)
	defer s.Dispose()
	fake := &fakeStorageBackend{
		usage: state.StorageUsage{
			CoreBytes:  10 << 20,
			CacheBytes: [state.StorageCacheKinds]int64{40 << 20, 0, 0, 0, 0},
			CacheFiles: [state.StorageCacheKinds]int{2, 0, 0, 0, 0},
		},
		err:          errors.New("file in use"),
		partialAfter: true,
	}
	// Initial scan succeeds, then partial clear fails while returning updated usage.
	fake.err = nil
	s.StorageBackend = fake

	tt := ui.NewTester(s.View, 1280, 720)
	if err := tt.Click("启动器设置"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("文件"); err != nil {
		t.Fatal(err)
	}
	waitCheckIn(t, tt, func() bool {
		return s.Model.Storage.Loaded && s.Model.Storage.Phase == state.StorageReady
	})
	tt.Frame()

	fake.mu.Lock()
	fake.err = errors.New("file in use")
	fake.mu.Unlock()
	if err := tt.Click("清理背景媒体缓存"); err != nil {
		t.Fatal(err)
	}
	if _, ok := tt.AccessByRole(ui.RoleAlertDialog, "确认清理"); !ok || clickFailed(tt, "确认清理缓存") {
		t.Fatal("清理前必须确认")
	}
	waitCheckIn(t, tt, func() bool {
		return s.Model.Storage.Phase == state.StorageFailed
	})
	tt.Frame()
	if got := s.Model.Storage.Usage.CacheBytes[state.StorageCacheMedia]; got != 20<<20 {
		t.Fatalf("partial clear failure kept stale usage: got %d, want %d", got, 20<<20)
	}
	if !tt.HasText("30.0 MB") {
		t.Fatalf("UI did not update total size to fresh post-clear measurement (30.0 MB)")
	}
}

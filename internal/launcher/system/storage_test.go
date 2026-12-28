// SPDX-License-Identifier: GPL-3.0-or-later

package system

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/nerv-base/Oddward/internal/database/dbtest"
	"github.com/nerv-base/Oddward/internal/launcher/state"
)

func writeSizedFile(t *testing.T, path string, size int) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, bytes.Repeat([]byte("a"), size), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestStorageSystemScanAndSelectiveClearProtectsCoreData(t *testing.T) {
	dataRoot := t.TempDir()
	settingsDir := t.TempDir()
	db := dbtest.OpenAt(t, dataRoot)

	// Seed asset_cache rows for icons and news so we can verify DB rows clear too.
	ctx := context.Background()
	for _, row := range [][2]string{
		{"icon", "avatar-1001.png"},
		{"news-image", "img-1"},
		{"news-article", "art-1"},
	} {
		if _, err := db.Exec(ctx, `
			INSERT INTO asset_cache(kind, key, path, size, digest, source_url, etag, last_modified, fetched_at, expires_at, last_used, status, detail)
			VALUES(?, ?, ?, 10, '', 'https://example.invalid', '', '', 1, 1, 1, 'ok', '')`,
			row[0], row[1], row[1]); err != nil {
			t.Fatal(err)
		}
	}

	// Protected core data files (must NEVER be deleted by any clear operation).
	protected := map[string]int{
		filepath.Join(settingsDir, "launcher-v1.json"):             200,
		filepath.Join(settingsDir, "radio.json"):                   210,
		filepath.Join(settingsDir, "account-backend.json"):         220,
		filepath.Join(dataRoot, "accounts", "acct-1.json"):         300,
		filepath.Join(dataRoot, "gacha", "10001.json"):             400,
		filepath.Join(dataRoot, "checkin", "ledger.json"):          500,
		filepath.Join(dataRoot, "installs", "main.json"):           600,
		filepath.Join(dataRoot, "background", "custom-static.png"): 700,
		filepath.Join(dataRoot, "bwiki", "arcs.json"):              800,
		filepath.Join(dataRoot, "cache", "news", "feed.json"):      900,
	}
	for p, sz := range protected {
		writeSizedFile(t, p, sz)
	}
	// Other non-cache launcher files.
	writeSizedFile(t, filepath.Join(dataRoot, "branding", "logo.png"), 1100)

	// Clearable cache files across all 5 categories (including rotated launcher logs).
	writeSizedFile(t, filepath.Join(dataRoot, "cache", "launcher-media", "bg.mp4"), 5000)
	writeSizedFile(t, filepath.Join(dataRoot, "cache", "launcher-media", "poster"), 2000)
	writeSizedFile(t, filepath.Join(dataRoot, "cache", "gallery", "thumbnails", "ab", "deadbeef-384-v1.odgt"), 3000)
	writeSizedFile(t, filepath.Join(dataRoot, "cache", "gallery", "thumbnails", "stray.txt"), 120)
	writeSizedFile(t, filepath.Join(dataRoot, "cache", "gamemedia", "avatar-1001.png"), 1200)
	writeSizedFile(t, filepath.Join(settingsDir, "cache", "wish-thumbs", "abc.odwi"), 800)
	writeSizedFile(t, filepath.Join(dataRoot, "bwiki", "icons", "fork_a.img"), 400)
	writeSizedFile(t, filepath.Join(dataRoot, "cache", "news", "article-0"), 1500)
	writeSizedFile(t, filepath.Join(dataRoot, "cache", "news", "image-0"), 2500)
	writeSizedFile(t, filepath.Join(dataRoot, "cache", "release-notes", "cover.png"), 1000)
	writeSizedFile(t, filepath.Join(dataRoot, "logs", "oddward-2026-12-16.log"), 650)
	writeSizedFile(t, filepath.Join(dataRoot, "logs", "note.txt"), 150)

	galleryCleared := false
	logsCleared := false
	sys := &StorageSystem{
		DataRoot:    dataRoot,
		SettingsDir: settingsDir,
		DB:          db,
		ClearGalleryThumbs: func(ctx context.Context) error {
			galleryCleared = true
			return os.Remove(filepath.Join(dataRoot, "cache", "gallery", "thumbnails", "ab", "deadbeef-384-v1.odgt"))
		},
		ClearLogs: func(ctx context.Context) error {
			logsCleared = true
			return os.Remove(filepath.Join(dataRoot, "logs", "oddward-2026-12-16.log"))
		},
	}

	usage, err := sys.Scan(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if usage.CacheBytes[state.StorageCacheMedia] != 7000 || usage.CacheFiles[state.StorageCacheMedia] != 2 {
		t.Fatalf("media cache = %d (%d files), want 7000 (2)", usage.CacheBytes[state.StorageCacheMedia], usage.CacheFiles[state.StorageCacheMedia])
	}
	if usage.CacheBytes[state.StorageCacheGallery] != 3000 || usage.CacheFiles[state.StorageCacheGallery] != 1 {
		t.Fatalf("gallery cache = %d (%d files), want 3000 (1)", usage.CacheBytes[state.StorageCacheGallery], usage.CacheFiles[state.StorageCacheGallery])
	}
	if usage.CacheBytes[state.StorageCacheIcons] != 2400 || usage.CacheFiles[state.StorageCacheIcons] != 3 {
		t.Fatalf("icons cache = %d (%d files), want 2400 (3)", usage.CacheBytes[state.StorageCacheIcons], usage.CacheFiles[state.StorageCacheIcons])
	}
	if usage.CacheBytes[state.StorageCacheNews] != 5000 || usage.CacheFiles[state.StorageCacheNews] != 3 {
		t.Fatalf("news cache = %d (%d files), want 5000 (3)", usage.CacheBytes[state.StorageCacheNews], usage.CacheFiles[state.StorageCacheNews])
	}
	if usage.CacheBytes[state.StorageCacheLogs] != 650 || usage.CacheFiles[state.StorageCacheLogs] != 1 {
		t.Fatalf("logs cache = %d (%d files), want 650 (1)", usage.CacheBytes[state.StorageCacheLogs], usage.CacheFiles[state.StorageCacheLogs])
	}
	if usage.OtherBytes != 1370 {
		t.Fatalf("other bytes = %d, want 1370", usage.OtherBytes)
	}
	if usage.CoreBytes < 4400 {
		t.Fatalf("core bytes = %d, want >= 4400 (including oddward.db)", usage.CoreBytes)
	}

	// Clear only icons first; other caches and protected data must stay untouched.
	freed, after, hasAfter, err := sys.Clear(ctx, state.StorageCacheIcons)
	if err != nil || !hasAfter {
		t.Fatalf("icons clear err=%v hasAfter=%v", err, hasAfter)
	}
	if freed != 2400 || after.CacheBytes[state.StorageCacheIcons] != 0 || after.CacheBytes[state.StorageCacheMedia] != 7000 {
		t.Fatalf("after icons clear: freed=%d after=%+v", freed, after)
	}
	var iconRows int
	if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM asset_cache WHERE kind = 'icon'`).Scan(&iconRows); err != nil || iconRows != 0 {
		t.Fatalf("icon asset_cache rows = %d err=%v, want 0", iconRows, err)
	}

	// Clear all remaining caches.
	freedAll, afterAll, hasAfterAll, err := sys.Clear(ctx, state.StorageCacheAll)
	if err != nil || !hasAfterAll {
		t.Fatalf("all clear err=%v hasAfter=%v", err, hasAfterAll)
	}
	if !galleryCleared {
		t.Fatal("ClearGalleryThumbs hook was not invoked")
	}
	if !logsCleared {
		t.Fatal("ClearLogs hook was not invoked")
	}
	if freedAll != 15650 || afterAll.TotalCacheBytes() != 0 {
		t.Fatalf("after all clear: freed=%d after=%+v", freedAll, afterAll)
	}
	var newsRows int
	if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM asset_cache WHERE kind IN ('news-article', 'news-image')`).Scan(&newsRows); err != nil || newsRows != 0 {
		t.Fatalf("news asset_cache rows = %d err=%v, want 0", newsRows, err)
	}

	// Every single protected file and branding file must still exist intact.
	for p, wantSize := range protected {
		fi, err := os.Stat(p)
		if err != nil || fi.Size() != int64(wantSize) {
			t.Fatalf("protected file %s damaged: fi=%v err=%v", p, fi, err)
		}
	}
	if fi, err := os.Stat(filepath.Join(dataRoot, "branding", "logo.png")); err != nil || fi.Size() != 1100 {
		t.Fatalf("non-cache branding file damaged: fi=%v err=%v", fi, err)
	}
	if fi, err := os.Stat(filepath.Join(dataRoot, "logs", "note.txt")); err != nil || fi.Size() != 150 {
		t.Fatalf("non-log file inside logs/ damaged: fi=%v err=%v", fi, err)
	}
	if fi, err := os.Stat(filepath.Join(dataRoot, "cache", "gallery", "thumbnails", "stray.txt")); err != nil || fi.Size() != 120 {
		t.Fatalf("non-thumb file inside gallery thumbnails damaged: fi=%v err=%v", fi, err)
	}
}

func TestStorageSystemClearsLogsWithoutHook(t *testing.T) {
	root := t.TempDir()
	writeSizedFile(t, filepath.Join(root, "logs", "oddward-2026-12-16.log"), 400)
	writeSizedFile(t, filepath.Join(root, "logs", "keep.txt"), 100)
	sys := &StorageSystem{DataRoot: root, SettingsDir: root}
	freed, after, hasAfter, err := sys.Clear(context.Background(), state.StorageCacheLogs)
	if err != nil || !hasAfter {
		t.Fatalf("logs clear err=%v hasAfter=%v", err, hasAfter)
	}
	if freed != 400 || after.CacheBytes[state.StorageCacheLogs] != 0 || after.OtherBytes != 100 {
		t.Fatalf("logs fallback clear: freed=%d after=%+v", freed, after)
	}
	if _, err := os.Stat(filepath.Join(root, "logs", "keep.txt")); err != nil {
		t.Fatalf("non-log file removed by fallback clear: %v", err)
	}
}

func TestStorageSystemSameRootDoesNotDoubleCount(t *testing.T) {
	root := t.TempDir()
	writeSizedFile(t, filepath.Join(root, "launcher-v1.json"), 256)
	writeSizedFile(t, filepath.Join(root, "cache", "wish-thumbs", "x.odwi"), 512)
	sys := &StorageSystem{DataRoot: root, SettingsDir: root}
	usage, err := sys.Scan(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if usage.CoreBytes != 256 || usage.CacheBytes[state.StorageCacheIcons] != 512 || usage.TotalBytes() != 768 {
		t.Fatalf("same-root usage double-counted or wrong: %+v", usage)
	}
}

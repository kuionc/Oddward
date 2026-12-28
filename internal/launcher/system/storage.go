// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package system

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/nerv-base/Oddward/internal/database"
	"github.com/nerv-base/Oddward/internal/launcher"
	"github.com/nerv-base/Oddward/internal/launcher/state"
)

var _ launcher.StorageBackend = (*StorageSystem)(nil)

// StorageSystem measures launcher-owned disk usage and removes only allowlisted
// cache files without touching accounts, archives, settings, custom backgrounds,
// or game installations.
type StorageSystem struct {
	DataRoot           string
	SettingsDir        string
	DB                 *database.DB
	ClearGalleryThumbs func(context.Context) error
	ClearLogs          func(context.Context) error

	mu sync.Mutex
}

// Scan measures regular files inside Oddward's launcher-owned directories
// without following symlinks or reparse points.
func (s *StorageSystem) Scan(ctx context.Context) (state.StorageUsage, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.scanLocked(ctx)
}

// Clear removes regular cache files for kind, clears matching database cache
// index rows where applicable, and returns the real freed byte count alongside
// a fresh usage measurement (hasAfter=true whenever the post-clear scan ran).
func (s *StorageSystem) Clear(ctx context.Context, kind state.StorageCacheKind) (int64, state.StorageUsage, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return 0, state.StorageUsage{}, false, err
	}
	if !kind.ValidTarget() {
		return 0, state.StorageUsage{}, false, errors.New("storage: unsupported cache target")
	}
	dataRoot, settingsDir, err := s.roots()
	if err != nil {
		return 0, state.StorageUsage{}, false, err
	}
	before, err := s.scanLocked(ctx)
	if err != nil {
		return 0, state.StorageUsage{}, false, err
	}
	var clearErr error
	run := func(target state.StorageCacheKind) {
		if err := s.clearOneLocked(ctx, dataRoot, settingsDir, target); err != nil && clearErr == nil {
			clearErr = err
		}
	}
	if kind == state.StorageCacheAll {
		for k := state.StorageCacheKind(0); k < state.StorageCacheKinds; k++ {
			if err := ctx.Err(); err != nil {
				clearErr = err
				break
			}
			run(k)
		}
	} else {
		run(kind)
	}
	after, scanErr := s.scanLocked(ctx)
	if scanErr != nil {
		if clearErr == nil {
			clearErr = scanErr
		}
		return 0, state.StorageUsage{}, false, clearErr
	}
	freed := before.ClearableBytes(kind) - after.ClearableBytes(kind)
	if freed < 0 {
		freed = 0
	}
	return freed, after, true, clearErr
}

func (s *StorageSystem) roots() (dataRoot, settingsDir string, err error) {
	if s == nil {
		return "", "", errors.New("storage: unavailable")
	}
	if s.DataRoot != "" {
		if !filepath.IsAbs(s.DataRoot) {
			return "", "", errors.New("storage: data root must be absolute")
		}
		dataRoot = filepath.Clean(s.DataRoot)
	}
	if s.SettingsDir != "" {
		if !filepath.IsAbs(s.SettingsDir) {
			return "", "", errors.New("storage: settings dir must be absolute")
		}
		settingsDir = filepath.Clean(s.SettingsDir)
	}
	if dataRoot == "" && settingsDir == "" {
		return "", "", errors.New("storage: no launcher data directory configured")
	}
	return dataRoot, settingsDir, nil
}

func (s *StorageSystem) scanLocked(ctx context.Context) (state.StorageUsage, error) {
	if err := ctx.Err(); err != nil {
		return state.StorageUsage{}, err
	}
	dataRoot, settingsDir, err := s.roots()
	if err != nil {
		return state.StorageUsage{}, err
	}
	var usage state.StorageUsage
	if dataRoot != "" {
		if err := walkSafeRegularFiles(ctx, dataRoot, func(rel string, size int64) {
			classifyDataRootFile(&usage, rel, size)
		}); err != nil {
			return state.StorageUsage{}, err
		}
	}
	if settingsDir != "" && !sameWindowsPath(dataRoot, settingsDir) {
		if err := walkSafeRegularFiles(ctx, settingsDir, func(rel string, size int64) {
			classifySettingsDirFile(&usage, rel, size)
		}); err != nil {
			return state.StorageUsage{}, err
		}
	}
	return usage, nil
}

func (s *StorageSystem) clearOneLocked(ctx context.Context, dataRoot, settingsDir string, kind state.StorageCacheKind) error {
	switch kind {
	case state.StorageCacheMedia:
		if dataRoot == "" {
			return nil
		}
		return removeSafeFilesInSubdir(ctx, dataRoot, []string{"cache", "launcher-media"}, nil)
	case state.StorageCacheGallery:
		if s.ClearGalleryThumbs != nil {
			return s.ClearGalleryThumbs(ctx)
		}
		if dataRoot == "" {
			return nil
		}
		return removeSafeFilesInSubdir(ctx, dataRoot, []string{"cache", "gallery", "thumbnails"}, isGalleryThumbCacheFile)
	case state.StorageCacheIcons:
		var firstErr error
		if dataRoot != "" {
			if err := removeSafeFilesInSubdir(ctx, dataRoot, []string{"cache", "gamemedia"}, nil); err != nil && firstErr == nil {
				firstErr = err
			}
			if err := removeSafeFilesInSubdir(ctx, dataRoot, []string{"bwiki", "icons"}, nil); err != nil && firstErr == nil {
				firstErr = err
			}
		}
		if settingsDir != "" {
			if err := removeSafeFilesInSubdir(ctx, settingsDir, []string{"cache", "wish-thumbs"}, nil); err != nil && firstErr == nil {
				firstErr = err
			}
		}
		if s.DB != nil {
			if _, err := s.DB.Exec(ctx, `DELETE FROM asset_cache WHERE kind = 'icon'`); err != nil && firstErr == nil {
				firstErr = err
			}
		}
		return firstErr
	case state.StorageCacheNews:
		var firstErr error
		if dataRoot != "" {
			// Preserve cache/news/feed.json (legacy rollback mirror); clear only
			// cached article bodies and announcement cover artwork.
			if err := removeSafeFilesInSubdir(ctx, dataRoot, []string{"cache", "news"}, isNewsBodyCacheFile); err != nil && firstErr == nil {
				firstErr = err
			}
			if err := removeSafeFilesInSubdir(ctx, dataRoot, []string{"cache", "release-notes"}, nil); err != nil && firstErr == nil {
				firstErr = err
			}
		}
		if s.DB != nil {
			if _, err := s.DB.Exec(ctx, `DELETE FROM asset_cache WHERE kind IN ('news-article', 'news-image')`); err != nil && firstErr == nil {
				firstErr = err
			}
		}
		return firstErr
	case state.StorageCacheLogs:
		if s.ClearLogs != nil {
			return s.ClearLogs(ctx)
		}
		if dataRoot == "" {
			return nil
		}
		return removeSafeDirectFilesInSubdir(ctx, dataRoot, []string{"logs"}, isLauncherLogFile)
	default:
		return errors.New("storage: unsupported cache kind")
	}
}

func isGalleryThumbCacheFile(name string) bool {
	lower := strings.ToLower(name)
	return strings.HasSuffix(lower, ".odgt") || (strings.HasPrefix(lower, ".thumb-") && strings.HasSuffix(lower, ".tmp"))
}

func isNewsBodyCacheFile(name string) bool {
	return strings.HasPrefix(name, "article-") || strings.HasPrefix(name, "image-")
}

func isLauncherLogFile(name string) bool {
	return strings.HasSuffix(strings.ToLower(name), ".log")
}

func classifyDataRootFile(usage *state.StorageUsage, rel string, size int64) {
	lower := strings.ToLower(filepath.ToSlash(rel))
	switch {
	case strings.HasPrefix(lower, "cache/launcher-media/"):
		usage.CacheBytes[state.StorageCacheMedia] += size
		usage.CacheFiles[state.StorageCacheMedia]++
	case strings.HasPrefix(lower, "cache/gallery/thumbnails/"):
		if isGalleryThumbCacheFile(filepath.Base(lower)) {
			usage.CacheBytes[state.StorageCacheGallery] += size
			usage.CacheFiles[state.StorageCacheGallery]++
		} else {
			usage.OtherBytes += size
		}
	case strings.HasPrefix(lower, "cache/gamemedia/"),
		strings.HasPrefix(lower, "cache/wish-thumbs/"),
		strings.HasPrefix(lower, "bwiki/icons/"):
		usage.CacheBytes[state.StorageCacheIcons] += size
		usage.CacheFiles[state.StorageCacheIcons]++
	case strings.HasPrefix(lower, "cache/release-notes/"):
		usage.CacheBytes[state.StorageCacheNews] += size
		usage.CacheFiles[state.StorageCacheNews]++
	case strings.HasPrefix(lower, "cache/news/"):
		name := strings.TrimPrefix(lower, "cache/news/")
		if !strings.Contains(name, "/") && isNewsBodyCacheFile(name) {
			usage.CacheBytes[state.StorageCacheNews] += size
			usage.CacheFiles[state.StorageCacheNews]++
		} else if name == "feed.json" {
			usage.CoreBytes += size
		} else {
			usage.OtherBytes += size
		}
	case strings.HasPrefix(lower, "logs/"):
		name := strings.TrimPrefix(lower, "logs/")
		if !strings.Contains(name, "/") && isLauncherLogFile(name) {
			usage.CacheBytes[state.StorageCacheLogs] += size
			usage.CacheFiles[state.StorageCacheLogs]++
		} else {
			usage.OtherBytes += size
		}
	case lower == "oddward.db", lower == "oddward.db-wal", lower == "oddward.db-shm",
		lower == "launcher-v1.json", lower == "bwiki/arcs.json",
		strings.HasPrefix(lower, "accounts/"),
		strings.HasPrefix(lower, "gacha/"),
		strings.HasPrefix(lower, "checkin/"),
		strings.HasPrefix(lower, "installs/"),
		strings.HasPrefix(lower, "background/"):
		usage.CoreBytes += size
	default:
		usage.OtherBytes += size
	}
}

func classifySettingsDirFile(usage *state.StorageUsage, rel string, size int64) {
	lower := strings.ToLower(filepath.ToSlash(rel))
	switch {
	case strings.HasPrefix(lower, "cache/wish-thumbs/"):
		usage.CacheBytes[state.StorageCacheIcons] += size
		usage.CacheFiles[state.StorageCacheIcons]++
	case lower == "launcher-v1.json":
		usage.CoreBytes += size
	default:
		usage.OtherBytes += size
	}
}

func sameWindowsPath(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
}

func isSafeLocalDir(dir string) (bool, error) {
	fi, err := os.Lstat(dir)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !fi.IsDir() || downloadReparse(fi) {
		return false, errors.New("storage: refusing non-directory or reparse point")
	}
	return true, nil
}

func walkSafeRegularFiles(ctx context.Context, root string, visit func(rel string, size int64)) error {
	ok, err := isSafeLocalDir(root)
	if err != nil || !ok {
		return err
	}
	return filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if walkErr != nil {
			if errors.Is(walkErr, os.ErrNotExist) {
				return nil
			}
			return nil
		}
		if path == root {
			return nil
		}
		fi, err := os.Lstat(path)
		if err != nil {
			return nil
		}
		if downloadReparse(fi) {
			if fi.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if fi.IsDir() {
			return nil
		}
		if !fi.Mode().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return nil
		}
		visit(rel, fi.Size())
		return nil
	})
}

// removeSafeFilesInSubdir verifies root and every intermediate component is a
// real directory (never a symlink or junction) before removing matching files.
func removeSafeFilesInSubdir(ctx context.Context, root string, parts []string, match func(name string) bool) error {
	cur := root
	ok, err := isSafeLocalDir(cur)
	if err != nil || !ok {
		return err
	}
	for _, part := range parts {
		cur = filepath.Join(cur, part)
		ok, err = isSafeLocalDir(cur)
		if err != nil || !ok {
			return err
		}
	}
	return removeSafeFilesInDir(ctx, cur, match)
}

// removeSafeFilesInDir deletes matching regular files under dir without ever
// traversing symlinks/reparse points or deleting dir itself.
func removeSafeFilesInDir(ctx context.Context, dir string, match func(name string) bool) error {
	ok, err := isSafeLocalDir(dir)
	if err != nil || !ok {
		return err
	}
	var firstErr error
	var subdirs []string
	walkErr := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		if err != nil {
			return nil
		}
		if path == dir {
			return nil
		}
		fi, lerr := os.Lstat(path)
		if lerr != nil {
			return nil
		}
		if downloadReparse(fi) {
			if fi.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if fi.IsDir() {
			subdirs = append(subdirs, path)
			return nil
		}
		if !fi.Mode().IsRegular() {
			return nil
		}
		if match != nil && !match(fi.Name()) {
			return nil
		}
		if rerr := os.Remove(path); rerr != nil && !errors.Is(rerr, os.ErrNotExist) && firstErr == nil {
			firstErr = rerr
		}
		return nil
	})
	if walkErr != nil && firstErr == nil {
		firstErr = walkErr
	}
	// Tidy now-empty leaf cache subdirectories from deepest up, never touching dir itself.
	for i := len(subdirs) - 1; i >= 0; i-- {
		_ = os.Remove(subdirs[i])
	}
	return firstErr
}

// removeSafeDirectFilesInSubdir removes matching regular files directly inside
// the target subdirectory without traversing nested folders or reparse points.
func removeSafeDirectFilesInSubdir(ctx context.Context, root string, parts []string, match func(name string) bool) error {
	cur := root
	ok, err := isSafeLocalDir(cur)
	if err != nil || !ok {
		return err
	}
	for _, part := range parts {
		cur = filepath.Join(cur, part)
		ok, err = isSafeLocalDir(cur)
		if err != nil || !ok {
			return err
		}
	}
	entries, err := os.ReadDir(cur)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	var firstErr error
	for _, entry := range entries {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		if entry.IsDir() {
			continue
		}
		if match != nil && !match(entry.Name()) {
			continue
		}
		full := filepath.Join(cur, entry.Name())
		fi, lerr := os.Lstat(full)
		if lerr != nil || downloadReparse(fi) || !fi.Mode().IsRegular() {
			continue
		}
		if rerr := os.Remove(full); rerr != nil && !errors.Is(rerr, os.ErrNotExist) && firstErr == nil {
			firstErr = rerr
		}
	}
	return firstErr
}

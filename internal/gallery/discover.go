// SPDX-License-Identifier: GPL-3.0-or-later

package gallery

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/nerv-base/Oddward/internal/gamelocate"
)

// DiscoveryOptions controls automatic source discovery. Empty overrides use the
// real Windows Known Folders and gamelocate validation.
type DiscoveryOptions struct {
	GameRoot         string
	AutoDiscoverGame bool
	// ContentRootOverride is used by unit tests with synthetic directories that
	// do not include a full official PE64 HTGame.exe binary. Production leaves it empty.
	ContentRootOverride string
	// PicturesDirOverride overrides FOLDERID_Pictures for isolated tests.
	PicturesDirOverride string
	// VideosDirOverride overrides FOLDERID_Videos for isolated tests.
	VideosDirOverride string
	// ProtonPrefix optionally scans exported media under the selected Proton
	// prefix's drive_c/users/*/Pictures and Videos directories.
	ProtonPrefix string
}

// DiscoverSources probes trusted game-cache and exported media directories
// without modifying any files or following symlinks/junctions.
func DiscoverSources(ctx context.Context, opts DiscoveryOptions) ([]Source, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var out []Source
	seen := make(map[string]bool)
	add := func(src Source) {
		key := strings.ToLower(filepath.Clean(src.RootPath))
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, src)
	}

	if opts.AutoDiscoverGame {
		for _, contentRoot := range gameContentRoots(ctx, opts.GameRoot, opts.ContentRootOverride) {
			gameSources, err := discoverGameCacheFromContentRoot(ctx, contentRoot)
			if err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
				// Best effort: skip unreadable/unsafe game subdirs without failing other sources.
			} else if err != nil {
				return nil, err
			}
			for _, s := range gameSources {
				add(s)
			}
		}
	}

	picsDir := opts.PicturesDirOverride
	if picsDir == "" {
		if resolved, err := DefaultPicturesDir(); err == nil {
			picsDir = resolved
		}
	}
	if picsDir != "" {
		exported := filepath.Join(picsDir, "NevernessToEverness")
		if clean, err := checkLocalPath(ctx, exported, true, false); err == nil {
			add(Source{
				RootPath:   clean,
				SourceType: SourceExported,
				Enabled:    true,
			})
		}
	}

	vidsDir := opts.VideosDirOverride
	if vidsDir == "" && opts.PicturesDirOverride == "" {
		if resolved, err := DefaultVideosDir(); err == nil {
			vidsDir = resolved
		}
	}
	if vidsDir != "" {
		exportedVideos := filepath.Join(vidsDir, "NevernessToEverness")
		if clean, err := checkLocalPath(ctx, exportedVideos, true, false); err == nil {
			add(Source{
				RootPath:   clean,
				SourceType: SourceExported,
				Enabled:    true,
			})
		}
	}

	if opts.ProtonPrefix != "" {
		for _, src := range discoverProtonExports(ctx, opts.ProtonPrefix) {
			add(src)
		}
	}

	sort.Slice(out, func(i, j int) bool {
		if out[i].SourceType != out[j].SourceType {
			return out[i].SourceType < out[j].SourceType
		}
		if out[i].UID != out[j].UID {
			return out[i].UID < out[j].UID
		}
		return strings.ToLower(out[i].RootPath) < strings.ToLower(out[j].RootPath)
	})
	return out, nil
}

// discoverGameCacheFromContentRoot inspects the verified CN selfie layout:
//   - <ContentRoot>/Selfie/<UID>/ScreenShots  (in-game PNG photos)
//   - <ContentRoot>/Selfie/<UID>/FFMpeg       (in-game MP4 recordings; companion *_KeyFrame.jpg excluded as standalone)
//   - <ContentRoot>/HT/Selfie/<UID>/...       (compatible variant)
func discoverGameCacheFromContentRoot(ctx context.Context, contentRoot string) ([]Source, error) {
	var found []Source
	candidates := []string{
		filepath.Join(contentRoot, "Selfie"),
		filepath.Join(contentRoot, "HT", "Selfie"),
	}
	for _, selfieRoot := range candidates {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		cleanSelfie, err := checkLocalPath(ctx, selfieRoot, true, false)
		if err != nil {
			continue
		}
		entries, err := os.ReadDir(cleanSelfie)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if !entry.IsDir() {
				continue
			}
			uid := entry.Name()
			if !ValidUIDSegment(uid) {
				continue
			}
			uidDir := filepath.Join(cleanSelfie, uid)
			reparse, err := isDirReparse(uidDir)
			if err != nil || reparse {
				continue
			}
			for _, mediaDir := range findGameMediaSubdirs(ctx, uidDir) {
				found = append(found, Source{
					RootPath:   mediaDir,
					SourceType: SourceGameCache,
					Channel:    "cn",
					UID:        uid,
					Enabled:    true,
				})
			}
		}
	}
	return found, nil
}

func findGameMediaSubdirs(ctx context.Context, uidDir string) []string {
	entries, err := os.ReadDir(uidDir)
	if err != nil {
		return nil
	}
	var dirs []string
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		if !strings.EqualFold(e.Name(), "ScreenShots") && !strings.EqualFold(e.Name(), "FFMpeg") {
			continue
		}
		candidate := filepath.Join(uidDir, e.Name())
		clean, err := checkLocalPath(ctx, candidate, true, false)
		if err != nil {
			continue
		}
		dirs = append(dirs, clean)
	}
	return dirs
}

// gameContentRoots resolves supported game content roots. The strict
// gamelocate check is preferred, with direct structural candidates for the
// retail fhd tree and test/legacy layouts.
func gameContentRoots(ctx context.Context, gameRoot, override string) []string {
	var roots []string
	seen := make(map[string]bool)
	add := func(candidate string) {
		if candidate == "" {
			return
		}
		clean, err := checkLocalPath(ctx, candidate, true, false)
		if err != nil {
			return
		}
		key := strings.ToLower(clean)
		if seen[key] {
			return
		}
		seen[key] = true
		roots = append(roots, clean)
	}
	if override != "" {
		add(override)
		return roots
	}
	if gameRoot == "" {
		return roots
	}
	if inst, err := gamelocate.Inspect(ctx, gameRoot); err == nil {
		add(inst.ContentRoot)
	}
	base := filepath.Base(gameRoot)
	switch {
	case strings.EqualFold(base, "HTGame.exe"):
		// Not a supported root selection; do not guess from an executable.
	case strings.EqualFold(base, "WindowsNoEditor"):
		add(gameRoot)
	case strings.EqualFold(base, "Client"):
		add(filepath.Join(gameRoot, "WindowsNoEditor"))
	default:
		add(filepath.Join(gameRoot, "fhd", "Client", "WindowsNoEditor"))
		add(filepath.Join(gameRoot, "hd", "Client", "WindowsNoEditor"))
		add(filepath.Join(gameRoot, "Client", "WindowsNoEditor"))
	}
	return roots
}

// discoverProtonExports finds exported media in the selected Proton prefix's
// Windows user profile directories.
func discoverProtonExports(ctx context.Context, prefix string) []Source {
	cleanPrefix, err := checkLocalPath(ctx, prefix, true, false)
	if err != nil {
		return nil
	}
	var sources []Source
	for _, dir := range []string{cleanPrefix, filepath.Join(cleanPrefix, "pfx")} {
		users := filepath.Join(dir, "drive_c", "users")
		sources = append(sources, discoverProfileExports(ctx, users)...)
	}
	return sources
}

func discoverProfileExports(ctx context.Context, usersDir string) []Source {
	cleanUsers, err := checkLocalPath(ctx, usersDir, true, false)
	if err != nil {
		return nil
	}
	entries, err := os.ReadDir(cleanUsers)
	if err != nil {
		return nil
	}
	var out []Source
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return out
		}
		if !entry.IsDir() {
			continue
		}
		userDir := filepath.Join(cleanUsers, entry.Name())
		for _, media := range []string{"Pictures", "Videos"} {
			candidate := filepath.Join(userDir, media, "NevernessToEverness")
			if clean, err := checkLocalPath(ctx, candidate, true, false); err == nil {
				out = append(out, Source{
					RootPath:   clean,
					SourceType: SourceExported,
					Enabled:    true,
				})
			}
		}
	}
	return out
}

// GameSelfieWatchRoots returns the parent Selfie roots that should be watched
// so newly created <UID>/ScreenShots folders are discovered dynamically during
// gameplay without watching the entire game installation.
func GameSelfieWatchRoots(ctx context.Context, gameRoot, contentRootOverride string) []string {
	var roots []string
	seen := make(map[string]bool)
	for _, contentRoot := range gameContentRoots(ctx, gameRoot, contentRootOverride) {
		for _, sub := range []string{
			filepath.Join(contentRoot, "Selfie"),
			filepath.Join(contentRoot, "HT", "Selfie"),
		} {
			if clean, err := checkLocalPath(ctx, sub, true, false); err == nil && !seen[clean] {
				seen[clean] = true
				roots = append(roots, clean)
			}
		}
	}
	return roots
}

// ValidUIDSegment verifies a directory name representing a game UID folder.
func ValidUIDSegment(name string) bool {
	if len(name) == 0 || len(name) > 64 {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '_' || c == '-') {
			return false
		}
	}
	return true
}

// ValidateCustomSource validates a user-chosen directory before registering it.
func ValidateCustomSource(ctx context.Context, dir string) (string, error) {
	return checkLocalPath(ctx, dir, true, false)
}

// ValidateArchiveDir validates a configured archive directory. The leaf
// directory (and its Oddward/Gallery parents) may not exist yet.
func ValidateArchiveDir(ctx context.Context, dir string) (string, error) {
	return checkLocalPath(ctx, dir, true, true)
}

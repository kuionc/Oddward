// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package gallery

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestXDGUserDirs(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "")

	pics, err := DefaultPicturesDir()
	if err != nil || pics != filepath.Join(home, "Pictures") {
		t.Fatalf("default pictures = %q, %v", pics, err)
	}
	archive, err := DefaultArchiveDir()
	if err != nil || archive != filepath.Join(home, "Pictures", "Oddward", "Gallery") {
		t.Fatalf("default archive = %q, %v", archive, err)
	}

	configDir := filepath.Join(home, ".config")
	if err := os.MkdirAll(configDir, 0o700); err != nil {
		t.Fatal(err)
	}
	content := "# comment\nexport XDG_PICTURES_DIR=\"$HOME/图库\"\nXDG_VIDEOS_DIR=\"${HOME}/Videos/Captures\"\n"
	if err := os.WriteFile(filepath.Join(configDir, "user-dirs.dirs"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	pics, err = DefaultPicturesDir()
	if err != nil || pics != filepath.Join(home, "图库") {
		t.Fatalf("custom pictures = %q, %v", pics, err)
	}
	vids, err := DefaultVideosDir()
	if err != nil || vids != filepath.Join(home, "Videos", "Captures") {
		t.Fatalf("custom videos = %q, %v", vids, err)
	}
}

func TestCheckLocalPathRejectsSymlinksAndLinks(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	target := filepath.Join(root, "dir")
	if err := os.Mkdir(target, 0o700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(target, "photo.png")
	if err := os.WriteFile(file, []byte("png"), 0o600); err != nil {
		t.Fatal(err)
	}
	if clean, err := checkLocalPath(ctx, file, false, false); err != nil || clean != file {
		t.Fatalf("regular local path = %q, %v", clean, err)
	}

	linkDir := filepath.Join(root, "linkdir")
	if err := os.Symlink(target, linkDir); err != nil {
		t.Fatal(err)
	}
	if _, err := checkLocalPath(ctx, filepath.Join(linkDir, "photo.png"), false, false); !errors.Is(err, ErrUnsafePath) {
		t.Fatalf("symlinked ancestor error = %v", err)
	}
	linkFile := filepath.Join(root, "link.png")
	if err := os.Symlink(file, linkFile); err != nil {
		t.Fatal(err)
	}
	if _, err := checkLocalPath(ctx, linkFile, false, false); !errors.Is(err, ErrUnsafePath) {
		t.Fatalf("symlinked file error = %v", err)
	}

	hardlink := filepath.Join(root, "hard.png")
	if err := os.Link(file, hardlink); err != nil {
		t.Fatal(err)
	}
	if _, err := checkLocalPath(ctx, hardlink, false, false); !errors.Is(err, ErrUnsafePath) {
		t.Fatalf("linked file error = %v", err)
	}
	st, err := statRegularFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if st.Links != 2 || st.Size != 3 || st.IsDir || st.Reparse || st.Identity == "" {
		t.Fatalf("file stat = %+v", st)
	}

	missing := filepath.Join(root, "missing", "nested", "x.png")
	if _, err := checkLocalPath(ctx, missing, false, false); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing path error = %v", err)
	}
	if clean, err := checkLocalPath(ctx, missing, false, true); err != nil || clean != missing {
		t.Fatalf("allowMissing path = %q, %v", clean, err)
	}
	if _, err := checkSafeSubpath(ctx, root, "../escape.png", false, true); !errors.Is(err, ErrUnsafePath) {
		t.Fatalf("escape error = %v", err)
	}
}

func TestDiscoverProtonExportSources(t *testing.T) {
	ctx := context.Background()
	prefix := t.TempDir()
	picDir := filepath.Join(prefix, "drive_c", "users", "steamuser", "Pictures", "NevernessToEverness")
	vidDir := filepath.Join(prefix, "drive_c", "users", "steamuser", "Videos", "NevernessToEverness")
	for _, dir := range []string{picDir, vidDir} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	empty := t.TempDir()
	sources, err := DiscoverSources(ctx, DiscoveryOptions{
		PicturesDirOverride: empty,
		ProtonPrefix:        prefix,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(sources) != 2 {
		t.Fatalf("sources = %+v", sources)
	}
	got := map[string]bool{}
	for _, src := range sources {
		got[src.RootPath] = true
		if src.SourceType != SourceExported || !src.Enabled {
			t.Fatalf("source = %+v", src)
		}
	}
	if !got[picDir] || !got[vidDir] {
		t.Fatalf("sources missing proton exports: %+v", sources)
	}
}

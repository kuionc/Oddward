// SPDX-License-Identifier: GPL-3.0-or-later

package selfupdate

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func httpResponse(status int, body []byte, contentType string) *http.Response {
	h := make(http.Header)
	if contentType != "" {
		h.Set("Content-Type", contentType)
	}
	return &http.Response{
		StatusCode:    status,
		Status:        http.StatusText(status),
		Header:        h,
		ContentLength: int64(len(body)),
		Body:          io.NopCloser(bytes.NewReader(body)),
	}
}

func tinyPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 40, G: 120, B: 220, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestMergeGitHubReleasesRangeHistoryAndPrereleaseRules(t *testing.T) {
	releases := []GitHubRelease{
		{TagName: "v0.5.0-beta.1", Name: "Oddward v0.5.0-beta.1", Body: "测试预览版", Prerelease: true},
		{TagName: "v0.4.1", Name: "Oddward v0.4.1 — 活动叠加层", Body: "## 这次更新了什么\n\n新功能 0.4.1"},
		{TagName: "v0.4.1-rc.1", Name: "Oddward v0.4.1-rc.1", Body: "旧预览版", Prerelease: true},
		{TagName: "v0.4.0", Name: "Oddward v0.4.0 — 棱镜液态玻璃", Body: "## 这次更新了什么\n\n新功能 0.4.0"},
		{TagName: "v0.3.3", Name: "Oddward v0.3.3", Body: "释放空间"},
		{TagName: "v0.4.2-draft", Name: "Draft", Body: "草稿", Draft: true},
	}

	// Range mode: upgrading from 0.3.3 to 0.4.1 merges 0.4.1 and 0.4.0 (newest first), skipping prerelease & draft.
	md, count := MergeGitHubReleases(releases, "0.3.3", "0.4.1", false)
	if count != 2 {
		t.Fatalf("range count = %d, want 2\n%s", count, md)
	}
	if strings.Contains(md, "旧预览版") || strings.Contains(md, "草稿") || strings.Contains(md, "释放空间") || strings.Contains(md, "测试预览版") {
		t.Fatalf("unexpected release leaked into range:\n%s", md)
	}
	i41 := strings.Index(md, "# Oddward v0.4.1 — 活动叠加层")
	i40 := strings.Index(md, "# Oddward v0.4.0 — 棱镜液态玻璃")
	if i41 < 0 || i40 < 0 || i41 >= i40 || !strings.Contains(md, "\n\n---\n\n") {
		t.Fatalf("expected newest-first merged sections with separator:\n%s", md)
	}

	// Single mode: post-update when FromVersion is empty selects only ToVersion.
	mdSingle, countSingle := MergeGitHubReleases(releases, "", "0.4.1", false)
	if countSingle != 1 || !strings.Contains(mdSingle, "新功能 0.4.1") || strings.Contains(mdSingle, "新功能 0.4.0") {
		t.Fatalf("single mode got count=%d:\n%s", countSingle, mdSingle)
	}

	// History mode: About -> changelog merges stable releases <= 0.4.1.
	mdHist, countHist := MergeGitHubReleases(releases, "", "0.4.1", true)
	if countHist != 3 || !strings.Contains(mdHist, "释放空间") || strings.Contains(mdHist, "旧预览版") {
		t.Fatalf("history mode got count=%d:\n%s", countHist, mdHist)
	}

	// Prerelease target includes the latest prerelease(s) above the stable release, not older prereleases below stable.
	mdPre, countPre := MergeGitHubReleases(releases, "0.4.0", "0.5.0-beta.1", false)
	if countPre != 2 || !strings.Contains(mdPre, "测试预览版") || !strings.Contains(mdPre, "新功能 0.4.1") || strings.Contains(mdPre, "旧预览版") {
		t.Fatalf("prerelease range got count=%d:\n%s", countPre, mdPre)
	}
}

func TestFetchNotesFallbackChain(t *testing.T) {
	ctx := context.Background()
	localDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(localDir, ReleaseNotesAsset), []byte("# 本地说明\n\n离线可读。"), 0o600); err != nil {
		t.Fatal(err)
	}

	t.Run("prefers github api when available", func(t *testing.T) {
		payload, _ := json.Marshal([]GitHubRelease{
			{TagName: "v0.4.1", Name: "Oddward v0.4.1", Body: "API 正文"},
			{TagName: "v0.4.0", Name: "Oddward v0.4.0", Body: "旧版正文"},
		})
		c := &NotesClient{
			Repository: testRepo,
			HTTP: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				if r.URL.Host == "api.github.com" {
					return httpResponse(http.StatusOK, payload, "application/json"), nil
				}
				return httpResponse(http.StatusNotFound, nil, ""), nil
			})},
		}
		got, err := c.FetchNotes(ctx, NotesQuery{FromVersion: "0.3.3", ToVersion: "0.4.1", FallbackNotes: "短摘要"})
		if err != nil || got.Source != NotesSourceGitHubAPI || got.Versions != 2 || !strings.Contains(got.Markdown, "API 正文") {
			t.Fatalf("got %+v err=%v", got, err)
		}
	})

	t.Run("falls back to release asset when api is rate limited", func(t *testing.T) {
		c := &NotesClient{
			Repository: testRepo,
			HTTP: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				if r.URL.Host == "api.github.com" {
					return httpResponse(http.StatusForbidden, []byte("rate limit"), "text/plain"), nil
				}
				if r.URL.Host == "github.com" && strings.HasSuffix(r.URL.Path, "/releases/download/v0.4.1/release-notes.md") {
					return httpResponse(http.StatusOK, []byte("# Asset 说明\r\n\r\n走镜像也能看"), "text/markdown"), nil
				}
				return httpResponse(http.StatusNotFound, nil, ""), nil
			})},
		}
		got, err := c.FetchNotes(ctx, NotesQuery{FromVersion: "0.4.0", ToVersion: "0.4.1", FallbackNotes: "短摘要"})
		if err != nil || got.Source != NotesSourceReleaseAsset || !strings.Contains(got.Markdown, "走镜像也能看") || strings.Contains(got.Markdown, "\r") {
			t.Fatalf("got %+v err=%v", got, err)
		}
	})

	t.Run("falls back to local bundle when offline", func(t *testing.T) {
		c := &NotesClient{
			Repository: testRepo,
			HTTP: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				return nil, errors.New("offline")
			})},
		}
		got, err := c.FetchNotes(ctx, NotesQuery{ToVersion: "0.4.1", LocalDir: localDir, FallbackNotes: "短摘要"})
		if err != nil || got.Source != NotesSourceLocalBundle || !strings.Contains(got.Markdown, "离线可读") {
			t.Fatalf("got %+v err=%v", got, err)
		}
	})

	t.Run("falls back to manifest plain notes when all else fails", func(t *testing.T) {
		c := &NotesClient{
			Repository: testRepo,
			HTTP: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				return nil, errors.New("offline")
			})},
		}
		got, err := c.FetchNotes(ctx, NotesQuery{ToVersion: "0.4.1", FallbackNotes: "Oddward v0.4.1\n\n· 兜底说明"})
		if err != nil || got.Source != NotesSourceManifestFallback || !strings.Contains(got.Markdown, "兜底说明") {
			t.Fatalf("got %+v err=%v", got, err)
		}
	})
}

func TestNotesImageAllowlistValidationAndDiskCache(t *testing.T) {
	ctx := context.Background()
	goodURL := "https://raw.githubusercontent.com/" + testRepo + "/v0.4.1/docs/screenshots/oddward-v0.4.1-cover.png"
	badURLs := []string{
		"http://raw.githubusercontent.com/" + testRepo + "/v0.4.1/cover.png",
		"https://raw.githubusercontent.com/other/repo/main/cover.png",
		"https://evil.example/cover.png",
		"file:///C:/Windows/win.ini",
		"https://user:pass@raw.githubusercontent.com/" + testRepo + "/v0.4.1/cover.png",
	}
	for _, u := range badURLs {
		if err := AllowedNotesImageURL(u, testRepo); err == nil {
			t.Errorf("expected rejection for %q", u)
		}
	}
	if err := AllowedNotesImageURL(goodURL, testRepo); err != nil {
		t.Fatalf("expected allow for %q: %v", goodURL, err)
	}
	if err := AllowedNotesImageURL("https://github.com/user-attachments/assets/abc-123", testRepo); err != nil {
		t.Fatalf("expected allow for github user-attachments: %v", err)
	}

	pngBytes := tinyPNG(t, 64, 96)
	calls := 0
	cacheDir := filepath.Join(t.TempDir(), "img-cache")
	c := &NotesClient{
		Repository: testRepo,
		CacheDir:   cacheDir,
		HTTP: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			calls++
			if r.URL.String() == goodURL {
				return httpResponse(http.StatusOK, pngBytes, "image/png"), nil
			}
			return httpResponse(http.StatusOK, []byte("not-an-image"), "text/plain"), nil
		})},
	}

	got1, err := c.FetchImage(ctx, goodURL)
	if err != nil || !bytes.Equal(got1, pngBytes) || calls != 1 {
		t.Fatalf("first fetch: len=%d calls=%d err=%v", len(got1), calls, err)
	}
	// Second fetch hits verified disk cache without network.
	got2, err := c.FetchImage(ctx, goodURL)
	if err != nil || !bytes.Equal(got2, pngBytes) || calls != 1 {
		t.Fatalf("cached fetch: len=%d calls=%d err=%v", len(got2), calls, err)
	}
	// Non-image payload is rejected by imagecheck.
	badPayloadURL := "https://raw.githubusercontent.com/" + testRepo + "/v0.4.1/docs/not-image.png"
	if _, err := c.FetchImage(ctx, badPayloadURL); err == nil {
		t.Fatal("expected imagecheck rejection for non-image bytes")
	}
}

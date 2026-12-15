// SPDX-License-Identifier: GPL-3.0-or-later

package selfupdate

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/nerv-base/Oddward/internal/imagecheck"
)

// ReleaseNotesAsset is the optional Markdown release note asset uploaded
// alongside each release and bundled inside app-<version>/ for offline reading.
const ReleaseNotesAsset = "release-notes.md"

// Source identifiers reported in NotesResult.Source.
const (
	NotesSourceGitHubAPI        = "github-api"
	NotesSourceReleaseAsset     = "release-asset"
	NotesSourceLocalBundle      = "local-bundle"
	NotesSourceManifestFallback = "manifest-fallback"
)

const (
	maxReleaseNotesBytes      = 256 << 10 // 256 KiB
	maxGitHubReleasesAPIBytes = 1 << 20   // 1 MiB
	maxNotesImageBytes        = 8 << 20   // 8 MiB
	maxNotesImageSide         = 4096
	maxNotesImagePixels       = 16_000_000
	maxMergedReleases         = 10
	githubAPITimeout          = 8 * time.Second
	maxNotesCacheFiles        = 32
	maxNotesCacheBytes        = 24 << 20
)

// GitHubRelease is the public subset of a GitHub Releases API object used to
// display multi-version release notes. It never participates in update signing.
type GitHubRelease struct {
	TagName    string `json:"tag_name"`
	Name       string `json:"name"`
	Body       string `json:"body"`
	Draft      bool   `json:"draft"`
	Prerelease bool   `json:"prerelease"`
}

// NotesQuery selects which release notes to load.
type NotesQuery struct {
	// FromVersion is the exclusive lower bound for cross-version merging
	// (e.g. currently installed version before updating, or last seen version
	// after updating). Empty loads only ToVersion (or recent history when
	// IncludeHistory is true).
	FromVersion string
	// ToVersion is the inclusive upper bound (e.g. offered or current version).
	ToVersion string
	// IncludeHistory merges up to maxMergedReleases releases at or below
	// ToVersion (or all recent stable releases when ToVersion is empty).
	IncludeHistory bool
	// FallbackNotes is the verified plain-text Manifest.Notes used if no richer
	// source is available.
	FallbackNotes string
	// LocalDir is the installed app-<version> folder that may carry a bundled
	// release-notes.md for offline viewing.
	LocalDir string
}

// NotesResult is the resolved release note document for display.
type NotesResult struct {
	Markdown string
	Source   string
	Versions int
}

// NotesClient fetches display-only Markdown release notes and allowlisted
// cover illustrations. It never alters update signature verification.
type NotesClient struct {
	HTTP       *http.Client
	Repository string
	UserAgent  string
	CacheDir   string
}

var notesImageLimits = imagecheck.Limits{
	MaxBytes:  maxNotesImageBytes,
	MaxSide:   maxNotesImageSide,
	MaxPixels: maxNotesImagePixels,
	Formats:   []string{"png", "jpeg"},
}

// FetchNotes resolves Markdown release notes across sources:
//  1. GitHub Releases API (enabling cross-version merging and release history),
//  2. GitHub Release asset release-notes.md (routed through netcfg mirrors),
//  3. Local bundled release-notes.md inside LocalDir,
//  4. Signed plain-text Manifest.Notes fallback.
func (c *NotesClient) FetchNotes(ctx context.Context, q NotesQuery) (NotesResult, error) {
	if err := ctx.Err(); err != nil {
		return NotesResult{}, err
	}
	var lastErr error
	if c.HTTP != nil && c.Repository != "" {
		apiCtx, cancel := context.WithTimeout(ctx, githubAPITimeout)
		releases, err := c.fetchGitHubReleases(apiCtx)
		cancel()
		if err == nil {
			if md, count := MergeGitHubReleases(releases, q.FromVersion, q.ToVersion, q.IncludeHistory); count > 0 {
				return NotesResult{Markdown: md, Source: NotesSourceGitHubAPI, Versions: count}, nil
			}
		} else if ctx.Err() != nil {
			return NotesResult{}, ctx.Err()
		} else {
			lastErr = err
		}

		if v, err := ParseVersion(q.ToVersion); err == nil {
			assetURL := "https://github.com/" + c.Repository + "/releases/download/v" + v.String() + "/" + ReleaseNotesAsset
			body, err := c.fetchText(ctx, assetURL, maxReleaseNotesBytes)
			if err == nil {
				if md := normalizeMarkdown(body); md != "" {
					return NotesResult{Markdown: md, Source: NotesSourceReleaseAsset, Versions: 1}, nil
				}
			} else if ctx.Err() != nil {
				return NotesResult{}, ctx.Err()
			} else if lastErr == nil {
				lastErr = err
			}
		}
	}

	if q.LocalDir != "" {
		if md, err := ReadLocalReleaseNotes(q.LocalDir); err == nil && md != "" {
			return NotesResult{Markdown: md, Source: NotesSourceLocalBundle, Versions: 1}, nil
		}
	}

	if fallback := normalizeMarkdown(q.FallbackNotes); fallback != "" {
		return NotesResult{Markdown: fallback, Source: NotesSourceManifestFallback, Versions: 1}, nil
	}
	if lastErr != nil {
		return NotesResult{}, lastErr
	}
	return NotesResult{}, errors.New("未找到可显示的更新说明")
}

// MergeGitHubReleases filters and concatenates GitHub release Markdown bodies
// newest-first.
//
// Range mode (IncludeHistory == false, valid From < To): selects releases in
// (From, To]. Single mode (IncludeHistory == false, From empty or >= To):
// selects the release matching To (or the newest matching release if To is
// empty). History mode (IncludeHistory == true): selects up to maxMergedReleases
// releases at or below To (or all recent stable releases if To is empty).
func MergeGitHubReleases(releases []GitHubRelease, fromVersion, toVersion string, includeHistory bool) (string, int) {
	fromV, hasFrom := parseOptionalVersion(fromVersion)
	toV, hasTo := parseOptionalVersion(toVersion)
	rangeMode := !includeHistory && hasFrom && hasTo && toV.Compare(fromV) > 0
	showPre := hasTo && len(toV.Pre) > 0

	type candidate struct {
		ver Version
		rel GitHubRelease
	}
	candidates := make([]candidate, 0, len(releases))
	for _, r := range releases {
		if r.Draft || strings.TrimSpace(r.Body) == "" {
			continue
		}
		v, ok := parseTagVersion(r.TagName)
		if !ok {
			continue
		}
		if hasTo && v.Compare(toV) > 0 {
			continue
		}
		if rangeMode && v.Compare(fromV) <= 0 {
			continue
		}
		if !includeHistory && !rangeMode && hasTo && v.Compare(toV) != 0 {
			continue
		}
		candidates = append(candidates, candidate{ver: v, rel: r})
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		return candidates[i].ver.Compare(candidates[j].ver) > 0
	})

	var selected []candidate
	for _, cand := range candidates {
		isPre := len(cand.ver.Pre) > 0 || cand.rel.Prerelease
		if !isPre {
			// Match Starward's rule: once a stable release is reached, stop
			// showing older prereleases from before that stable version.
			showPre = false
		}
		if isPre && !showPre {
			continue
		}
		selected = append(selected, cand)
		if (!rangeMode && !includeHistory) || len(selected) >= maxMergedReleases {
			break
		}
	}
	if len(selected) == 0 {
		return "", 0
	}

	var b strings.Builder
	included := 0
	for _, cand := range selected {
		section := formatReleaseSection(cand.rel)
		if section == "" {
			continue
		}
		sep := ""
		if included > 0 {
			sep = "\n\n---\n\n"
		}
		if b.Len()+len(sep)+len(section) > maxReleaseNotesBytes {
			if included == 0 {
				return truncateUTF8(section, maxReleaseNotesBytes), 1
			}
			break
		}
		b.WriteString(sep)
		b.WriteString(section)
		included++
	}
	return b.String(), included
}

func formatReleaseSection(rel GitHubRelease) string {
	body := normalizeMarkdown(rel.Body)
	if body == "" {
		return ""
	}
	if strings.HasPrefix(body, "# ") {
		return body
	}
	title := strings.TrimSpace(rel.Name)
	if title == "" {
		tag := strings.TrimSpace(rel.TagName)
		if tag != "" {
			title = "Oddward " + tag
		}
	}
	if title == "" {
		return body
	}
	return "# " + title + "\n\n" + body
}

// ReadLocalReleaseNotes safely reads the bundled release-notes.md from an
// installed app-<version> directory. Symlinks and oversized files are refused.
func ReadLocalReleaseNotes(dir string) (string, error) {
	if dir == "" {
		return "", os.ErrNotExist
	}
	target := filepath.Join(dir, ReleaseNotesAsset)
	info, err := os.Lstat(target)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > maxReleaseNotesBytes {
		return "", errUnsafe
	}
	f, err := os.Open(target)
	if err != nil {
		return "", err
	}
	defer f.Close()
	data, err := imagecheck.ReadBoundedHint(f, maxReleaseNotesBytes, info.Size())
	if err != nil {
		return "", err
	}
	if !utf8.Valid(data) {
		return "", errUnsafe
	}
	return normalizeMarkdown(string(data)), nil
}

// AllowedNotesImageURL checks whether rawURL is an HTTPS image URL belonging
// to repository on GitHub (or GitHub release attachment hosts). Arbitrary
// third-party domains are rejected.
func AllowedNotesImageURL(rawURL, repository string) error {
	s := strings.TrimSpace(rawURL)
	if len(s) == 0 || len(s) > 2048 || !utf8.ValidString(s) {
		return errors.New("selfupdate: invalid image url")
	}
	for i := 0; i < len(s); i++ {
		if s[i] < 0x20 || s[i] == 0x7F {
			return errors.New("selfupdate: image url contains control characters")
		}
	}
	u, err := url.Parse(s)
	if err != nil || u.Scheme != "https" || u.Opaque != "" || u.User != nil {
		return errors.New("selfupdate: image url must be plain https")
	}
	host := strings.ToLower(u.Hostname())
	repoPrefix := "/" + strings.ToLower(strings.Trim(repository, "/")) + "/"
	pathLower := strings.ToLower(u.EscapedPath())
	switch host {
	case "raw.githubusercontent.com":
		if repository == "" || !strings.HasPrefix(pathLower, repoPrefix) {
			return fmt.Errorf("selfupdate: image path %q outside repository", u.Path)
		}
		return nil
	case "github.com":
		if strings.HasPrefix(pathLower, "/user-attachments/assets/") {
			return nil
		}
		if repository != "" && strings.HasPrefix(pathLower, repoPrefix) {
			return nil
		}
		return fmt.Errorf("selfupdate: github image path %q outside repository", u.Path)
	case "user-images.githubusercontent.com":
		if len(u.Path) > 1 {
			return nil
		}
	}
	return fmt.Errorf("selfupdate: image host %q is not allowlisted", host)
}

func allowedImageRedirectHost(host string) bool {
	switch strings.ToLower(host) {
	case "raw.githubusercontent.com",
		"github.com",
		"user-images.githubusercontent.com",
		"private-user-images.githubusercontent.com",
		"objects.githubusercontent.com",
		"release-assets.githubusercontent.com":
		return true
	}
	return false
}

// FetchImage downloads (or loads from CacheDir) a validated PNG/JPEG cover or
// inline illustration referenced by release notes.
func (c *NotesClient) FetchImage(ctx context.Context, rawURL string) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := AllowedNotesImageURL(rawURL, c.Repository); err != nil {
		return nil, err
	}
	if data, ok := c.readCachedImage(rawURL); ok {
		return data, nil
	}
	if c.HTTP == nil {
		return nil, errors.New("selfupdate: no HTTP client configured")
	}
	cl := *c.HTTP
	cl.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if req.URL.Scheme != "https" {
			return errors.New("selfupdate: refusing non-HTTPS image redirect")
		}
		if !allowedImageRedirectHost(req.URL.Hostname()) {
			return fmt.Errorf("selfupdate: refusing image redirect to %q", req.URL.Hostname())
		}
		if len(via) >= 5 {
			return errors.New("selfupdate: too many image redirects")
		}
		return nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", c.userAgent())
	res, err := cl.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("selfupdate: image returned %s", res.Status)
	}
	data, err := imagecheck.ReadBoundedHint(res.Body, maxNotesImageBytes, res.ContentLength)
	if err != nil {
		return nil, err
	}
	if _, _, err := imagecheck.Check(data, notesImageLimits); err != nil {
		return nil, err
	}
	c.writeCachedImage(rawURL, data)
	return data, nil
}

func (c *NotesClient) fetchGitHubReleases(ctx context.Context) ([]GitHubRelease, error) {
	endpoint := "https://api.github.com/repos/" + c.Repository + "/releases?per_page=20"
	cl := c.strictClient()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", c.userAgent())
	req.Header.Set("Accept", "application/vnd.github+json")
	res, err := cl.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("selfupdate: releases api returned %s", res.Status)
	}
	body, err := imagecheck.ReadBoundedHint(res.Body, maxGitHubReleasesAPIBytes, res.ContentLength)
	if err != nil {
		return nil, err
	}
	var releases []GitHubRelease
	if err := json.Unmarshal(body, &releases); err != nil {
		return nil, err
	}
	return releases, nil
}

func (c *NotesClient) fetchText(ctx context.Context, rawURL string, limit int64) (string, error) {
	cl := c.strictClient()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", c.userAgent())
	res, err := cl.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("selfupdate: %s returned %s", rawURL, res.Status)
	}
	body, err := imagecheck.ReadBoundedHint(res.Body, limit, res.ContentLength)
	if err != nil {
		return "", err
	}
	if !utf8.Valid(body) {
		return "", errUnsafe
	}
	return string(body), nil
}

func (c *NotesClient) strictClient() *http.Client {
	cl := *c.HTTP
	cl.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if req.URL.Scheme != "https" {
			return errors.New("selfupdate: refusing non-HTTPS redirect")
		}
		if len(via) >= 10 {
			return errors.New("selfupdate: too many redirects")
		}
		return nil
	}
	return &cl
}

func (c *NotesClient) userAgent() string {
	if c.UserAgent != "" {
		return c.UserAgent
	}
	return "Oddward"
}

func (c *NotesClient) cachePath(rawURL string) string {
	if c.CacheDir == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(rawURL))
	return filepath.Join(c.CacheDir, hex.EncodeToString(sum[:])+".img")
}

func (c *NotesClient) readCachedImage(rawURL string) ([]byte, bool) {
	p := c.cachePath(rawURL)
	if p == "" {
		return nil, false
	}
	info, err := os.Lstat(p)
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > maxNotesImageBytes {
		return nil, false
	}
	f, err := os.Open(p)
	if err != nil {
		return nil, false
	}
	defer f.Close()
	data, err := imagecheck.ReadBoundedHint(f, maxNotesImageBytes, info.Size())
	if err != nil {
		return nil, false
	}
	if _, _, err := imagecheck.Check(data, notesImageLimits); err != nil {
		return nil, false
	}
	return data, true
}

func (c *NotesClient) writeCachedImage(rawURL string, data []byte) {
	p := c.cachePath(rawURL)
	if p == "" {
		return
	}
	if err := os.MkdirAll(c.CacheDir, 0o700); err != nil {
		return
	}
	tmp, err := os.CreateTemp(c.CacheDir, ".img-*")
	if err != nil {
		return
	}
	tmpName := tmp.Name()
	_, werr := io.Copy(tmp, bytes.NewReader(data))
	cerr := tmp.Close()
	if werr != nil || cerr != nil {
		_ = os.Remove(tmpName)
		return
	}
	if err := os.Rename(tmpName, p); err != nil {
		_ = os.Remove(tmpName)
		return
	}
	c.pruneCache()
}

func (c *NotesClient) pruneCache() {
	entries, err := os.ReadDir(c.CacheDir)
	if err != nil {
		return
	}
	type item struct {
		path string
		size int64
		mod  time.Time
	}
	var items []item
	var total int64
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".img") {
			continue
		}
		info, err := e.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		items = append(items, item{path: filepath.Join(c.CacheDir, e.Name()), size: info.Size(), mod: info.ModTime()})
		total += info.Size()
	}
	if len(items) <= maxNotesCacheFiles && total <= maxNotesCacheBytes {
		return
	}
	sort.Slice(items, func(i, j int) bool { return items[i].mod.Before(items[j].mod) })
	for i := 0; i < len(items) && (len(items)-i > maxNotesCacheFiles || total > maxNotesCacheBytes); i++ {
		_ = os.Remove(items[i].path)
		total -= items[i].size
	}
}

func parseTagVersion(s string) (Version, bool) {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "v")
	s = strings.TrimPrefix(s, "V")
	return parseOptionalVersion(s)
}

func parseOptionalVersion(s string) (Version, bool) {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "v")
	s = strings.TrimPrefix(s, "V")
	if s == "" {
		return Version{}, false
	}
	v, err := ParseVersion(s)
	if err != nil {
		return Version{}, false
	}
	return v, true
}

func normalizeMarkdown(s string) string {
	s = strings.TrimPrefix(s, "\uFEFF")
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	lines := strings.Split(s, "\n")
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		trim := strings.TrimSpace(line)
		if strings.EqualFold(trim, "<br>") || strings.EqualFold(trim, "<br/>") || strings.EqualFold(trim, "<br />") {
			out = append(out, "")
			continue
		}
		out = append(out, line)
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}

func truncateUTF8(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	end := maxBytes
	for end > 0 && !utf8.RuneStart(s[end]) {
		end--
	}
	return strings.TrimSpace(s[:end])
}

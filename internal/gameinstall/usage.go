// SPDX-License-Identifier: GPL-3.0-or-later

package gameinstall

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/nerv-base/Oddward/internal/gamelayout"
	"github.com/nerv-base/Oddward/internal/gameres"
	"github.com/nerv-base/Oddward/internal/voicepack"
)

// 资源分类数组下标顺序：本体、影片、语音、截图、其他（包括暂存）。
const (
	// UsageBase 表示游戏本体资源。
	UsageBase = iota
	// UsageMovies 表示过场影片资源。
	UsageMovies
	// UsageVoice 表示语音包资源。
	UsageVoice
	// UsageScreenshots 表示游戏内截图与录像。
	UsageScreenshots
	// UsageOther 表示其他文件（包括 .oddward 暂存与缓存、官方启动器目录等）。
	UsageOther
	// UsageCategoryCount 表示资源分类数组长度。
	UsageCategoryCount
)

const (
	usageResConfigMaxBytes = 4 << 20
	usageManifestMaxBytes  = 8 << 20
)

type usageFileID struct {
	vol uint64
	hi  uint64
	lo  uint64
}

type usageStat struct {
	logical   int64
	allocated int64
	id        usageFileID
	hasID     bool
}

type usageSeen struct {
	cat       int
	logical   int64
	allocated int64
}

type usageClassifier struct {
	tags            map[string]string // 大写规范相对路径 -> 真实资源标签
	hasTags         bool
	voice           map[string]bool // 大写规范相对路径 -> 是否属于 resconfig.data 语音包
	hasVoiceCatalog bool
}

// MeasureUsage 统计游戏安装目录内五类资源的逻辑大小与实际磁盘分配大小。
// 按文件身份去重，共享硬链接仅计入一次并优先归入下标更靠前的分类（本体 < 影片 < 语音 < 截图 < 其他）。
// 根目录、祖先目录或内部任意路径为符号链接、联接点或重解析点时立即拒绝并返回 ErrUnsafeTarget。
func MeasureUsage(ctx context.Context, root string, record *InstallRecord) (logical, allocated [UsageCategoryCount]int64, err error) {
	if err = ctx.Err(); err != nil {
		return logical, allocated, err
	}
	if root == "" {
		return logical, allocated, ErrUnsafeTarget
	}
	if err = usageValidateRoot(root); err != nil {
		return logical, allocated, err
	}
	dirRoot, err := os.OpenRoot(root)
	if err != nil {
		return logical, allocated, wrapUsageErr(err)
	}
	defer dirRoot.Close()

	branch := ""
	if record != nil {
		branch = record.Branch
	}
	layout := gamelayout.Detect(root, branch)
	classifier, err := loadUsageClassifier(dirRoot, record, layout)
	if err != nil {
		return logical, allocated, err
	}

	seen := make(map[usageFileID]usageSeen, 1024)
	var unkeyedLogical, unkeyedAllocated [UsageCategoryCount]int64

	if err = walkUsageRoot(ctx, dirRoot, func(rel string, st usageStat) {
		cat := classifier.classify(rel)
		if st.hasID {
			if prev, exists := seen[st.id]; exists {
				// 同一物理文件出现多条硬链接时，保留优先级更高的分类（下标更小）。
				if cat < prev.cat {
					prev.cat = cat
					seen[st.id] = prev
				}
				return
			}
			seen[st.id] = usageSeen{
				cat:       cat,
				logical:   st.logical,
				allocated: st.allocated,
			}
			return
		}
		unkeyedLogical[cat] += st.logical
		unkeyedAllocated[cat] += st.allocated
	}); err != nil {
		return [UsageCategoryCount]int64{}, [UsageCategoryCount]int64{}, err
	}

	logical = unkeyedLogical
	allocated = unkeyedAllocated
	for _, entry := range seen {
		logical[entry.cat] += entry.logical
		allocated[entry.cat] += entry.allocated
	}
	return logical, allocated, nil
}

// loadUsageClassifier 按优先级汇总真实标签与语音目录：
// 1. 已接管安装记录中的 TargetTags 与 baseTag 目标；
// 2. 官方 NTELauncher/UserData/Patcher/PatcherSDK/ResList.xml 中尚未被记录覆盖的标签；
// 3. 游戏目录内 Client/WindowsNoEditor/HT/Content/PatchPaks/resconfig.data 解密后的语音清单。
func loadUsageClassifier(dirRoot *os.Root, record *InstallRecord, layout string) (usageClassifier, error) {
	c := usageClassifier{
		tags: make(map[string]string),
	}

	if record != nil && len(record.Targets) > 0 {
		for _, t := range record.Targets {
			norm := normalizeUsagePath(t.Path)
			if norm == "" {
				continue
			}
			if tag, ok := record.TargetTags[t.Path]; ok && tag != "" {
				c.tags[norm] = tag
			} else {
				// Oddward 安装记录中 baseTag 文件不写入 TargetTags，以空映射表示本体。
				c.tags[norm] = "baseTag"
			}
		}
		c.hasTags = len(c.tags) > 0
	}

	manifestRel := gamelayout.PatcherSDKRel(layout) + "/ResList.xml"
	manifestData, manifestReadErr := readUsageMetaFile(dirRoot, manifestRel, usageManifestMaxBytes)
	if errors.Is(manifestReadErr, os.ErrNotExist) && layout != gamelayout.Flat {
		manifestData, manifestReadErr = readUsageMetaFile(dirRoot, adoptOfficialDir+"ResList.xml", usageManifestMaxBytes)
	}
	if manifestReadErr == nil {
		if _, manifest, perr := adoptParseManifest(manifestData); perr == nil {
			mergeManifestUsageTags(c.tags, manifest)
			if len(c.tags) > 0 {
				c.hasTags = true
			}
		}
	} else if errors.Is(manifestReadErr, ErrUnsafeTarget) {
		return usageClassifier{}, manifestReadErr
	}

	resCfgRel := gamelayout.Join(layout, voicepack.ResConfigRelPath)
	if resCfgData, err := readUsageMetaFile(dirRoot, resCfgRel, usageResConfigMaxBytes); err == nil {
		if cat, perr := voicepack.ParseResConfig(resCfgData); perr == nil {
			voiceSet := make(map[string]bool)
			for _, lang := range voicepack.AllLanguages() {
				for _, p := range cat.Languages[lang].AllFiles() {
					if norm := normalizeUsagePath(p); norm != "" {
						voiceSet[norm] = true
					}
				}
			}
			c.voice = voiceSet
			c.hasVoiceCatalog = true
		}
	} else if errors.Is(err, ErrUnsafeTarget) {
		return usageClassifier{}, err
	}

	return c, nil
}

func mergeManifestUsageTags(dst map[string]string, manifest gameres.ResList) {
	addTag := func(rawPath, tag string) {
		if tag == "" {
			return
		}
		norm := normalizeUsagePath(rawPath)
		if norm == "" {
			return
		}
		if _, exists := dst[norm]; !exists {
			dst[norm] = tag
		}
	}
	baseTag := manifest.Tag
	if baseTag == "" {
		baseTag = "baseTag"
	}
	for _, f := range manifest.Files {
		addTag(f.Path, baseTag)
	}
	for _, pkg := range manifest.Packages {
		for _, entry := range pkg.Entries {
			addTag(entry.Path, baseTag)
		}
	}
	for _, group := range manifest.Tags {
		tag := group.Tag
		if tag == "" {
			continue
		}
		for _, f := range group.Files {
			addTag(f.Path, tag)
		}
		for _, pkg := range group.Packages {
			for _, entry := range pkg.Entries {
				addTag(entry.Path, tag)
			}
		}
	}
}

func readUsageMetaFile(dirRoot *os.Root, rel string, maxBytes int64) ([]byte, error) {
	if err := usageCheckSafePath(dirRoot, rel); err != nil {
		return nil, err
	}
	fi, err := dirRoot.Lstat(rel)
	if err != nil {
		return nil, err
	}
	if usageIsReparse(fi) || !fi.Mode().IsRegular() {
		return nil, ErrUnsafeTarget
	}
	if fi.Size() > maxBytes {
		return nil, ErrInvalidState
	}
	f, err := dirRoot.Open(rel)
	if err != nil {
		return nil, wrapUsageErr(err)
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxBytes {
		return nil, ErrInvalidState
	}
	return data, nil
}

func (c usageClassifier) classify(rel string) int {
	upper := normalizeUsagePath(rel)
	if upper == "" {
		return UsageOther
	}
	// 暂存与启动器工作目录始终归入「其他（包括暂存）」。
	if upper == ".ODDWARD" || strings.HasPrefix(upper, ".ODDWARD/") {
		return UsageOther
	}

	// 优先采用真实标签（InstallRecord.TargetTags / 官方 ResList.xml）。
	if tag, ok := c.tags[upper]; ok {
		switch {
		case strings.EqualFold(tag, "MoviesTag"):
			return UsageMovies
		case strings.EqualFold(tag, "ManageResTag"):
			if c.voice[upper] {
				return UsageVoice
			}
			if isMovieLayout(upper) {
				return UsageMovies
			}
			if !c.hasVoiceCatalog && isTagPatchPaksLayout(upper) {
				return UsageVoice
			}
			return UsageBase
		case strings.EqualFold(tag, "baseTag"):
			if c.voice[upper] {
				return UsageVoice
			}
			return UsageBase
		default:
			if c.voice[upper] {
				return UsageVoice
			}
			return UsageOther
		}
	}

	// 其次采用已知真实语音目录与文件布局。
	if c.voice[upper] {
		return UsageVoice
	}
	if isScreenshotLayout(upper) {
		return UsageScreenshots
	}
	if isMovieLayout(upper) {
		return UsageMovies
	}
	if !c.hasVoiceCatalog && isTagPatchPaksLayout(upper) {
		return UsageVoice
	}
	if !c.hasTags && isBaseLayout(upper) {
		return UsageBase
	}
	return UsageOther
}

func normalizeUsagePath(raw string) string {
	s := strings.TrimSpace(strings.ReplaceAll(raw, `\`, "/"))
	s = strings.TrimPrefix(s, "./")
	s = strings.TrimLeft(s, "/")
	if s == "" {
		return ""
	}
	s = strings.ToUpper(s)
	for _, prefix := range []string{"FHD/CLIENT/", "HD/CLIENT/"} {
		if strings.HasPrefix(s, prefix) {
			return "CLIENT/" + strings.TrimPrefix(s, prefix)
		}
	}
	return s
}

func isMovieLayout(upper string) bool {
	return strings.HasPrefix(upper, "CLIENT/WINDOWSNOEDITOR/HT/CONTENT/MOVIES/") ||
		strings.HasPrefix(upper, "CLIENT/WINDOWSNOEDITOR/HT/CONTENT/FFMPEG_MANA/")
}

func isTagPatchPaksLayout(upper string) bool {
	return strings.HasPrefix(upper, "CLIENT/WINDOWSNOEDITOR/HT/CONTENT/TAGPATCHPAKS/")
}

func isScreenshotLayout(upper string) bool {
	for _, prefix := range [...]string{
		"CLIENT/WINDOWSNOEDITOR/SELFIE/",
		"CLIENT/WINDOWSNOEDITOR/HT/SELFIE/",
	} {
		rest, ok := strings.CutPrefix(upper, prefix)
		if !ok {
			continue
		}
		_, afterUID, hasSlash := strings.Cut(rest, "/")
		if !hasSlash || afterUID == "" {
			continue
		}
		if strings.HasPrefix(afterUID, "SCREENSHOTS/") || strings.HasPrefix(afterUID, "FFMPEG/") {
			return true
		}
	}
	return false
}

func isBaseLayout(upper string) bool {
	return strings.HasPrefix(upper, "CLIENT/WINDOWSNOEDITOR/HT/BINARIES/") ||
		strings.HasPrefix(upper, "CLIENT/WINDOWSNOEDITOR/HT/CONTENT/PAKS/") ||
		strings.HasPrefix(upper, "CLIENT/WINDOWSNOEDITOR/ENGINE/")
}

func wrapUsageErr(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, ErrUnsafeTarget) {
		return err
	}
	msg := err.Error()
	if strings.Contains(msg, "escapes from parent") || strings.Contains(msg, "path escapes") {
		return fmt.Errorf("%w: %v", ErrUnsafeTarget, err)
	}
	return err
}

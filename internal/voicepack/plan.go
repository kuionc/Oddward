// SPDX-License-Identifier: GPL-3.0-or-later

package voicepack

import (
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/nerv-base/Oddward/internal/gameres"
)

// FileStatus 表示单个语音文件相对于当前官方清单的本地状态。
type FileStatus uint8

const (
	// FileMissing 表示磁盘上不存在该文件。
	FileMissing FileStatus = iota + 1
	// FileInstalled 表示磁盘文件大小和 MD5 均与官方清单一致。
	FileInstalled
	// FileOutdated 表示文件存在但大小不符（通常为旧版本或截断）。
	FileOutdated
	// FileCorrupt 表示文件大小匹配但 MD5 不符。
	FileCorrupt
	// FileExcluded 表示该路径出现在 managerestagdelete.data 中。
	FileExcluded
)

// LocalFile 描述某个路径在本地安装目录中的真实文件状态。
type LocalFile struct {
	Exists bool
	Size   int64
	MD5    string // 已校验时填写；若未计算可留空
}

// LocalFileState 为路径（大写规范形式）到本地文件信息的映射。
type LocalFileState struct {
	Files map[string]LocalFile
}

// FileSpec 描述一个已匹配官方 ManageResTag 清单的语音文件及其下载来源和本地对账状态。
type FileSpec struct {
	Path         string
	MD5          string
	Size         int64
	Source       gameres.Source
	Blocks       []gameres.Block
	ResourceID   string
	ResourceName string
	IsBase       bool
	Status       FileStatus
}

// LanguagePlan 汇总单个语言的目标文件集、本地状态与下载/空间预算。
type LanguagePlan struct {
	Language            Language
	Files               []FileSpec
	TotalBytes          int64
	InstalledBytes      int64
	DownloadBytes       int64
	PeakBytes           int64
	InstalledCount      int
	MissingCount        int
	OutdatedCount       int
	CorruptCount        int
	ExcludedCount       int
	BlockedByDeleteList bool
}

// Complete 报告该语言全部文件是否已安装且校验一致，并且未被删除标记阻断。
func (p LanguagePlan) Complete() bool {
	if p.BlockedByDeleteList || len(p.Files) == 0 {
		return false
	}
	return p.InstalledCount == len(p.Files)
}

// NeedDownloadFiles 返回需要下载并提交的文件列表（顶层 CAS 对象或容器 Pak 范围条目）。
func (p LanguagePlan) NeedDownloadFiles() []FileSpec {
	var out []FileSpec
	for _, f := range p.Files {
		if f.Status != FileInstalled {
			out = append(out, f)
		}
	}
	return out
}

type manifestEntry struct {
	md5    string
	size   int64
	source gameres.Source
	blocks []gameres.Block
}

func validMD5Hex(s string) bool {
	if len(s) != 32 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}

func satAddInt64(a, b int64) int64 {
	if a < 0 {
		return a
	}
	if b <= 0 {
		return a
	}
	if a > math.MaxInt64-b {
		return math.MaxInt64
	}
	return a + b
}

func insertManifestEntry(index map[string]manifestEntry, canon string, entry manifestEntry) error {
	key := strings.ToUpper(canon)
	if prev, exists := index[key]; exists {
		if prev.md5 != entry.md5 || prev.size != entry.size || prev.source != entry.source {
			return fmt.Errorf("%w: 冲突的重复清单路径 %s", ErrManifestIncomplete, canon)
		}
		return nil
	}
	index[key] = entry
	return nil
}

// BuildPlan 根据已解密的 resconfig.data、官方 ResList 的 ManageResTag（同时索引顶层 Res 与 Package/Entry）、
// 删除标记和本地状态生成单语言计划。
// 若目标语言的任一文件缺失于官方 ManageResTag、包条目范围非法或存在冲突重复路径，则返回 ErrManifestIncomplete。
// 该函数绝不修改传入的 manifest 或 gameres.DefaultResourcePolicy。
func BuildPlan(cat Catalog, manifest gameres.ResList, lang Language, deleteList map[string]bool, local LocalFileState) (LanguagePlan, error) {
	if !lang.Valid() {
		return LanguagePlan{}, ErrUnsupportedLanguage
	}
	lc, ok := cat.Languages[lang]
	if !ok || len(lc.Resources) == 0 {
		return LanguagePlan{}, ErrCatalogMalformed
	}

	index := make(map[string]manifestEntry)
	for _, tg := range manifest.Tags {
		if tg.Tag != "ManageResTag" {
			continue
		}
		for _, f := range tg.Files {
			canon := canonicalManifestPath(f.Path)
			if canon == "" {
				continue
			}
			md5Lower := strings.ToLower(f.MD5)
			if f.Size <= 0 || !validMD5Hex(md5Lower) {
				return LanguagePlan{}, fmt.Errorf("%w: 无效清单文件 %s", ErrManifestIncomplete, canon)
			}
			id := gameres.Object{MD5: md5Lower, Size: f.Size}
			entry := manifestEntry{
				md5:    md5Lower,
				size:   f.Size,
				source: gameres.Source{Kind: gameres.SourceCAS, Object: id, Size: id.Size},
				blocks: slices.Clone(f.Blocks),
			}
			if err := insertManifestEntry(index, canon, entry); err != nil {
				return LanguagePlan{}, err
			}
		}
		for _, pkg := range tg.Packages {
			if len(pkg.Entries) == 0 {
				continue
			}
			pkgPak := gameres.Object{MD5: strings.ToLower(pkg.Pak.MD5), Size: pkg.Pak.Size}
			if pkgPak.Size <= 0 || !validMD5Hex(pkgPak.MD5) {
				return LanguagePlan{}, fmt.Errorf("%w: 无效容器 Pak 标识", ErrManifestIncomplete)
			}
			for _, e := range pkg.Entries {
				canon := canonicalManifestPath(e.Path)
				eMD5 := strings.ToLower(e.MD5)
				ePak := gameres.Object{MD5: strings.ToLower(e.Pak.MD5), Size: e.Pak.Size}
				if ePak != pkgPak || e.Size <= 0 || !validMD5Hex(eMD5) || e.Offset < 0 || e.Offset > ePak.Size-e.Size {
					label := canon
					if label == "" {
						label = e.Path
					}
					return LanguagePlan{}, fmt.Errorf("%w: 无效容器条目 %s", ErrManifestIncomplete, label)
				}
				if canon == "" {
					continue
				}
				entry := manifestEntry{
					md5:    eMD5,
					size:   e.Size,
					source: gameres.Source{Kind: gameres.SourcePakRange, Object: ePak, Offset: e.Offset, Size: e.Size},
				}
				if err := insertManifestEntry(index, canon, entry); err != nil {
					return LanguagePlan{}, err
				}
			}
		}
	}

	plan := LanguagePlan{Language: lang}
	var maxExistingReplace int64
	for _, r := range lc.Resources {
		for _, p := range r.Files {
			key := strings.ToUpper(p)
			mf, found := index[key]
			if !found || mf.size <= 0 || !validMD5Hex(mf.md5) {
				return LanguagePlan{}, fmt.Errorf("%w: %s", ErrManifestIncomplete, p)
			}
			spec := FileSpec{
				Path:         p,
				MD5:          mf.md5,
				Size:         mf.size,
				Source:       mf.source,
				Blocks:       mf.blocks,
				ResourceID:   r.ID,
				ResourceName: r.Name,
				IsBase:       r.IsBase,
			}
			plan.TotalBytes = satAddInt64(plan.TotalBytes, spec.Size)

			if deleteList[key] {
				spec.Status = FileExcluded
				plan.BlockedByDeleteList = true
				plan.ExcludedCount++
				plan.DownloadBytes = satAddInt64(plan.DownloadBytes, spec.Size)
				plan.Files = append(plan.Files, spec)
				continue
			}

			lf := local.Files[key]
			switch {
			case !lf.Exists:
				spec.Status = FileMissing
				plan.MissingCount++
				plan.DownloadBytes = satAddInt64(plan.DownloadBytes, spec.Size)
			case lf.Size != spec.Size:
				spec.Status = FileOutdated
				plan.OutdatedCount++
				plan.DownloadBytes = satAddInt64(plan.DownloadBytes, spec.Size)
				maxExistingReplace = satAddInt64(maxExistingReplace, lf.Size)
			case lf.MD5 != "" && strings.EqualFold(lf.MD5, spec.MD5):
				spec.Status = FileInstalled
				plan.InstalledCount++
				plan.InstalledBytes = satAddInt64(plan.InstalledBytes, spec.Size)
			default:
				spec.Status = FileCorrupt
				plan.CorruptCount++
				plan.DownloadBytes = satAddInt64(plan.DownloadBytes, spec.Size)
				maxExistingReplace = satAddInt64(maxExistingReplace, lf.Size)
			}
			plan.Files = append(plan.Files, spec)
		}
	}
	if len(plan.Files) == 0 {
		return LanguagePlan{}, ErrCatalogMalformed
	}
	// 峰值空间保守估计（防溢出）：
	// 同卷缓存新 blob（DownloadBytes）+ 安装目录新副本（DownloadBytes）+ 被替换旧文件备份（maxExistingReplace）+ 单文件临时写入缓冲（largestDownload）。
	var largestDownload int64
	for _, f := range plan.Files {
		if f.Status != FileInstalled && f.Size > largestDownload {
			largestDownload = f.Size
		}
	}
	peak := satAddInt64(plan.DownloadBytes, plan.DownloadBytes)
	peak = satAddInt64(peak, maxExistingReplace)
	peak = satAddInt64(peak, largestDownload)
	plan.PeakBytes = peak
	return plan, nil
}

func canonicalManifestPath(raw string) string {
	s := strings.TrimLeft(strings.ReplaceAll(strings.TrimSpace(raw), `\`, "/"), "/")
	if s == "" {
		return ""
	}
	lower := strings.ToLower(s)
	switch {
	case strings.HasPrefix(lower, "client/windowsnoeditor/"):
	case strings.HasPrefix(lower, "windowsnoeditor/"):
		s = "Client/" + s
	case strings.HasPrefix(lower, "ht/content/"):
		s = "Client/WindowsNoEditor/" + s
	case strings.HasPrefix(lower, "client/"):
		return ""
	default:
		s = "Client/WindowsNoEditor/" + s
	}
	norm, err := gameres.NormalizePath(s)
	if err != nil {
		return ""
	}
	return norm
}

// SPDX-License-Identifier: GPL-3.0-or-later

package voicepack

import (
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/nerv-base/Oddward/internal/gameres"
)

func TestBuildPlanSizesAndStates(t *testing.T) {
	data, err := encodeSyntheticCatalog(syntheticRawCatalog())
	if err != nil {
		t.Fatalf("encode catalog: %v", err)
	}
	cat, err := ParseResConfig(data)
	if err != nil {
		t.Fatalf("parse catalog: %v", err)
	}
	manifest := syntheticManifestFromCatalog(cat)
	zhFiles := cat.Languages[LangZH].AllFiles()
	if len(zhFiles) != 3 {
		t.Fatalf("zh files = %d", len(zhFiles))
	}

	local := LocalFileState{
		Files: map[string]LocalFile{
			strings.ToUpper(zhFiles[0]): {
				Exists: true,
				MD5:    testMD5("payload:" + zhFiles[0]),
				Size:   int64(len("payload:" + zhFiles[0])),
			},
			strings.ToUpper(zhFiles[1]): {
				Exists: true,
				MD5:    testMD5("corrupted"),
				Size:   int64(len("payload:" + zhFiles[1])),
			},
		},
	}

	plan, err := BuildPlan(cat, manifest, LangZH, nil, local)
	if err != nil {
		t.Fatalf("BuildPlan: %v", err)
	}
	if plan.InstalledCount != 1 || plan.CorruptCount != 1 || plan.MissingCount != 1 {
		t.Fatalf("counts = installed:%d corrupt:%d missing:%d", plan.InstalledCount, plan.CorruptCount, plan.MissingCount)
	}
	if plan.InstalledBytes != int64(len("payload:"+zhFiles[0])) {
		t.Fatalf("installed bytes = %d", plan.InstalledBytes)
	}
	wantDownload := int64(len("payload:"+zhFiles[1]) + len("payload:"+zhFiles[2]))
	if plan.DownloadBytes != wantDownload {
		t.Fatalf("download bytes = %d, want %d", plan.DownloadBytes, wantDownload)
	}
	if plan.PeakBytes < wantDownload {
		t.Fatalf("peak bytes = %d, want >= %d", plan.PeakBytes, wantDownload)
	}
	if plan.Complete() {
		t.Fatal("expected incomplete plan")
	}
}

func TestBuildPlanRejectsMissingManifestEntryAndDoesNotMutatePolicy(t *testing.T) {
	data, err := encodeSyntheticCatalog(syntheticRawCatalog())
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	cat, err := ParseResConfig(data)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	manifest := syntheticManifestFromCatalog(cat)
	// 删除 ManageResTag 中的一个日语语音文件。
	var kept []gameres.File
	dropped := cat.Languages[LangJA].AllFiles()[0]
	for _, f := range manifest.Tags[0].Files {
		if !strings.EqualFold(f.Path, dropped) {
			kept = append(kept, f)
		}
	}
	manifest.Tags[0].Files = kept

	if _, err := BuildPlan(cat, manifest, LangJA, nil, LocalFileState{}); !errors.Is(err, ErrManifestIncomplete) {
		t.Fatalf("BuildPlan error = %v, want %v", err, ErrManifestIncomplete)
	}

	// 验证 DefaultResourcePolicy 仍保持忽略 TagPatchPaks/* 且不改变 Scene 行为。
	policy := gameres.DefaultResourcePolicy(nil)
	filtered := policy.FilterTags(manifest.Tags)
	if len(filtered) != 1 || len(filtered[0].Files) != 1 || !strings.HasSuffix(filtered[0].Files[0].Path, "scene.pak") {
		t.Fatalf("DefaultResourcePolicy changed: %+v", filtered)
	}
}

func TestBuildPlanFlagsDeleteList(t *testing.T) {
	data, _ := encodeSyntheticCatalog(syntheticRawCatalog())
	cat, _ := ParseResConfig(data)
	manifest := syntheticManifestFromCatalog(cat)
	target := cat.Languages[LangEN].AllFiles()[0]
	delList, err := ParseDeleteList([]byte("/TagPatchPaks/pakchunk103-Windows.pak\r\n"))
	if err != nil {
		t.Fatalf("ParseDeleteList: %v", err)
	}
	plan, err := BuildPlan(cat, manifest, LangEN, delList, LocalFileState{})
	if err != nil {
		t.Fatalf("BuildPlan: %v", err)
	}
	if !plan.BlockedByDeleteList || plan.ExcludedCount != 1 {
		t.Fatalf("expected delete list block on %s, got blocked=%v excluded=%d", target, plan.BlockedByDeleteList, plan.ExcludedCount)
	}
	// 不影响其他语言。
	koPlan, err := BuildPlan(cat, manifest, LangKO, delList, LocalFileState{})
	if err != nil {
		t.Fatalf("BuildPlan ko: %v", err)
	}
	if koPlan.BlockedByDeleteList {
		t.Fatal("unrelated language was blocked by delete list")
	}
}

func TestBuildPlanPeakBytesAndOverflow(t *testing.T) {
	data, err := encodeSyntheticCatalog(syntheticRawCatalog())
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	cat, err := ParseResConfig(data)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	manifest := syntheticManifestFromCatalog(cat)
	zhFiles := cat.Languages[LangZH].AllFiles()
	p0 := int64(len("payload:" + zhFiles[0]))
	p1 := int64(len("payload:" + zhFiles[1]))
	p2 := int64(len("payload:" + zhFiles[2]))

	// zhFiles[0]：损坏（大小相同但 MD5 不同），将替换并备份 p0 字节
	// zhFiles[1]：过期（大小不同），将替换并备份 100 字节
	// zhFiles[2]：缺失，需完整下载
	local := LocalFileState{
		Files: map[string]LocalFile{
			strings.ToUpper(zhFiles[0]): {Exists: true, Size: p0, MD5: testMD5("bad")},
			strings.ToUpper(zhFiles[1]): {Exists: true, Size: 100, MD5: testMD5("old")},
		},
	}
	plan, err := BuildPlan(cat, manifest, LangZH, nil, local)
	if err != nil {
		t.Fatalf("BuildPlan: %v", err)
	}
	download := p0 + p1 + p2
	maxExisting := p0 + 100
	largest := max(p0, max(p1, p2))
	wantPeak := 2*download + maxExisting + largest
	if plan.PeakBytes != wantPeak {
		t.Fatalf("PeakBytes = %d, want %d (2*%d + %d + %d)", plan.PeakBytes, wantPeak, download, maxExisting, largest)
	}

	// 验证超大尺寸时防溢出饱和到 math.MaxInt64，绝不回绕为负数。
	huge := int64(math.MaxInt64/2 + 16)
	hugeManifest := gameres.ResList{
		Version: "1.6.8",
		Tags: []gameres.TagGroup{{
			Version: "1.6.8",
			Tag:     "ManageResTag",
			Files: []gameres.File{
				{Path: zhFiles[0], MD5: testMD5("a"), Size: huge},
				{Path: zhFiles[1], MD5: testMD5("b"), Size: huge},
				{Path: zhFiles[2], MD5: testMD5("c"), Size: 1024},
			},
		}},
	}
	hugePlan, err := BuildPlan(cat, hugeManifest, LangZH, nil, LocalFileState{})
	if err != nil {
		t.Fatalf("BuildPlan huge: %v", err)
	}
	if hugePlan.PeakBytes != math.MaxInt64 || hugePlan.TotalBytes != math.MaxInt64 || hugePlan.DownloadBytes != math.MaxInt64 {
		t.Fatalf("expected overflow saturation to MaxInt64, got total=%d dl=%d peak=%d", hugePlan.TotalBytes, hugePlan.DownloadBytes, hugePlan.PeakBytes)
	}
}

func TestBuildPlanRejectsInvalidAndConflictingPackageEntries(t *testing.T) {
	data, _ := encodeSyntheticCatalog(syntheticRawCatalog())
	cat, _ := ParseResConfig(data)
	jaFiles := cat.Languages[LangJA].AllFiles()
	pakPayload := "header:" + "payload:" + jaFiles[1] + ":tail"
	pakObj := gameres.Object{MD5: testMD5(pakPayload), Size: int64(len(pakPayload))}
	otherPak := gameres.Object{MD5: testMD5("other-pak"), Size: int64(len(pakPayload))}
	entryObj := gameres.Object{MD5: testMD5("payload:" + jaFiles[1]), Size: int64(len("payload:" + jaFiles[1]))}

	baseManifest := func() gameres.ResList {
		return syntheticManifestFromCatalog(cat)
	}

	// 1. 同一路径在 Files 与 Packages 中同时出现且来源不同（即便 MD5/Size 相同）必须拒绝。
	mDual := baseManifest()
	mDual.Tags[0].Packages = append(mDual.Tags[0].Packages, gameres.Package{
		Pak: pakObj,
		Entries: []gameres.Entry{{
			Path:   jaFiles[0],
			Pak:    pakObj,
			Offset: 7,
			Size:   int64(len("payload:" + jaFiles[0])),
			MD5:    testMD5("payload:" + jaFiles[0]),
		}},
	})
	if _, err := BuildPlan(cat, mDual, LangJA, nil, LocalFileState{}); !errors.Is(err, ErrManifestIncomplete) {
		t.Fatalf("dual source conflict error = %v, want %v", err, ErrManifestIncomplete)
	}

	// 2. 同一路径映射到不同身份必须拒绝。
	mDiffID := baseManifest()
	mDiffID.Tags[0].Files = append(mDiffID.Tags[0].Files, gameres.File{
		Path: jaFiles[0],
		MD5:  testMD5("different"),
		Size: 9,
	})
	if _, err := BuildPlan(cat, mDiffID, LangJA, nil, LocalFileState{}); !errors.Is(err, ErrManifestIncomplete) {
		t.Fatalf("different identity duplicate error = %v, want %v", err, ErrManifestIncomplete)
	}

	// 3. e.Pak 与 pkg.Pak 不一致必须拒绝。
	mBadPak := baseManifest()
	mBadPak.Tags[0].Packages[1].Entries[0].Pak = otherPak
	if _, err := BuildPlan(cat, mBadPak, LangJA, nil, LocalFileState{}); !errors.Is(err, ErrManifestIncomplete) {
		t.Fatalf("mismatched e.Pak error = %v, want %v", err, ErrManifestIncomplete)
	}

	// 4. 越界 Offset / 溢出 Offset+Size 必须拒绝。
	mOverflow := baseManifest()
	mOverflow.Tags[0].Packages[1].Entries[0].Offset = math.MaxInt64 - 1
	mOverflow.Tags[0].Packages[1].Entries[0].Size = entryObj.Size
	if _, err := BuildPlan(cat, mOverflow, LangJA, nil, LocalFileState{}); !errors.Is(err, ErrManifestIncomplete) {
		t.Fatalf("overflow offset error = %v, want %v", err, ErrManifestIncomplete)
	}

	// 5. 负 Offset 必须拒绝。
	mNeg := baseManifest()
	mNeg.Tags[0].Packages[1].Entries[0].Offset = -1
	if _, err := BuildPlan(cat, mNeg, LangJA, nil, LocalFileState{}); !errors.Is(err, ErrManifestIncomplete) {
		t.Fatalf("negative offset error = %v, want %v", err, ErrManifestIncomplete)
	}

	// 6. 非法十六进制 MD5 必须拒绝。
	mBadMD5 := baseManifest()
	mBadMD5.Tags[0].Files[0].MD5 = strings.Repeat("z", 32)
	if _, err := BuildPlan(cat, mBadMD5, LangZH, nil, LocalFileState{}); !errors.Is(err, ErrManifestIncomplete) {
		t.Fatalf("non-hex md5 error = %v, want %v", err, ErrManifestIncomplete)
	}

	// 7. 同一路径完全一致的重复条目允许幂等通过。
	mSameDup := baseManifest()
	mSameDup.Tags[0].Files = append(mSameDup.Tags[0].Files, mSameDup.Tags[0].Files[0])
	if _, err := BuildPlan(cat, mSameDup, LangZH, nil, LocalFileState{}); err != nil {
		t.Fatalf("identical duplicate should be accepted, got %v", err)
	}
}

func TestBuildPlanIndexesMixedResAndPackageEntriesWithSources(t *testing.T) {
	raw := syntheticRawCatalog()
	items := raw["resources"].([]any)
	items[1] = map[string]any{
		"id":   "SoundActivity_101_11",
		"name": "zh_1.1",
		"files": map[string]any{
			"Windows": []string{
				"TagPatchPaks/pakchunk101_1-Windows.ucas",
				"TagPatchPaks/pakchunk101_1-Windows.utoc",
			},
		},
	}
	data, err := encodeSyntheticCatalog(raw)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	cat, err := ParseResConfig(data)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	manifest := syntheticManifestFromCatalog(cat)
	// 给顶层 .pak 附带 Blocks，验证顶层文件保留 Blocks；包内条目必须置空 Blocks。
	zhPak := cat.Languages[LangZH].AllFiles()[0]
	zhPakSize := int64(len("payload:" + zhPak))
	wantBlocks := []gameres.Block{{Index: 0, Start: 0, Size: zhPakSize, MD5: testMD5("payload:" + zhPak)}}
	for i := range manifest.Tags[0].Files {
		if strings.EqualFold(manifest.Tags[0].Files[i].Path, zhPak) {
			manifest.Tags[0].Files[i].Blocks = wantBlocks
		}
	}

	plan, err := BuildPlan(cat, manifest, LangZH, nil, LocalFileState{})
	if err != nil {
		t.Fatalf("BuildPlan: %v", err)
	}
	if len(plan.Files) != 4 {
		t.Fatalf("zh files = %d, want 4", len(plan.Files))
	}
	// 文件 0：顶层 .pak -> SourceCAS，保留 Blocks。
	f0 := plan.Files[0]
	wantObj0 := gameres.Object{MD5: f0.MD5, Size: f0.Size}
	if f0.Source != (gameres.Source{Kind: gameres.SourceCAS, Object: wantObj0, Size: f0.Size}) {
		t.Fatalf("top-level source = %+v", f0.Source)
	}
	if len(f0.Blocks) != 1 || f0.Blocks[0] != wantBlocks[0] {
		t.Fatalf("top-level blocks = %+v, want %+v", f0.Blocks, wantBlocks)
	}
	// 文件 1..3：.sig/.ucas/.utoc -> SourcePakRange，Blocks 为 nil，目标 MD5/Size 仍是条目本身。
	zhPkg := manifest.Tags[0].Packages[0]
	for idx, f := range plan.Files[1:] {
		wantEntry := zhPkg.Entries[idx]
		if f.MD5 != strings.ToLower(wantEntry.MD5) || f.Size != wantEntry.Size {
			t.Fatalf("entry %d identity = %s.%d, want %s.%d", idx, f.MD5, f.Size, wantEntry.MD5, wantEntry.Size)
		}
		wantSrc := gameres.Source{Kind: gameres.SourcePakRange, Object: zhPkg.Pak, Offset: wantEntry.Offset, Size: wantEntry.Size}
		if f.Source != wantSrc {
			t.Fatalf("entry %d source = %+v, want %+v", idx, f.Source, wantSrc)
		}
		if f.Blocks != nil {
			t.Fatalf("entry %d blocks should be nil, got %+v", idx, f.Blocks)
		}
	}
}

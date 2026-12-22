//go:build windows

// SPDX-License-Identifier: GPL-3.0-or-later
package gameinstall

import (
	"bytes"
	"context"
	"crypto/md5"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nerv-base/Oddward/internal/database/dbtest"
	"github.com/nerv-base/Oddward/internal/gamedl"
	"github.com/nerv-base/Oddward/internal/gameres"
	"golang.org/x/sys/windows"
)

// reuseNoNetworkTransport 确保复用与规划过程绝不发起任何网络请求。
type reuseNoNetworkTransport struct{ t *testing.T }

func (rt reuseNoNetworkTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	rt.t.Errorf("unexpected network request: %s", r.URL.String())
	return nil, errors.New("network disabled in reuse test")
}

func reuseOpenEngine(t *testing.T, workRoot string) *gamedl.Engine {
	t.Helper()
	if err := os.MkdirAll(workRoot, 0700); err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Transport: reuseNoNetworkTransport{t: t}}
	eng, err := gamedl.New(gamedl.Options{
		DB:        dbtest.Open(t),
		WorkRoot:  workRoot,
		StateRoot: t.TempDir(),
		Client:    client,
		Resolve: func(context.Context, gameres.Source) ([]string, error) {
			return nil, errors.New("network resolver must not be called")
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = eng.Close() })
	return eng
}

func reuseMakeBytes(seed byte, size int) []byte {
	buf := make([]byte, size)
	for i := range buf {
		buf[i] = seed + byte(i%251)
	}
	return buf
}

func reusePutBytes(t *testing.T, root, rel string, data []byte) InstallTarget {
	t.Helper()
	full := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, data, 0600); err != nil {
		t.Fatal(err)
	}
	return InstallTarget{
		Path: rel,
		MD5:  fmt.Sprintf("%x", md5.Sum(data)),
		Size: int64(len(data)),
	}
}

func reuseTargetForBytes(rel string, data []byte) InstallTarget {
	return InstallTarget{
		Path: rel,
		MD5:  fmt.Sprintf("%x", md5.Sum(data)),
		Size: int64(len(data)),
	}
}

func reuseFileInfo(t *testing.T, path string) (fileID string, links uint32, mtime time.Time) {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(windows.Handle(f.Fd()), &info); err != nil {
		t.Fatal(err)
	}
	return formatFileID(info.VolumeSerialNumber, info.FileIndexHigh, info.FileIndexLow),
		info.NumberOfLinks,
		time.Unix(0, info.LastWriteTime.Nanoseconds()).UTC()
}

func reuseAssertNoTempParts(t *testing.T, workRoot string) {
	t.Helper()
	tmpDir := filepath.Join(workRoot, "cache", "tmp")
	entries, err := os.ReadDir(tmpDir)
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "reuse-") {
			t.Fatalf("leftover reuse temp file: %s", e.Name())
		}
	}
}

type reuseLocalSnapshot struct {
	cached map[gameres.Object]bool
}

func (l reuseLocalSnapshot) Identity(string) (gameres.Object, bool) { return gameres.Object{}, false }
func (l reuseLocalSnapshot) Trusted(string, gameres.Object) bool    { return false }
func (l reuseLocalSnapshot) Cached(obj gameres.Object) bool         { return l.cached[obj] }

func TestReuseCopiesMatchingFilesIndependentlyAndConsumesWithInstall(t *testing.T) {
	ctx := context.Background()
	srcRoot := filepath.Join(t.TempDir(), "cn-source")
	dstRoot := filepath.Join(t.TempDir(), "target-install")
	workRoot := filepath.Join(dstRoot, ".oddward")
	eng := reuseOpenEngine(t, workRoot)

	// 准备多类目标：小文件、大于 1 MiB 的分块复制文件、同内容重复目标、缺失文件、大小不符、MD5 不符。
	smallData := reuseMakeBytes(11, 4096)
	largeData := reuseMakeBytes(23, (1<<20)+12345)
	missingData := reuseMakeBytes(37, 2048)
	wrongSizeData := reuseMakeBytes(41, 1024)
	tamperedOrig := reuseMakeBytes(53, 8192)
	tamperedDisk := append([]byte(nil), tamperedOrig...)
	tamperedDisk[len(tamperedDisk)/2] ^= 0xFF

	tSmall := reusePutBytes(t, srcRoot, "Client/WindowsNoEditor/HT/Content/Paks/small.pak", smallData)
	tLarge := reusePutBytes(t, srcRoot, "Client/WindowsNoEditor/HT/Content/Paks/large.pak", largeData)
	tDup := InstallTarget{
		Path: "Client/WindowsNoEditor/HT/Content/Paks/small_dup.pak",
		MD5:  tSmall.MD5,
		Size: tSmall.Size,
	}
	tMissing := reuseTargetForBytes("Client/WindowsNoEditor/HT/Content/Paks/missing.pak", missingData)
	tWrongSize := reuseTargetForBytes("Client/WindowsNoEditor/HT/Content/Paks/wrongsize.pak", wrongSizeData)
	reusePutBytes(t, srcRoot, tWrongSize.Path, reuseMakeBytes(41, 900))
	tTampered := reuseTargetForBytes("Client/WindowsNoEditor/HT/Content/Paks/tampered.pak", tamperedOrig)
	reusePutBytes(t, srcRoot, tTampered.Path, tamperedDisk)

	beforeSrc := adoptSnapshot(t, srcRoot)

	var lastProg ReuseProgress
	res, err := ReuseLocalFiles(ctx, ReuseInput{
		SourceRoot:   srcRoot,
		TargetRoot:   dstRoot,
		DestWorkRoot: workRoot,
		DestEngine:   eng,
		Targets:      []InstallTarget{tSmall, tLarge, tDup, tMissing, tWrongSize, tTampered},
		Progress: func(p ReuseProgress) {
			lastProg = p
		},
	})
	if err != nil {
		t.Fatalf("ReuseLocalFiles failed: %v", err)
	}

	// 源目录必须严格只读且未发生任何变更。
	afterSrc := adoptSnapshot(t, srcRoot)
	if len(beforeSrc) != len(afterSrc) {
		t.Fatalf("source file count changed: before=%d after=%d", len(beforeSrc), len(afterSrc))
	}
	for k, v := range beforeSrc {
		if afterSrc[k] != v {
			t.Fatalf("source file modified: %s", k)
		}
	}

	// 检查匹配、复制去重、缺失与失配统计。
	if len(res.Matched) != 3 {
		t.Fatalf("Matched=%d, want 3", len(res.Matched))
	}
	if len(res.Copied) != 2 {
		t.Fatalf("Copied=%d, want 2 (duplicate object must copy once)", len(res.Copied))
	}
	wantCopiedBytes := tSmall.Size + tLarge.Size
	if res.CopiedBytes != wantCopiedBytes {
		t.Fatalf("CopiedBytes=%d, want %d", res.CopiedBytes, wantCopiedBytes)
	}
	if len(res.AlreadyCached) != 0 || res.CachedBytes != 0 {
		t.Fatalf("unexpected AlreadyCached=%d CachedBytes=%d", len(res.AlreadyCached), res.CachedBytes)
	}
	if len(res.Missing) != 1 || res.Missing[0].Path != tMissing.Path {
		t.Fatalf("Missing=%+v, want [%s]", res.Missing, tMissing.Path)
	}
	if len(res.Mismatched) != 2 {
		t.Fatalf("Mismatched=%+v, want 2", res.Mismatched)
	}
	reasons := map[string]string{}
	for _, m := range res.Mismatched {
		reasons[m.Path] = m.Reason
	}
	if reasons[tWrongSize.Path] != "size" || reasons[tTampered.Path] != "md5" {
		t.Fatalf("unexpected mismatch reasons: %+v", reasons)
	}
	if lastProg.FilesDone != 6 || lastProg.FilesTotal != 6 || lastProg.CopiedBytes != wantCopiedBytes {
		t.Fatalf("unexpected final progress: %+v", lastProg)
	}
	reuseAssertNoTempParts(t, workRoot)

	// 验证目标缓存存在、无链接（单链接且 NTFS FileID 与源文件不同）、可通过完整校验。
	for _, tc := range []struct {
		target InstallTarget
		data   []byte
	}{
		{tSmall, smallData},
		{tLarge, largeData},
	} {
		obj := gameres.Object{MD5: tc.target.MD5, Size: tc.target.Size}
		rel, err := eng.BlobSource(ctx, obj)
		if err != nil {
			t.Fatalf("BlobSource(%s): %v", obj, err)
		}
		f, err := eng.OpenBlob(ctx, obj)
		if err != nil {
			t.Fatalf("OpenBlob(%s): %v", obj, err)
		}
		got, err := io.ReadAll(f)
		_ = f.Close()
		if err != nil || !bytes.Equal(got, tc.data) {
			t.Fatalf("OpenBlob content mismatch for %s: %v", obj, err)
		}
		if _, hit, err := eng.VerifyBlobFast(ctx, obj, nil); err != nil || !hit {
			t.Fatalf("expected stamp hit for %s: hit=%v err=%v", obj, hit, err)
		}
		srcID, srcLinks, _ := reuseFileInfo(t, filepath.Join(srcRoot, filepath.FromSlash(tc.target.Path)))
		dstID, dstLinks, _ := reuseFileInfo(t, filepath.Join(workRoot, filepath.FromSlash(rel)))
		if srcLinks != 1 || dstLinks != 1 {
			t.Fatalf("expected single link: srcLinks=%d dstLinks=%d", srcLinks, dstLinks)
		}
		if srcID == dstID {
			t.Fatalf("blob shares NTFS FileID with source (link detected): %s", srcID)
		}
	}

	// 缺失与篡改文件绝不能出现在目标缓存中。
	for _, bad := range []InstallTarget{tMissing, tWrongSize, tTampered} {
		obj := gameres.Object{MD5: bad.MD5, Size: bad.Size}
		if _, err := eng.BlobSource(ctx, obj); err == nil {
			t.Fatalf("bad target entered cache: %s", bad.Path)
		}
	}

	// 验证实际资源规划复用：gameres.BuildPlan 选择 ActionInstallCached 且零下载量。
	manifest := gameres.ResList{
		Version: "1.6.0",
		Tag:     "baseTag",
		Files: []gameres.File{
			{Path: tSmall.Path, MD5: tSmall.MD5, Size: tSmall.Size},
			{Path: tLarge.Path, MD5: tLarge.MD5, Size: tLarge.Size},
			{Path: tDup.Path, MD5: tDup.MD5, Size: tDup.Size},
		},
	}
	cachedObjs := map[gameres.Object]bool{}
	for _, tgt := range res.Matched {
		obj := gameres.Object{MD5: tgt.MD5, Size: tgt.Size}
		if _, _, err := eng.VerifyBlobFast(ctx, obj, nil); err == nil {
			cachedObjs[obj] = true
		}
	}
	plan, err := gameres.BuildPlan(&manifest, nil, reuseLocalSnapshot{cached: cachedObjs}, gameres.Capabilities{}, gameres.AvailabilitySnapshot{}, gameres.BudgetInput{
		VolumeFreeBytes: 10 << 30,
		CacheFreeBytes:  10 << 30,
	})
	if err != nil {
		t.Fatalf("BuildPlan: %v", err)
	}
	if plan.DownloadBytes != 0 {
		t.Fatalf("plan.DownloadBytes=%d, want 0", plan.DownloadBytes)
	}
	for _, pt := range plan.Targets {
		if pt.Action != gameres.ActionInstallCached {
			t.Fatalf("target %s action=%v, want ActionInstallCached", pt.Path, pt.Action)
		}
	}

	// 验证 gamedl.Remaining 为 0，且 gamedl.Engine.Run 零 HTTP 请求直接完成。
	var transfers []gamedl.Transfer
	seenObj := map[gameres.Object]bool{}
	for _, tgt := range []InstallTarget{tSmall, tLarge} {
		obj := gameres.Object{MD5: tgt.MD5, Size: tgt.Size}
		if seenObj[obj] {
			continue
		}
		seenObj[obj] = true
		transfers = append(transfers, gamedl.Transfer{
			Object: obj,
			Source: gameres.Source{Kind: gameres.SourceCAS, Object: obj},
		})
	}
	rem, err := eng.Remaining(ctx, transfers)
	if err != nil || rem != 0 {
		t.Fatalf("Remaining=%d err=%v, want 0,nil", rem, err)
	}
	dlTask := gamedl.Task{
		ID:        "reuse-verify",
		Kind:      gamedl.TaskVerifyOnly,
		ListHash:  "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
		Transfers: transfers,
	}
	if err := eng.Run(ctx, dlTask, nil); err != nil {
		t.Fatalf("Engine.Run(TaskVerifyOnly): %v", err)
	}

	// 通过 gameinstall 原有完整校验与中断恢复机制消费目标缓存并完成安装。
	store := newStore(t, dbtest.Open(t), t.TempDir())
	key, err := InstallKey(dstRoot)
	if err != nil {
		t.Fatal(err)
	}
	candidate := InstallRecord{
		Schema:         2,
		InstallKey:     key,
		Root:           dstRoot,
		Mode:           "fresh",
		State:          "installing",
		Branch:         "PC_160_FHD",
		Version:        "1.6.0",
		ListHash:       fmt.Sprintf("%x", md5.Sum([]byte("reuse list"))),
		ManifestDigest: fmt.Sprintf("%x", md5.Sum([]byte("reuse manifest"))),
		CreatedAt:      time.Now().UTC(),
		VerifyCoverage: "none",
		Targets:        []InstallTarget{tSmall, tLarge, tDup},
	}
	files := make([]TxnFile, 0, len(candidate.Targets))
	for _, tgt := range candidate.Targets {
		obj := gameres.Object{MD5: tgt.MD5, Size: tgt.Size}
		blobRel, err := eng.BlobSource(ctx, obj)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, TxnFile{
			Path:   tgt.Path,
			Source: blobRel,
			MD5:    tgt.MD5,
			Size:   tgt.Size,
			Retain: tgt.MD5 == tSmall.MD5, // 共享 blob 需保留供第二个目标复用。
		})
	}
	stopErr := errors.New("synthetic interruption after journal")
	in := TxnInput{
		Root:      dstRoot,
		WorkRoot:  workRoot,
		TxnID:     "reuse-fresh-1",
		Candidate: candidate,
		Files:     files,
		Guard:     func(context.Context) error { return nil },
		FreeBytes: func(context.Context) (int64, error) { return 1 << 30, nil },
		Checkpoint: func(point string) error {
			if point == "after-journal" {
				return stopErr
			}
			return nil
		},
	}
	if _, err := store.Commit(ctx, in); !errors.Is(err, stopErr) {
		t.Fatalf("expected checkpoint stop, got %v", err)
	}
	restarted := newStore(t, store.db, store.stateRoot)
	if _, err := restarted.Recover(ctx, dstRoot, workRoot, in.Guard); err != nil {
		t.Fatalf("Recover: %v", err)
	}
	if _, err := restarted.ResumeCommit(ctx, dstRoot, workRoot, in.Guard, in.FreeBytes, 0); err != nil {
		t.Fatalf("ResumeCommit: %v", err)
	}
	txnScaleAssertHashes(t, dstRoot, candidate.Targets)
	installedRec, err := restarted.ReadInstall(dstRoot)
	if err != nil {
		t.Fatal(err)
	}
	if installedRec.State != "ready" || installedRec.VerifyCoverage != "full" || installedRec.VerifiedTargets != len(candidate.Targets) {
		t.Fatalf("unexpected installed record: %+v", installedRec)
	}
}

func TestReuseNoOverwritePreservesExistingValidBlobAndUnrelatedFiles(t *testing.T) {
	ctx := context.Background()
	srcRoot := filepath.Join(t.TempDir(), "cn-source")
	dstRoot := filepath.Join(t.TempDir(), "target-install")
	workRoot := filepath.Join(dstRoot, ".oddward")
	eng := reuseOpenEngine(t, workRoot)

	dataA := reuseMakeBytes(1, 4096)
	dataB := reuseMakeBytes(2, 4096)
	dataC := reuseMakeBytes(3, 4096)
	dataD := reuseMakeBytes(4, 4096)
	tA := reuseTargetForBytes("Client/WindowsNoEditor/HT/Content/Paks/a.pak", dataA)
	tB := reusePutBytes(t, srcRoot, "Client/WindowsNoEditor/HT/Content/Paks/b.pak", dataB)
	tC := reusePutBytes(t, srcRoot, "Client/WindowsNoEditor/HT/Content/Paks/c.pak", dataC)
	tD := reusePutBytes(t, srcRoot, "Client/WindowsNoEditor/HT/Content/Paks/d.pak", dataD)

	// 即使源目录中 a.pak 已被篡改，只要目标缓存已有有效 blob，也不应覆盖它。
	tamperedA := append([]byte(nil), dataA...)
	tamperedA[0] ^= 0xFF
	reusePutBytes(t, srcRoot, tA.Path, tamperedA)

	objA := gameres.Object{MD5: tA.MD5, Size: tA.Size}
	objC := gameres.Object{MD5: tC.MD5, Size: tC.Size}
	objD := gameres.Object{MD5: tD.MD5, Size: tD.Size}

	// 预置有效的 objA。
	tmpA := "cache/tmp/preseed-a.part"
	txnPut(t, workRoot, tmpA, string(dataA))
	if err := eng.Publish(ctx, objA, tmpA); err != nil {
		t.Fatal(err)
	}
	blobAPath := filepath.Join(workRoot, "cache", "blobs", objA.String())
	beforeID, beforeLinks, beforeMtime := reuseFileInfo(t, blobAPath)

	// 预置无关标记文件，确保绝不会被覆盖或删除。
	unrelatedTmp := filepath.Join(workRoot, "cache", "tmp", "unrelated.txt")
	if err := os.WriteFile(unrelatedTmp, []byte("keep-tmp"), 0600); err != nil {
		t.Fatal(err)
	}
	unrelatedTarget := filepath.Join(dstRoot, "keep.txt")
	if err := os.WriteFile(unrelatedTarget, []byte("keep-target"), 0600); err != nil {
		t.Fatal(err)
	}

	// 预置损坏的 objC：源已被篡改时不应覆盖既有文件且不得入库；源有效时应通过 Publish 校验后安全修复。
	blobCPath := filepath.Join(workRoot, "cache", "blobs", objC.String())
	corruptC := bytes.Repeat([]byte("X"), len(dataC))
	if err := os.WriteFile(blobCPath, corruptC, 0600); err != nil {
		t.Fatal(err)
	}
	tamperedC := append([]byte(nil), dataC...)
	tamperedC[len(tamperedC)-1] ^= 0xFF
	badSrcRoot := filepath.Join(t.TempDir(), "bad-cn-source")
	reusePutBytes(t, badSrcRoot, tC.Path, tamperedC)
	badRes, err := ReuseLocalFiles(ctx, ReuseInput{
		SourceRoot:   badSrcRoot,
		TargetRoot:   dstRoot,
		DestWorkRoot: workRoot,
		DestEngine:   eng,
		Targets:      []InstallTarget{tC},
	})
	if err != nil {
		t.Fatalf("ReuseLocalFiles(tampered C): %v", err)
	}
	if len(badRes.Mismatched) != 1 || badRes.Mismatched[0].Reason != "md5" || len(badRes.Copied) != 0 {
		t.Fatalf("unexpected tampered C result: %+v", badRes)
	}
	if got, err := os.ReadFile(blobCPath); err != nil || !bytes.Equal(got, corruptC) {
		t.Fatalf("tampered source must not overwrite existing cache file: %v", err)
	}
	reuseAssertNoTempParts(t, workRoot)

	res, err := ReuseLocalFiles(ctx, ReuseInput{
		SourceRoot:   srcRoot,
		TargetRoot:   dstRoot,
		DestWorkRoot: workRoot,
		DestEngine:   eng,
		Targets:      []InstallTarget{tA, tB, tC},
	})
	if err != nil {
		t.Fatalf("ReuseLocalFiles: %v", err)
	}
	if len(res.AlreadyCached) != 1 || res.AlreadyCached[0] != objA || res.CachedBytes != objA.Size {
		t.Fatalf("unexpected AlreadyCached=%+v CachedBytes=%d", res.AlreadyCached, res.CachedBytes)
	}
	if len(res.Copied) != 2 || res.CopiedBytes != tB.Size+tC.Size {
		t.Fatalf("unexpected Copied=%+v CopiedBytes=%d", res.Copied, res.CopiedBytes)
	}

	afterID, afterLinks, afterMtime := reuseFileInfo(t, blobAPath)
	if beforeID != afterID || beforeLinks != afterLinks || !beforeMtime.Equal(afterMtime) {
		t.Fatalf("existing valid blob was overwritten: before=(%s,%d,%s) after=(%s,%d,%s)",
			beforeID, beforeLinks, beforeMtime, afterID, afterLinks, afterMtime)
	}
	if got, err := os.ReadFile(unrelatedTmp); err != nil || string(got) != "keep-tmp" {
		t.Fatalf("unrelated tmp file modified: %q %v", got, err)
	}
	if got, err := os.ReadFile(unrelatedTarget); err != nil || string(got) != "keep-target" {
		t.Fatalf("unrelated target file modified: %q %v", got, err)
	}
	if err := eng.VerifyBlob(ctx, objC, nil); err != nil {
		t.Fatalf("corrupt cache blob not repaired from verified source: %v", err)
	}

	// 预置硬链接于目标缓存路径 objD：必须拒绝且不删除既有文件。
	blobDPath := filepath.Join(workRoot, "cache", "blobs", objD.String())
	if err := os.WriteFile(blobDPath, dataD, 0600); err != nil {
		t.Fatal(err)
	}
	linkOther := filepath.Join(t.TempDir(), "hardlink-d")
	if err := os.Link(blobDPath, linkOther); err != nil {
		t.Fatal(err)
	}
	_, err = ReuseLocalFiles(ctx, ReuseInput{
		SourceRoot:   srcRoot,
		TargetRoot:   dstRoot,
		DestWorkRoot: workRoot,
		DestEngine:   eng,
		Targets:      []InstallTarget{tD},
	})
	if !errors.Is(err, ErrUnsafeTarget) {
		t.Fatalf("expected ErrUnsafeTarget for hardlinked dest blob, got %v", err)
	}
	if _, statErr := os.Stat(blobDPath); statErr != nil {
		t.Fatalf("hardlinked dest blob should not be removed: %v", statErr)
	}
	reuseAssertNoTempParts(t, workRoot)
}

func TestReuseRejectsReparsePoints(t *testing.T) {
	cases := []string{
		"source-root-junction",
		"source-parent-junction",
		"source-file-hardlink",
		"dest-work-junction",
		"target-root-junction",
	}
	for _, name := range cases {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			realSrc := filepath.Join(t.TempDir(), "real-src")
			realDst := filepath.Join(t.TempDir(), "real-dst")
			realWork := filepath.Join(realDst, ".oddward")
			data := reuseMakeBytes(9, 1024)
			tgt := reusePutBytes(t, realSrc, "Client/WindowsNoEditor/HT/Content/Paks/x.pak", data)
			eng := reuseOpenEngine(t, realWork)

			in := ReuseInput{
				SourceRoot:   realSrc,
				TargetRoot:   realDst,
				DestWorkRoot: realWork,
				DestEngine:   eng,
				Targets:      []InstallTarget{tgt},
			}
			switch name {
			case "source-root-junction":
				link := filepath.Join(t.TempDir(), "src-junction")
				txnSourceJunction(t, link, realSrc)
				in.SourceRoot = link
			case "source-parent-junction":
				realPaks := filepath.Join(realSrc, "Client", "WindowsNoEditor", "HT", "Content", "Paks")
				linkDir := filepath.Join(realSrc, "Client", "WindowsNoEditor", "HT", "Content", "LinkedPaks")
				txnSourceJunction(t, linkDir, realPaks)
				in.Targets = []InstallTarget{{
					Path: "Client/WindowsNoEditor/HT/Content/LinkedPaks/x.pak",
					MD5:  tgt.MD5,
					Size: tgt.Size,
				}}
			case "source-file-hardlink":
				srcFile := filepath.Join(realSrc, filepath.FromSlash(tgt.Path))
				other := filepath.Join(t.TempDir(), "src-hardlink")
				if err := os.Link(srcFile, other); err != nil {
					t.Fatal(err)
				}
			case "dest-work-junction":
				link := filepath.Join(t.TempDir(), "work-junction")
				txnSourceJunction(t, link, realWork)
				in.DestWorkRoot = link
			case "target-root-junction":
				link := filepath.Join(t.TempDir(), "dst-junction")
				txnSourceJunction(t, link, realDst)
				in.TargetRoot = link
			}

			_, err := ReuseLocalFiles(ctx, in)
			if !errors.Is(err, ErrUnsafeTarget) {
				t.Fatalf("%s: expected ErrUnsafeTarget, got %v", name, err)
			}
			if _, berr := eng.BlobSource(ctx, gameres.Object{MD5: tgt.MD5, Size: tgt.Size}); berr == nil {
				t.Fatalf("%s: unsafe file entered cache", name)
			}
		})
	}
}

func TestReuseRejectsDirectoryOverlap(t *testing.T) {
	cases := []string{
		"same-source-and-dest-work",
		"dest-work-inside-source",
		"source-inside-dest-work",
		"same-source-and-target",
		"target-inside-source",
		"source-inside-target",
		"case-insensitive-overlap",
		"nonexistent-target-under-source",
	}
	for _, name := range cases {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			base := t.TempDir()
			srcRoot := filepath.Join(base, "cn")
			dstRoot := filepath.Join(base, "target")
			workRoot := filepath.Join(dstRoot, ".oddward")
			data := reuseMakeBytes(7, 1024)
			tgt := reusePutBytes(t, srcRoot, "Client/WindowsNoEditor/HT/Content/Paks/o.pak", data)

			switch name {
			case "same-source-and-dest-work":
				workRoot = srcRoot
			case "dest-work-inside-source":
				dstRoot = srcRoot
				workRoot = filepath.Join(srcRoot, ".oddward")
			case "source-inside-dest-work":
				srcRoot = filepath.Join(workRoot, "nested-cn")
				tgt = reusePutBytes(t, srcRoot, "Client/WindowsNoEditor/HT/Content/Paks/o.pak", data)
			case "same-source-and-target":
				dstRoot = srcRoot
			case "target-inside-source":
				dstRoot = filepath.Join(srcRoot, "sub-target")
			case "source-inside-target":
				srcRoot = filepath.Join(dstRoot, "sub-cn")
				tgt = reusePutBytes(t, srcRoot, "Client/WindowsNoEditor/HT/Content/Paks/o.pak", data)
			case "case-insensitive-overlap":
				dstRoot = strings.ToUpper(srcRoot)
			case "nonexistent-target-under-source":
				dstRoot = filepath.Join(srcRoot, "does-not-exist-yet")
			}

			eng := reuseOpenEngine(t, workRoot)
			_, err := ReuseLocalFiles(ctx, ReuseInput{
				SourceRoot:   srcRoot,
				TargetRoot:   dstRoot,
				DestWorkRoot: workRoot,
				DestEngine:   eng,
				Targets:      []InstallTarget{tgt},
			})
			if !errors.Is(err, ErrUnsafeTarget) {
				t.Fatalf("%s: expected ErrUnsafeTarget, got %v", name, err)
			}
		})
	}
}

func TestReuseTamperAndCancelDuringCopy(t *testing.T) {
	t.Run("cancel-before-start", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		srcRoot := filepath.Join(t.TempDir(), "cn")
		dstRoot := filepath.Join(t.TempDir(), "dst")
		workRoot := filepath.Join(dstRoot, ".oddward")
		eng := reuseOpenEngine(t, workRoot)
		tgt := reusePutBytes(t, srcRoot, "Client/WindowsNoEditor/HT/Content/Paks/c.pak", reuseMakeBytes(3, 4096))
		_, err := ReuseLocalFiles(ctx, ReuseInput{
			SourceRoot:   srcRoot,
			TargetRoot:   dstRoot,
			DestWorkRoot: workRoot,
			DestEngine:   eng,
			Targets:      []InstallTarget{tgt},
		})
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled, got %v", err)
		}
		reuseAssertNoTempParts(t, workRoot)
	})

	t.Run("cancel-mid-copy", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		srcRoot := filepath.Join(t.TempDir(), "cn")
		dstRoot := filepath.Join(t.TempDir(), "dst")
		workRoot := filepath.Join(dstRoot, ".oddward")
		eng := reuseOpenEngine(t, workRoot)
		data := reuseMakeBytes(5, (2<<20)+123)
		tgt := reusePutBytes(t, srcRoot, "Client/WindowsNoEditor/HT/Content/Paks/big.pak", data)
		beforeSrc := adoptSnapshot(t, srcRoot)

		oldHook := reuseReadHook
		reuseReadHook = func(path string, offset int64) {
			if path == tgt.Path && offset > 0 {
				cancel()
			}
		}
		defer func() { reuseReadHook = oldHook }()

		_, err := ReuseLocalFiles(ctx, ReuseInput{
			SourceRoot:   srcRoot,
			TargetRoot:   dstRoot,
			DestWorkRoot: workRoot,
			DestEngine:   eng,
			Targets:      []InstallTarget{tgt},
		})
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled, got %v", err)
		}
		if _, berr := eng.BlobSource(context.Background(), gameres.Object{MD5: tgt.MD5, Size: tgt.Size}); berr == nil {
			t.Fatal("partial canceled blob entered cache")
		}
		reuseAssertNoTempParts(t, workRoot)
		afterSrc := adoptSnapshot(t, srcRoot)
		if beforeSrc[filepath.Join(srcRoot, filepath.FromSlash(tgt.Path))] != afterSrc[filepath.Join(srcRoot, filepath.FromSlash(tgt.Path))] {
			t.Fatal("source modified during canceled copy")
		}
	})

	t.Run("tamper-during-copy", func(t *testing.T) {
		srcRoot := filepath.Join(t.TempDir(), "cn")
		dstRoot := filepath.Join(t.TempDir(), "dst")
		workRoot := filepath.Join(dstRoot, ".oddward")
		eng := reuseOpenEngine(t, workRoot)
		data := reuseMakeBytes(6, (2<<20)+123)
		tgt := reusePutBytes(t, srcRoot, "Client/WindowsNoEditor/HT/Content/Paks/big.pak", data)
		srcFull := filepath.Join(srcRoot, filepath.FromSlash(tgt.Path))

		mutated := false
		oldHook := reuseReadHook
		reuseReadHook = func(path string, offset int64) {
			if path == tgt.Path && offset > 0 && !mutated {
				mutated = true
				f, err := os.OpenFile(srcFull, os.O_RDWR, 0600)
				if err != nil {
					t.Errorf("mutate open: %v", err)
					return
				}
				if _, err := f.WriteAt([]byte{data[0] ^ 0xFF}, 0); err != nil {
					t.Errorf("mutate write: %v", err)
				}
				_ = f.Close()
			}
		}
		defer func() { reuseReadHook = oldHook }()

		_, err := ReuseLocalFiles(context.Background(), ReuseInput{
			SourceRoot:   srcRoot,
			TargetRoot:   dstRoot,
			DestWorkRoot: workRoot,
			DestEngine:   eng,
			Targets:      []InstallTarget{tgt},
		})
		if err == nil || !strings.Contains(err.Error(), "source changed during copy") {
			t.Fatalf("expected source changed during copy error, got %v", err)
		}
		if _, berr := eng.BlobSource(context.Background(), gameres.Object{MD5: tgt.MD5, Size: tgt.Size}); berr == nil {
			t.Fatal("tampered blob entered cache")
		}
		reuseAssertNoTempParts(t, workRoot)
	})
}

func TestReuseRejectsInvalidInputsAndUnsafeTargets(t *testing.T) {
	ctx := context.Background()
	srcRoot := filepath.Join(t.TempDir(), "cn")
	dstRoot := filepath.Join(t.TempDir(), "dst")
	workRoot := filepath.Join(dstRoot, ".oddward")
	eng := reuseOpenEngine(t, workRoot)
	valid := reusePutBytes(t, srcRoot, "Client/WindowsNoEditor/HT/Content/Paks/v.pak", reuseMakeBytes(1, 128))

	badInputs := []struct {
		name string
		in   ReuseInput
		want error
	}{
		{"nil-engine", ReuseInput{SourceRoot: srcRoot, DestWorkRoot: workRoot}, ErrInvalidState},
		{"empty-source", ReuseInput{DestWorkRoot: workRoot, DestEngine: eng}, ErrInvalidState},
		{"empty-work", ReuseInput{SourceRoot: srcRoot, DestEngine: eng}, ErrInvalidState},
		{"traversal", ReuseInput{SourceRoot: srcRoot, DestWorkRoot: workRoot, DestEngine: eng, Targets: []InstallTarget{{Path: "Client/WindowsNoEditor/../evil.pak", MD5: valid.MD5, Size: valid.Size}}}, ErrUnsafeTarget},
		{"outside-prefix", ReuseInput{SourceRoot: srcRoot, DestWorkRoot: workRoot, DestEngine: eng, Targets: []InstallTarget{{Path: "Other/v.pak", MD5: valid.MD5, Size: valid.Size}}}, ErrUnsafeTarget},
		{"uppercase-md5", ReuseInput{SourceRoot: srcRoot, DestWorkRoot: workRoot, DestEngine: eng, Targets: []InstallTarget{{Path: valid.Path, MD5: strings.ToUpper(valid.MD5), Size: valid.Size}}}, ErrUnsafeTarget},
		{"zero-size", ReuseInput{SourceRoot: srcRoot, DestWorkRoot: workRoot, DestEngine: eng, Targets: []InstallTarget{{Path: valid.Path, MD5: valid.MD5, Size: 0}}}, ErrUnsafeTarget},
		{"conflicting-duplicate", ReuseInput{SourceRoot: srcRoot, DestWorkRoot: workRoot, DestEngine: eng, Targets: []InstallTarget{valid, {Path: valid.Path, MD5: valid.MD5, Size: valid.Size + 1}}}, ErrInvalidState},
	}
	for _, tc := range badInputs {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ReuseLocalFiles(ctx, tc.in); !errors.Is(err, tc.want) {
				t.Fatalf("%s: got %v, want %v", tc.name, err, tc.want)
			}
		})
	}
}

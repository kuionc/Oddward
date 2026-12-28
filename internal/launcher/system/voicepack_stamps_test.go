// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package system

import (
	"bytes"
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/nerv-base/Oddward/internal/launcher/state"
	"github.com/nerv-base/Oddward/internal/voicepack"
)

func TestVoicePackStampCacheReusedAcrossRestartAndAfterCommit(t *testing.T) {
	f := newVoiceFixture(t, true)
	ctx := context.Background()

	// 首次 Load：无缓存，4 个中文文件全部执行完整 MD5 并写入 app_meta。
	b1 := f.newBackend()
	snap1, err := b1.Load(ctx, f.installRoot)
	if err != nil {
		t.Fatalf("first Load: %v", err)
	}
	if snap1.Items[0].Status != state.VoiceStatusActive {
		t.Fatalf("expected zh active, got %+v", snap1.Items[0])
	}
	if b1.stampMisses.Load() != 4 || b1.stampHits.Load() != 0 {
		t.Fatalf("first Load expected 4 misses / 0 hits, got misses=%d hits=%d", b1.stampMisses.Load(), b1.stampHits.Load())
	}

	// 新实例模拟重启：必须 100% 命中指纹缓存，零完整 MD5。
	b2 := f.newBackend()
	if _, err := b2.Load(ctx, f.installRoot); err != nil {
		t.Fatalf("second Load: %v", err)
	}
	if b2.stampHits.Load() != 4 || b2.stampMisses.Load() != 0 {
		t.Fatalf("second Load expected 4 hits / 0 misses, got hits=%d misses=%d", b2.stampHits.Load(), b2.stampMisses.Load())
	}

	// 下载并提交日语后，commitVoiceFiles 已刷新日语已校验指纹；随后新实例 Load 对中文+日语共 8 个文件均命中缓存。
	b3 := f.newBackend()
	snapDL, err := b3.Download(ctx, f.installRoot, "ja", true, nil)
	if err != nil {
		t.Fatalf("Download ja: %v", err)
	}
	if snapDL.CurrentCulture != "ja" || !snapDL.Items[1].Active {
		t.Fatalf("expected ja active, got %+v", snapDL)
	}
	b4 := f.newBackend()
	if _, err := b4.Load(ctx, f.installRoot); err != nil {
		t.Fatalf("Load after Download ja: %v", err)
	}
	if b4.stampHits.Load() != 8 || b4.stampMisses.Load() != 0 {
		t.Fatalf("Load after commit expected 8 hits / 0 misses, got hits=%d misses=%d", b4.stampHits.Load(), b4.stampMisses.Load())
	}
}

func TestVoicePackStampDetectsTamperReplaceHardlinkAndDelete(t *testing.T) {
	f := newVoiceFixture(t, true)
	ctx := context.Background()
	b := f.newBackend()
	if _, err := b.Load(ctx, f.installRoot); err != nil {
		t.Fatalf("initial Load: %v", err)
	}
	installKey := mustInstallKey(t, f.installRoot)

	zh0Rel := voicepack.ContentPrefix + f.langFiles[voicepack.LangZH][0]
	zh1Rel := voicepack.ContentPrefix + f.langFiles[voicepack.LangZH][1]
	zh2Rel := voicepack.ContentPrefix + f.langFiles[voicepack.LangZH][2]
	zh3Rel := voicepack.ContentPrefix + f.langFiles[voicepack.LangZH][3]
	zh0Full := filepath.Join(f.installRoot, filepath.FromSlash(zh0Rel))
	zh1Full := filepath.Join(f.installRoot, filepath.FromSlash(zh1Rel))
	zh2Full := filepath.Join(f.installRoot, filepath.FromSlash(zh2Rel))
	zh3Full := filepath.Join(f.installRoot, filepath.FromSlash(zh3Rel))

	// 1. 等长内容篡改并伪造原 mtime：首尾抽样必须抓到变化并回退完整 MD5。
	orig0 := f.payloads[zh0Rel]
	info0, err := os.Stat(zh0Full)
	if err != nil {
		t.Fatal(err)
	}
	tampered0 := bytes.Repeat([]byte("Z"), len(orig0))
	fp0, err := os.OpenFile(zh0Full, os.O_WRONLY, 0644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fp0.WriteAt(tampered0[:1], 0); err != nil {
		_ = fp0.Close()
		t.Fatal(err)
	}
	_ = fp0.Close()
	if err := os.Chtimes(zh0Full, info0.ModTime(), info0.ModTime()); err != nil {
		t.Fatal(err)
	}
	bTamper := f.newBackend()
	snap, err := bTamper.Load(ctx, f.installRoot)
	if err != nil {
		t.Fatal(err)
	}
	if snap.Items[0].CorruptFiles != 1 || snap.Items[0].Status != state.VoiceStatusNeedsUpdate {
		t.Fatalf("expected zh0 corruption detected despite forged mtime, got %+v", snap.Items[0])
	}
	if bTamper.stampMisses.Load() != 1 || bTamper.stampHits.Load() != 3 {
		t.Fatalf("expected 1 miss (tampered) and 3 hits, got misses=%d hits=%d", bTamper.stampMisses.Load(), bTamper.stampHits.Load())
	}

	// 2. 用同大小不同 FileID 文件原子替换并伪造 mtime：FileID 不符必须触发未命中。
	info1, err := os.Stat(zh1Full)
	if err != nil {
		t.Fatal(err)
	}
	replacement := filepath.Join(filepath.Dir(zh1Full), "tmp-replace-zh1")
	tampered1 := bytes.Repeat([]byte("Y"), len(f.payloads[zh1Rel]))
	if err := os.WriteFile(replacement, tampered1, 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(replacement, info1.ModTime(), info1.ModTime()); err != nil {
		t.Fatal(err)
	}
	if err := atomicReplaceFile(replacement, zh1Full); err != nil {
		t.Fatal(err)
	}
	bReplace := f.newBackend()
	snap, err = bReplace.Load(ctx, f.installRoot)
	if err != nil {
		t.Fatal(err)
	}
	if snap.Items[0].CorruptFiles != 2 {
		t.Fatalf("expected 2 corrupt files after FileID replacement, got %+v", snap.Items[0])
	}
	if bReplace.stampMisses.Load() != 1 || bReplace.stampHits.Load() != 3 {
		t.Fatalf("expected 1 miss (replaced FileID) and 3 hits, got misses=%d hits=%d", bReplace.stampMisses.Load(), bReplace.stampHits.Load())
	}

	// 3. 添加硬链接（NumberOfLinks > 1）：必须绕过缓存回退完整 MD5 并清除旧指纹。
	hardlink := filepath.Join(t.TempDir(), "hardlink-zh2")
	if err := os.Link(zh2Full, hardlink); err != nil {
		// 若临时目录跨卷导致无法创建硬链接，改用同目录。
		hardlink = filepath.Join(filepath.Dir(zh2Full), "hardlink-zh2.tmp")
		if err2 := os.Link(zh2Full, hardlink); err2 != nil {
			t.Fatalf("create hardlink: %v / %v", err, err2)
		}
	}
	bHardlink := f.newBackend()
	if _, err := bHardlink.Load(ctx, f.installRoot); err != nil {
		t.Fatal(err)
	}
	if bHardlink.stampMisses.Load() != 1 || bHardlink.stampHits.Load() != 3 {
		t.Fatalf("expected hardlinked file to bypass stamp cache, got misses=%d hits=%d", bHardlink.stampMisses.Load(), bHardlink.stampHits.Load())
	}
	if _, exists := bHardlink.loadVoiceStamps(ctx, installKey)[strings.ToUpper(zh2Rel)]; exists {
		t.Fatal("hardlinked file stamp should have been evicted")
	}
	_ = os.Remove(hardlink)

	// 4. 删除 zh3：对应旧指纹必须被清理。
	if err := os.Remove(zh3Full); err != nil {
		t.Fatal(err)
	}
	bDel := f.newBackend()
	snap, err = bDel.Load(ctx, f.installRoot)
	if err != nil {
		t.Fatal(err)
	}
	if snap.Items[0].MissingFiles != 1 {
		t.Fatalf("expected 1 missing file after delete, got %+v", snap.Items[0])
	}
	if _, exists := bDel.loadVoiceStamps(ctx, installKey)[strings.ToUpper(zh3Rel)]; exists {
		t.Fatal("deleted file stamp should have been pruned")
	}
}

func TestVoicePackStampNotPersistedWhileRecoveryPending(t *testing.T) {
	f := newVoiceFixture(t, true)
	b := f.newBackend()
	ctx := context.Background()
	installKey := mustInstallKey(t, f.installRoot)
	targetRel := voicepack.ContentPrefix + f.langFiles[voicepack.LangEN][0]
	bakDir := filepath.Join(downloadWork(f.installRoot), "voicepack-backups", "vp-stamp-lock")
	_ = os.MkdirAll(bakDir, 0700)
	_ = os.WriteFile(filepath.Join(bakDir, "0000.bak"), []byte("orig"), 0600)
	if err := b.saveVoiceTxn(ctx, voiceTxnRecord{
		TxnID:      "vp-stamp-lock",
		InstallKey: installKey,
		Kind:       "commit",
		Language:   "en",
		Phase:      voiceTxnApplying,
		BackupDir:  bakDir,
		Entries:    []voiceTxnEntry{{Path: targetRel, Existed: true, BackupName: "0000.bak", PrevMD5: md5Hex([]byte("orig")), PrevSize: 4, Applied: true}},
	}); err != nil {
		t.Fatal(err)
	}

	locked := make(chan struct{})
	release := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		lock, err := acquireDownloadMutation(f.installRoot)
		if err != nil {
			done <- err
			close(locked)
			return
		}
		close(locked)
		<-release
		done <- lock.Close()
	}()
	<-locked

	snap, err := b.Load(ctx, f.installRoot)
	close(release)
	<-done
	if err != nil || snap.RecoveryError == "" {
		t.Fatalf("expected RecoveryError, snap=%+v err=%v", snap, err)
	}
	if b.stampHits.Load() != 0 || b.stampMisses.Load() != 0 {
		t.Error("等待恢复时仍在扫描语音文件")
	}
	for _, item := range snap.Items {
		if item.Status != state.VoiceStatusUnavailable {
			t.Fatalf("等待恢复时语音包应不可用：%+v", item)
		}
	}
	var count int
	if err := f.db.QueryRow(ctx, `SELECT COUNT(*) FROM app_meta WHERE key = ?`, voiceStampMetaKey(installKey)).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("stamps must not be persisted while recovery lock is busy, found %d rows", count)
	}
}

func TestVoicePackStampCorruptMetaFallsBackAndHeals(t *testing.T) {
	f := newVoiceFixture(t, true)
	ctx := context.Background()
	installKey := mustInstallKey(t, f.installRoot)
	if err := f.db.Tx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO app_meta(key, value) VALUES(?, ?)`, voiceStampMetaKey(installKey), `{not-valid-json`)
		return err
	}); err != nil {
		t.Fatal(err)
	}

	b1 := f.newBackend()
	if _, err := b1.Load(ctx, f.installRoot); err != nil {
		t.Fatalf("Load with corrupt stamp meta: %v", err)
	}
	if b1.stampMisses.Load() != 4 || b1.stampHits.Load() != 0 {
		t.Fatalf("expected full MD5 fallback, got misses=%d hits=%d", b1.stampMisses.Load(), b1.stampHits.Load())
	}
	// 下一次 Load 应命中已修复的有效指纹。
	b2 := f.newBackend()
	if _, err := b2.Load(ctx, f.installRoot); err != nil {
		t.Fatalf("Load after heal: %v", err)
	}
	if b2.stampHits.Load() != 4 || b2.stampMisses.Load() != 0 {
		t.Fatalf("expected healed cache hits, got hits=%d misses=%d", b2.stampHits.Load(), b2.stampMisses.Load())
	}
}

func TestVoicePackStampTailFlipWithForgedMtimeDetected(t *testing.T) {
	f := newVoiceFixture(t, true)
	ctx := context.Background()
	// 写入 > 16 KiB 文件以覆盖首 4 KiB + 尾 4 KiB 分段抽样逻辑。
	zh0Rel := voicepack.ContentPrefix + f.langFiles[voicepack.LangZH][0]
	zh0Full := filepath.Join(f.installRoot, filepath.FromSlash(zh0Rel))
	large := bytes.Repeat([]byte("A"), 20<<10)
	if err := os.WriteFile(zh0Full, large, 0644); err != nil {
		t.Fatal(err)
	}
	b1 := f.newBackend()
	if _, err := b1.Load(ctx, f.installRoot); err != nil {
		t.Fatal(err)
	}
	b2 := f.newBackend()
	if _, err := b2.Load(ctx, f.installRoot); err != nil {
		t.Fatal(err)
	}
	if b2.stampHits.Load() != 4 || b2.stampMisses.Load() != 0 {
		t.Fatalf("expected 4 hits before tail flip, got hits=%d misses=%d", b2.stampHits.Load(), b2.stampMisses.Load())
	}

	// 只改末尾 1 字节并伪造原 mtime，必须未命中并重新哈希。
	info, err := os.Stat(zh0Full)
	if err != nil {
		t.Fatal(err)
	}
	fp, err := os.OpenFile(zh0Full, os.O_WRONLY, 0644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fp.WriteAt([]byte("B"), int64(len(large)-1)); err != nil {
		_ = fp.Close()
		t.Fatal(err)
	}
	_ = fp.Close()
	if err := os.Chtimes(zh0Full, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	b3 := f.newBackend()
	if _, err := b3.Load(ctx, f.installRoot); err != nil {
		t.Fatal(err)
	}
	if b3.stampMisses.Load() != 1 || b3.stampHits.Load() != 3 {
		t.Fatalf("expected tail flip to miss cache, got misses=%d hits=%d", b3.stampMisses.Load(), b3.stampHits.Load())
	}
}

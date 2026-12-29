// SPDX-License-Identifier: GPL-3.0-or-later

package system

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nerv-base/Oddward/internal/voicepack"
)

func copyVoiceTree(t *testing.T, src, dst string) {
	t.Helper()
	err := filepath.WalkDir(src, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0755)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, info.Mode().Perm())
	})
	if err != nil {
		t.Fatal(err)
	}
}

func prepareVoiceQualityClone(t *testing.T, f *voiceFixture, keepFlat bool) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(f.installRoot, "fhd"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(f.installRoot, "hd"), 0755); err != nil {
		t.Fatal(err)
	}
	if !keepFlat {
		if err := os.Rename(filepath.Join(f.installRoot, "Client"), filepath.Join(f.installRoot, "fhd", "Client")); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(f.installRoot, "NTELauncher", "UserData", "Patcher", "fhd"), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(filepath.Join(f.installRoot, "NTELauncher", "UserData", "Patcher", "PatcherSDK"), filepath.Join(f.installRoot, "NTELauncher", "UserData", "Patcher", "fhd", "PatcherSDK")); err != nil {
			t.Fatal(err)
		}
		copyVoiceTree(t, filepath.Join(f.installRoot, "fhd", "Client"), filepath.Join(f.installRoot, "hd", "Client"))
		if err := os.MkdirAll(filepath.Join(f.installRoot, "NTELauncher", "UserData", "Patcher", "hd"), 0755); err != nil {
			t.Fatal(err)
		}
		copyVoiceTree(t, filepath.Join(f.installRoot, "NTELauncher", "UserData", "Patcher", "fhd", "PatcherSDK"), filepath.Join(f.installRoot, "NTELauncher", "UserData", "Patcher", "hd", "PatcherSDK"))
	} else {
		copyVoiceTree(t, filepath.Join(f.installRoot, "Client"), filepath.Join(f.installRoot, "hd", "Client"))
		flatSDK := filepath.Join(f.installRoot, "NTELauncher", "UserData", "Patcher", "PatcherSDK")
		if err := os.MkdirAll(filepath.Join(f.installRoot, "NTELauncher", "UserData", "Patcher", "hd"), 0755); err != nil {
			t.Fatal(err)
		}
		copyVoiceTree(t, flatSDK, filepath.Join(f.installRoot, "NTELauncher", "UserData", "Patcher", "hd", "PatcherSDK"))
	}
	hdSDK := filepath.Join(f.installRoot, "NTELauncher", "UserData", "Patcher", "hd", "PatcherSDK")
	cfgPath := filepath.Join(hdSDK, "config.xml")
	cfg, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	cfg = bytes.ReplaceAll(cfg, []byte("PC_160_FHD"), []byte("PC_160_HD"))
	if err := os.WriteFile(cfgPath, cfg, 0644); err != nil {
		t.Fatal(err)
	}
	patchPath := filepath.Join(f.installRoot, "hd", "Client", "WindowsNoEditor", "PatcherConfig", "Patch_Windows.json")
	if err := os.WriteFile(patchPath, []byte(`{"appId":"1289","branchName":"PC_160_HD"}`), 0644); err != nil {
		t.Fatal(err)
	}
}

func setVoiceTopConfig(t *testing.T, f *voiceFixture, branch string) {
	t.Helper()
	topCfgDir := filepath.Join(f.installRoot, "NTELauncher", "ResFilesM", "1289", "PatcherConfig")
	if err := os.MkdirAll(topCfgDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(topCfgDir, "PatcherConfig.json"), []byte(`{"appId":"1289","branchName":"`+branch+`","updateBranchName":"publish_Updata"}`), 0644); err != nil {
		t.Fatal(err)
	}
}

func TestVoicepackRecoveryUsesRecordedLayoutAcrossQualitySwitch(t *testing.T) {
	f := newVoiceFixture(t, true)
	prepareVoiceQualityClone(t, f, false)
	b := f.newBackend()
	b.afterReplaceCrash = 2
	ctx := context.Background()
	jaFiles := f.langFiles[voicepack.LangJA]
	if len(jaFiles) < 3 {
		t.Fatalf("unexpected synthetic language files: %v", jaFiles)
	}
	fhdFirstRel := "fhd/Client/WindowsNoEditor/HT/Content/" + jaFiles[0]
	fhdSecondRel := "fhd/Client/WindowsNoEditor/HT/Content/" + jaFiles[1]
	hdFirstRel := "hd/Client/WindowsNoEditor/HT/Content/" + jaFiles[0]
	hdSecondRel := "hd/Client/WindowsNoEditor/HT/Content/" + jaFiles[1]
	oldFirst := []byte("old-fhd-ja-file")
	if err := os.WriteFile(filepath.Join(f.installRoot, filepath.FromSlash(fhdFirstRel)), oldFirst, 0644); err != nil {
		t.Fatal(err)
	}
	// HD already has a same-name file with the exact target bytes of the new FHD
	// file; wrong-layout rollback would delete or overwrite it.
	hdFirstOld := []byte("hd-should-stay")
	hdSecondTarget := f.payloads[voicepack.ContentPrefix+jaFiles[1]]
	for rel, data := range map[string][]byte{hdFirstRel: hdFirstOld, hdSecondRel: hdSecondTarget} {
		p := filepath.Join(f.installRoot, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, data, 0644); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := b.Download(ctx, f.installRoot, "ja", false, nil); err == nil || !strings.Contains(err.Error(), "模拟替换后状态保存前崩溃") {
		t.Fatalf("expected simulated crash, got %v", err)
	}
	key := mustInstallKey(t, f.installRoot)
	pending, err := b.listUnfinishedVoiceTxns(ctx, key)
	if err != nil || len(pending) != 1 || pending[0].Layout != "fhd" || pending[0].Phase != voiceTxnApplying {
		t.Fatalf("pending txn = %+v %v", pending, err)
	}
	if got, err := os.ReadFile(filepath.Join(f.installRoot, filepath.FromSlash(fhdFirstRel))); err != nil || bytes.Equal(got, oldFirst) {
		t.Fatalf("first FHD file was not replaced before crash: %q %v", got, err)
	}
	if got, err := os.ReadFile(filepath.Join(f.installRoot, filepath.FromSlash(fhdSecondRel))); err != nil || !bytes.Equal(got, hdSecondTarget) {
		t.Fatalf("second FHD file missing before recovery: %q %v", got, err)
	}

	// Switch the active quality metadata to HD before recovery runs.
	setVoiceTopConfig(t, f, "PC_160_HD")
	if _, err := b.Load(ctx, f.installRoot); err != nil {
		t.Fatalf("Load recovery after quality switch: %v", err)
	}
	if got, err := os.ReadFile(filepath.Join(f.installRoot, filepath.FromSlash(fhdFirstRel))); err != nil || !bytes.Equal(got, oldFirst) {
		t.Fatalf("FHD existing file not restored: %q %q %v", got, oldFirst, err)
	}
	if _, err := os.Stat(filepath.Join(f.installRoot, filepath.FromSlash(fhdSecondRel))); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("FHD new file should be removed on rollback: %v", err)
	}
	if got, err := os.ReadFile(filepath.Join(f.installRoot, filepath.FromSlash(hdFirstRel))); err != nil || !bytes.Equal(got, hdFirstOld) {
		t.Fatalf("HD same-name existing file was altered: %q %v", got, err)
	}
	if got, err := os.ReadFile(filepath.Join(f.installRoot, filepath.FromSlash(hdSecondRel))); err != nil || !bytes.Equal(got, hdSecondTarget) {
		t.Fatalf("HD same-size/same-digest file was altered: %q %v", got, err)
	}
	if pending, err := b.listUnfinishedVoiceTxns(ctx, key); err != nil || len(pending) != 0 {
		t.Fatalf("transaction still pending after recovery: %+v %v", pending, err)
	}
}

func TestVoicepackRecoveryLegacyFlatTransactionStaysFlat(t *testing.T) {
	f := newVoiceFixture(t, true)
	prepareVoiceQualityClone(t, f, true)
	setVoiceTopConfig(t, f, "PC_160_HD")
	ctx := context.Background()
	b := f.newBackend()
	targetRel := voicepack.ContentPrefix + "TagPatchPaks/pakchunk103-Windows.pak"
	flatTarget := filepath.Join(f.installRoot, filepath.FromSlash(targetRel))
	oldData := []byte("flat-orig")
	newData := []byte("flat-partial-new")
	if err := os.WriteFile(flatTarget, newData, 0644); err != nil {
		t.Fatal(err)
	}
	hdTarget := filepath.Join(f.installRoot, "hd", filepath.FromSlash(targetRel))
	if err := os.WriteFile(hdTarget, append([]byte(nil), newData...), 0644); err != nil {
		t.Fatal(err)
	}
	backupDir := filepath.Join(downloadWork(f.installRoot), "voicepack-backups", "vp-legacy-flat")
	if err := os.MkdirAll(backupDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(backupDir, "0000.bak"), oldData, 0600); err != nil {
		t.Fatal(err)
	}
	key := mustInstallKey(t, f.installRoot)
	if err := b.saveVoiceTxn(ctx, voiceTxnRecord{
		TxnID: "vp-legacy-flat", InstallKey: key, Kind: "commit", Language: "en",
		Phase: voiceTxnApplying, BackupDir: backupDir,
		Entries: []voiceTxnEntry{{
			Path: targetRel, TargetMD5: md5Hex(newData), TargetSize: int64(len(newData)),
			Existed: true, BackupName: "0000.bak", PrevMD5: md5Hex(oldData), PrevSize: int64(len(oldData)), Applied: true,
		}},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Load(ctx, f.installRoot); err != nil {
		t.Fatalf("legacy flat Load recovery: %v", err)
	}
	if got, err := os.ReadFile(flatTarget); err != nil || !bytes.Equal(got, oldData) {
		t.Fatalf("flat target not restored: %q %v", got, err)
	}
	if got, err := os.ReadFile(hdTarget); err != nil || !bytes.Equal(got, newData) {
		t.Fatalf("HD target altered by legacy flat recovery: %q %v", got, err)
	}
	if pending, err := b.listUnfinishedVoiceTxns(ctx, key); err != nil || len(pending) != 0 {
		t.Fatalf("legacy transaction still pending: %+v %v", pending, err)
	}
}

func TestVoicepackRollbackRejectsInvalidLayout(t *testing.T) {
	f := newVoiceFixture(t, false)
	target := filepath.Join(f.installRoot, filepath.FromSlash(voicepack.ContentPrefix+"TagPatchPaks/pakchunk103-Windows.pak"))
	if err := os.WriteFile(target, []byte("keep"), 0644); err != nil {
		t.Fatal(err)
	}
	rec := voiceTxnRecord{
		Kind: "commit", Layout: "bad", Phase: voiceTxnApplying,
		Entries: []voiceTxnEntry{{
			Path:    voicepack.ContentPrefix + "TagPatchPaks/pakchunk103-Windows.pak",
			Applied: true, TargetMD5: md5Hex([]byte("keep")), TargetSize: 4,
		}},
	}
	if err := rollbackCommitTxn(f.installRoot, rec); !errors.Is(err, voicepack.ErrRecoveryRequired) {
		t.Fatalf("invalid layout rollback error = %v", err)
	}
	if got, err := os.ReadFile(target); err != nil || !bytes.Equal(got, []byte("keep")) {
		t.Fatalf("invalid layout recovery touched file: %q %v", got, err)
	}
}

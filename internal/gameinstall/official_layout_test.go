// SPDX-License-Identifier: GPL-3.0-or-later
package gameinstall

import (
	"context"
	"crypto/md5"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nerv-base/Oddward/internal/gameres"
	"github.com/nerv-base/Oddward/internal/voicepack"
)

func officialLayoutFixture(t *testing.T, layout, branch string) (string, []byte, []byte) {
	t.Helper()
	root := filepath.Join(t.TempDir(), "quality install")
	pe := make([]byte, 90)
	copy(pe, "MZ")
	binary.LittleEndian.PutUint32(pe[60:64], 64)
	copy(pe[64:68], "PE\x00\x00")
	binary.LittleEndian.PutUint16(pe[68:70], 0x8664)
	binary.LittleEndian.PutUint16(pe[84:86], 2)
	binary.LittleEndian.PutUint16(pe[86:88], 2)
	binary.LittleEndian.PutUint16(pe[88:90], 0x20b)
	content := layout + "/Client/WindowsNoEditor"
	adoptPut(t, root, content+"/HT/Binaries/Win64/HTGame.exe", pe)
	adoptPut(t, root, content+"/PatcherConfig/Patch_Windows.json", []byte(`{"appId":"1289","branchName":"`+branch+`"}`))
	adoptPut(t, root, content+"/HT/Content/Paks/a.pak", []byte("correct first"))
	adoptPut(t, root, content+"/HT/Content/Paks/b.pak", []byte("correct second"))
	manifest := []byte(fmt.Sprintf(`<ResList version="1.6.10" tag="baseTag"><Res filename="Client/WindowsNoEditor/HT/Content/Paks/a.pak" md5="%x" filesize="13"/><Res filename="Client/WindowsNoEditor/HT/Content/Paks/b.pak" md5="%x" filesize="14"/></ResList>`, md5.Sum([]byte("correct first")), md5.Sum([]byte("correct second"))))
	config := []byte(fmt.Sprintf(`<config><ResVersion>1.6.10</ResVersion><LocalBranch>%s</LocalBranch><Extra><listHash>%x</listHash></Extra></config>`, branch, md5.Sum(manifest)))
	sdk := "NTELauncher/UserData/Patcher/" + layout + "/PatcherSDK/"
	adoptPut(t, root, sdk+"ResList.xml", manifest)
	adoptPut(t, root, sdk+"config.xml", config)
	return root, manifest, config
}

func TestAdoptVerifyAndPlanOfficialLayout(t *testing.T) {
	for _, tc := range []struct{ layout, branch string }{{"fhd", "PC_160_FHD"}, {"hd", "PC_160_HD"}} {
		t.Run(tc.layout, func(t *testing.T) {
			ctx := context.Background()
			root, _, _ := officialLayoutFixture(t, tc.layout, tc.branch)
			s := adoptStore(t)
			adopted, err := s.AdoptQuick(ctx, root, nil)
			if err != nil || adopted.State != Adopted || len(adopted.Record.Targets) != 2 || adopted.Record.Branch != tc.branch {
				t.Fatalf("adopt = %+v %v", adopted, err)
			}
			wantPrefix := tc.layout + "/Client/WindowsNoEditor/"
			for _, target := range adopted.Record.Targets {
				if !strings.HasPrefix(target.Path, wantPrefix) {
					t.Fatalf("adopted target = %q, want prefix %q", target.Path, wantPrefix)
				}
			}
			verified, err := s.VerifyInstallation(ctx, root, nil)
			if err != nil || verified.Verified != 2 || len(verified.Mismatches) != 0 || verified.Record.VerifyCoverage != "full" {
				t.Fatalf("verify = %+v %v", verified, err)
			}
			adoptPut(t, root, wantPrefix+"HT/Content/Paks/a.pak", []byte("corrupt first"))
			bad, err := s.VerifyInstallation(ctx, root, nil)
			if err != nil || len(bad.Mismatches) != 1 || !strings.HasPrefix(bad.Mismatches[0].Path, wantPrefix) {
				t.Fatalf("corrupt verify = %+v %v", bad, err)
			}
			planned, err := s.PlanTargets(ctx, root)
			if err != nil || len(planned) != 1 || planned[0].Path != wantPrefix+"HT/Content/Paks/b.pak" {
				t.Fatalf("PlanTargets = %+v %v", planned, err)
			}
		})
	}
}

func TestSyncOfficialMetadataOfficialLayout(t *testing.T) {
	ctx := context.Background()
	root, _, _ := officialLayoutFixture(t, "fhd", "PC_160_FHD")
	manifest := []byte(fmt.Sprintf(`<ResList version="1.6.11" tag="baseTag"><Res filename="Client/WindowsNoEditor/HT/Content/Paks/a.pak" md5="%x" filesize="13"/><Res filename="Client/WindowsNoEditor/HT/Content/Paks/b.pak" md5="%x" filesize="14"/></ResList>`, md5.Sum([]byte("correct first")), md5.Sum([]byte("correct second"))))
	cfg := gameres.Config{ResVersion: "1.6.11", ListHash: fmt.Sprintf("%x", md5.Sum(manifest)), ResSize: 27, Tag: "baseTag", BaseTag: "baseTag"}
	if err := SyncOfficialMetadata(ctx, root, cfg, gameres.ResList{Version: "1.6.11", Tag: "baseTag", Files: []gameres.File{{Path: "Client/WindowsNoEditor/HT/Content/Paks/a.pak", MD5: fmt.Sprintf("%x", md5.Sum([]byte("correct first"))), Size: 13}, {Path: "Client/WindowsNoEditor/HT/Content/Paks/b.pak", MD5: fmt.Sprintf("%x", md5.Sum([]byte("correct second"))), Size: 14}}}, "PC_160_FHD", gameres.ManifestXML{ResList: manifest}, nil); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(root, "NTELauncher/UserData/Patcher/fhd/PatcherSDK/config.xml"))
	if err != nil || !strings.Contains(string(data), "<ResVersion>1.6.11</ResVersion>") {
		t.Fatalf("fhd SDK config not updated: %v %s", err, data)
	}
	if _, err := os.Stat(filepath.Join(root, "NTELauncher/UserData/Patcher/PatcherSDK/config.xml")); !os.IsNotExist(err) {
		t.Fatalf("legacy SDK metadata unexpectedly created: %v", err)
	}
}

func TestResourcePolicyReadsOfficialLayoutLocalLists(t *testing.T) {
	root, _, _ := officialLayoutFixture(t, "fhd", "PC_160_FHD")
	adoptPut(t, root, "fhd/Client/WindowsNoEditor/HT/Content/PatchPaks/notneed.data", []byte("Movies/FFMpeg/skip.mp4\n"))
	policy := ResourcePolicy(root)
	rule, ok := policy.RuleFor("MoviesTag")
	if !ok || !rule.Excludes("Client/WindowsNoEditor/HT/Content/Movies/FFMpeg_Mana/skip.usm") {
		t.Fatalf("fhd player delete list not applied: %+v", rule)
	}
	if rule.Excludes("Client/WindowsNoEditor/HT/Content/Movies/FFMpeg_Mana/keep.usm") {
		t.Fatal("unrelated movie excluded")
	}
}

func TestMeasureUsageOfficialLayout(t *testing.T) {
	root, _, _ := officialLayoutFixture(t, "fhd", "PC_160_FHD")
	s := adoptStore(t)
	adopted, err := s.AdoptQuick(context.Background(), root, nil)
	if err != nil {
		t.Fatal(err)
	}
	voiceFile := "fhd/Client/WindowsNoEditor/HT/Content/TagPatchPaks/pakchunk101-Windows.pak"
	adoptPut(t, root, voiceFile, []byte("voice-pak"))
	adoptPut(t, root, "fhd/Client/WindowsNoEditor/HT/Content/PatchPaks/resconfig.data", usageBuildResConfig(t, "TagPatchPaks/pakchunk101-Windows.pak"))
	_, _, err = MeasureUsage(context.Background(), root, &adopted.Record)
	if err != nil {
		t.Fatal(err)
	}
	// Ensure the voice catalog was found in the fhd resource tree.
	dir, err := os.OpenRoot(root)
	if err != nil {
		t.Fatal(err)
	}
	defer dir.Close()
	classifier, err := loadUsageClassifier(dir, &adopted.Record, "fhd")
	if err != nil {
		t.Fatal(err)
	}
	if !classifier.hasVoiceCatalog || !classifier.voice[strings.ToUpper(voicepack.ContentPrefix+"TagPatchPaks/pakchunk101-Windows.pak")] {
		t.Fatalf("voice catalog not loaded from fhd layout: %+v", classifier)
	}
	if got := classifier.classify(voiceFile); got != UsageVoice {
		t.Fatalf("voice classification = %d, want %d", got, UsageVoice)
	}
}

func TestSyncOfficialMetadataForLayoutRejectsMissingTargetPatcherConfig(t *testing.T) {
	ctx := context.Background()
	root, manifest, oldSDKConfig := officialLayoutFixture(t, "hd", "PC_160_HD")
	const topRel = "NTELauncher/ResFilesM/1289/PatcherConfig/PatcherConfig.json"
	adoptPut(t, root, topRel, []byte(`{"appId":"1289","branchName":"PC_160_FHD","updateBranchName":"old_Updata"}`))
	adoptPut(t, root, "NTELauncher/ResFilesM/1289/PatcherConfig/PatcherPath.json", []byte(`{}`))
	origTop, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(topRel)))
	if err != nil {
		t.Fatal(err)
	}
	cfg := gameres.Config{
		ResVersion: "1.6.11", UpdateBranch: "publish_Updata",
		ListHash: fmt.Sprintf("%x", md5.Sum(manifest)), Tag: "baseTag", BaseTag: "baseTag",
	}
	resList := gameres.ResList{
		Version: "1.6.11", Tag: "baseTag",
		Files: []gameres.File{
			{Path: "Client/WindowsNoEditor/HT/Content/Paks/a.pak", MD5: fmt.Sprintf("%x", md5.Sum([]byte("correct first"))), Size: 13},
			{Path: "Client/WindowsNoEditor/HT/Content/Paks/b.pak", MD5: fmt.Sprintf("%x", md5.Sum([]byte("correct second"))), Size: 14},
		},
	}
	if err := SyncOfficialMetadataForLayout(ctx, root, "hd", cfg, resList, "PC_160_HD", gameres.ManifestXML{}, nil); err == nil {
		t.Fatal("sync accepted missing HD PatcherConfig.json template")
	}
	afterTop, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(topRel)))
	if err != nil || string(afterTop) != string(origTop) {
		t.Fatalf("missing template mutated top PatcherConfig: %v %s", err, afterTop)
	}
	afterSDK, err := os.ReadFile(filepath.Join(root, "NTELauncher/UserData/Patcher/hd/PatcherSDK/config.xml"))
	if err != nil || string(afterSDK) != string(oldSDKConfig) {
		t.Fatalf("missing template mutated SDK config: %v %s", err, afterSDK)
	}
	adoptPut(t, root, "NTELauncher/ResFilesM/1289/PatcherConfig/hd/PatcherConfig.json", []byte(`{"appId":"1289","branchName":"PC_160_FHD","updateBranchName":"old_Updata"}`))
	if err := SyncOfficialMetadataForLayout(ctx, root, "hd", cfg, resList, "PC_160_HD", gameres.ManifestXML{}, nil); err != nil {
		t.Fatalf("sync with complete HD PatcherConfig: %v", err)
	}
}

func TestOfficialMetadataBackupRestoresModifiedAndRemovedFiles(t *testing.T) {
	root, manifest, oldSDKConfig := officialLayoutFixture(t, "fhd", "PC_160_FHD")
	const topRel = "NTELauncher/ResFilesM/1289/PatcherConfig/PatcherConfig.json"
	const templateRel = "NTELauncher/ResFilesM/1289/PatcherConfig/fhd/PatcherConfig.json"
	adoptPut(t, root, topRel, []byte(`{"appId":"1289","branchName":"PC_160_FHD","updateBranchName":"old_Updata"}`))
	adoptPut(t, root, templateRel, []byte(`{"appId":"1289","branchName":"PC_160_FHD","updateBranchName":"old_Updata"}`))
	origTop := append([]byte(nil), mustReadFile(t, root, topRel)...)
	origTemplate := append([]byte(nil), mustReadFile(t, root, templateRel)...)
	_, _ = manifest, oldSDKConfig
	backup, err := BackupOfficialMetadata(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(topRel)), []byte(`{"appId":"1289","branchName":"PC_160_HD"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(root, filepath.FromSlash(templateRel))); err != nil {
		t.Fatal(err)
	}
	extra := "NTELauncher/UserData/Patcher/fhd/PatcherSDK/tmp/ResList.xml"
	adoptPut(t, root, extra, []byte("new temporary file"))
	if err := backup.Restore(); err != nil {
		t.Fatal(err)
	}
	if got := mustReadFile(t, root, topRel); string(got) != string(origTop) {
		t.Fatalf("restored top config = %s, want %s", got, origTop)
	}
	if got := mustReadFile(t, root, templateRel); string(got) != string(origTemplate) {
		t.Fatalf("restored template = %s, want %s", got, origTemplate)
	}
	if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(extra))); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("new metadata file survived restore: %v", err)
	}
}

func mustReadFile(t *testing.T, root, rel string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

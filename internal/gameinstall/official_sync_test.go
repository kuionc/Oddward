// SPDX-License-Identifier: GPL-3.0-or-later
package gameinstall

import (
	"context"
	"crypto/md5"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nerv-base/Oddward/internal/gamelocate"
	"github.com/nerv-base/Oddward/internal/gameres"
)

func TestSyncOfficialMetadataNoOpWithoutOfficialDir(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	payload := []byte("game-file")
	adoptPut(t, root, "Client/WindowsNoEditor/HT/Content/Paks/a.pak", payload)
	digest := fmt.Sprintf("%x", md5.Sum(payload))
	cfg := gameres.Config{ResVersion: "1.5.13", ListHash: strings.Repeat("a", 32), CheckHash: "abc123"}
	manifest := gameres.ResList{
		Version: "1.5.13",
		Tag:     "baseTag",
		Files:   []gameres.File{{Path: "HT/Content/Paks/a.pak", MD5: digest, Size: int64(len(payload))}},
	}
	if err := SyncOfficialMetadata(ctx, root, cfg, manifest, "PC_150", gameres.ManifestXML{}, nil); err != nil {
		t.Fatalf("SyncOfficialMetadata without official dir: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "NTELauncher")); !os.IsNotExist(err) {
		t.Fatalf("SyncOfficialMetadata created NTELauncher on fresh install: %v", err)
	}
}

func TestSyncOfficialMetadataUpdatesConfigAndResListPreservingTags(t *testing.T) {
	ctx := context.Background()
	root, _ := adoptFixture(t)
	// Seed realistic official config.xml (with BaseVerson, speed, stale RemoteContent)
	// and encrypted PatcherXML0 ResList.xml (with BaseVersion tag group and Removed).
	oldCfg := `<?xml version="1.0" encoding="utf-8" ?>
<config>
    <LocalBranch>PC_150</LocalBranch>
    <ResVersion>1.5.6</ResVersion>
    <AppVersion>0.0</AppVersion>
    <UpdateResVersion>0.0</UpdateResVersion>
    <Tag>baseTag</Tag>
    <ResSize>27</ResSize>
    <ResCount>2</ResCount>
    <BaseVerson appVersion="0.0">
        <Res section="0.101" version="0.101.12" Tag="pakchunk101" ResSize="1989634531" ResCount="8" />
    </BaseVerson>
    <Extra>
        <diffHash>11111111111111111111111111111111</diffHash>
        <listHash>22222222222222222222222222222222</listHash>
        <BaseTag>
            <item name="baseTag" />
        </BaseTag>
        <speed>75</speed>
    </Extra>
    <Hash>oldhash</Hash>
    <RemoteContent>stale-base64</RemoteContent>
</config>
`
	oldResPlain := `<?xml version="1.0" encoding="utf-8" ?>
<ResList version="1.5.6" tag="baseTag">
    <BaseVersion version="0.101.12" tag="pakchunk101">
        <ResList>
            <Res filename="Client/WindowsNoEditor/HT/Content/TagPatchPaks/pakchunk101-Windows.sig" md5="aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa" timestamp="1776740239" filesize="55752" />
        </ResList>
    </BaseVersion>
    <Removed>
        <Item name="Client/WindowsNoEditor/HT/Old.pak" version="1.5.5" />
    </Removed>
    <Res filename="Client/WindowsNoEditor/HT/Content/Paks/a.pak" md5="bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb" timestamp="1776732768" filesize="13" />
</ResList>
`
	oldResSealed, err := gameres.SealContainer([]byte(oldResPlain))
	if err != nil {
		t.Fatal(err)
	}
	adoptPut(t, root, adoptOfficialDir+"config.xml", []byte(oldCfg))
	adoptPut(t, root, adoptOfficialDir+"ResList.xml", oldResSealed)

	// Place updated 1.5.13 files on disk (one top-level file with blocks, one package entry).
	newA := []byte("updated-first-payload-1513")
	newB := []byte("updated-entry-payload")
	adoptPut(t, root, "Client/WindowsNoEditor/HT/Content/Paks/a.pak", newA)
	adoptPut(t, root, "Client/WindowsNoEditor/HT/Binaries/Win64/helper.dll", newB)
	tsA := time.Unix(1795777328, 0).UTC()
	tsB := time.Unix(1795777400, 0).UTC()
	if err := os.Chtimes(filepath.Join(root, "Client/WindowsNoEditor/HT/Content/Paks/a.pak"), tsA, tsA); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(filepath.Join(root, "Client/WindowsNoEditor/HT/Binaries/Win64/helper.dll"), tsB, tsB); err != nil {
		t.Fatal(err)
	}

	md5A := fmt.Sprintf("%x", md5.Sum(newA))
	md5B := fmt.Sprintf("%x", md5.Sum(newB))
	blockMD5 := fmt.Sprintf("%x", md5.Sum(newA))
	manifest := gameres.ResList{
		Version: "1.5.13",
		Tag:     "baseTag",
		Files: []gameres.File{
			{
				Path:   "HT/Content/Paks/a.pak",
				MD5:    md5A,
				Size:   int64(len(newA)),
				Blocks: []gameres.Block{{Index: 0, Start: 0, Size: int64(len(newA)), MD5: blockMD5}},
			},
		},
		Packages: []gameres.Package{
			{
				Pak: gameres.Object{MD5: strings.Repeat("c", 32), Size: int64(len(newB))},
				Entries: []gameres.Entry{
					{Path: "HT/Binaries/Win64/helper.dll", Pak: gameres.Object{MD5: strings.Repeat("c", 32), Size: int64(len(newB))}, Offset: 0, Size: int64(len(newB)), MD5: md5B},
				},
			},
		},
	}
	cfg := gameres.Config{
		ResVersion: "1.5.13",
		Tag:        "baseTag",
		BaseTag:    "baseTag",
		ListHash:   strings.Repeat("d", 32),
		DiffHash:   strings.Repeat("e", 32),
		CheckHash:  "f9a1b2",
	}

	if err := SyncOfficialMetadata(ctx, root, cfg, manifest, "PC_150", gameres.ManifestXML{}, nil); err != nil {
		t.Fatalf("SyncOfficialMetadata failed: %v", err)
	}

	// Verify config.xml contents.
	gotCfgBytes, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(adoptOfficialDir+"config.xml")))
	if err != nil {
		t.Fatal(err)
	}
	gotCfgText := string(gotCfgBytes)
	gotCfg, err := gameres.ParseConfig(gotCfgBytes)
	if err != nil {
		t.Fatalf("synced config.xml failed ParseConfig: %v\n%s", err, gotCfgText)
	}
	wantSize := int64(len(newA) + len(newB))
	if gotCfg.ResVersion != "1.5.13" || gotCfg.LocalBranch != "PC_150" || gotCfg.ResSize != wantSize || gotCfg.ListHash != cfg.ListHash || gotCfg.DiffHash != cfg.DiffHash || gotCfg.CheckHash != "f9a1b2" {
		t.Fatalf("synced config mismatch: %+v", gotCfg)
	}
	if !strings.Contains(gotCfgText, `Tag="pakchunk101"`) || !strings.Contains(gotCfgText, "<speed>75</speed>") || !strings.Contains(gotCfgText, "<ResCount>2</ResCount>") {
		t.Fatalf("synced config dropped preserved fields:\n%s", gotCfgText)
	}
	if strings.Contains(gotCfgText, "RemoteContent") {
		t.Fatalf("synced config kept stale RemoteContent:\n%s", gotCfgText)
	}

	// Verify ResList.xml is PatcherXML0-sealed, preserves tags/removed, and writes real timestamps + blocks.
	gotResSealed, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(adoptOfficialDir+"ResList.xml")))
	if err != nil {
		t.Fatal(err)
	}
	gotResPlain, err := gameres.OpenContainer(gotResSealed)
	if err != nil {
		t.Fatalf("synced ResList.xml failed OpenContainer: %v", err)
	}
	gotResText := string(gotResPlain)
	gotRes, err := gameres.ParseResList(gotResPlain)
	if err != nil {
		t.Fatalf("synced ResList.xml failed ParseResList: %v\n%s", err, gotResText)
	}
	if gotRes.Version != "1.5.13" || len(gotRes.Files) != 2 || len(gotRes.Packages) != 0 || len(gotRes.Tags) != 1 || gotRes.Tags[0].Tag != "pakchunk101" {
		t.Fatalf("synced ResList structure mismatch: %+v", gotRes)
	}
	if !strings.Contains(gotResText, `timestamp="1795777328"`) || !strings.Contains(gotResText, `timestamp="1795777400"`) || !strings.Contains(gotResText, `blockSize="1"`) || !strings.Contains(gotResText, `<Removed>`) {
		t.Fatalf("synced ResList missing timestamps, blocks, or Removed:\n%s", gotResText)
	}

	// Oddward's own ReadOfficialVersion and AdoptQuick must cleanly accept the synced directory.
	ver, err := ReadOfficialVersion(gamelocate.Installation{Root: root, Branch: "PC_150"})
	if err != nil || ver != "1.5.13" {
		t.Fatalf("ReadOfficialVersion = %q, %v; want 1.5.13", ver, err)
	}
	store := adoptStore(t)
	adopted, err := store.AdoptQuick(ctx, root, nil)
	if err != nil || adopted.State != Adopted || adopted.Record.Version != "1.5.13" || len(adopted.Mismatches) != 0 {
		t.Fatalf("AdoptQuick on synced official metadata = %+v %v", adopted, err)
	}
}

func TestSyncOfficialMetadataAbortsWithoutMutationIfDiskFileMissing(t *testing.T) {
	ctx := context.Background()
	root, _ := adoptFixture(t)
	origCfg, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(adoptOfficialDir+"config.xml")))
	if err != nil {
		t.Fatal(err)
	}
	cfg := gameres.Config{ResVersion: "1.5.13", ListHash: strings.Repeat("d", 32)}
	manifest := gameres.ResList{
		Version: "1.5.13",
		Tag:     "baseTag",
		Files:   []gameres.File{{Path: "HT/Content/Paks/does-not-exist.pak", MD5: strings.Repeat("1", 32), Size: 10}},
	}
	if err := SyncOfficialMetadata(ctx, root, cfg, manifest, "PC_150", gameres.ManifestXML{}, nil); err == nil {
		t.Fatal("expected error when manifest target is missing on disk")
	}
	afterCfg, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(adoptOfficialDir+"config.xml")))
	if err != nil {
		t.Fatal(err)
	}
	if string(afterCfg) != string(origCfg) {
		t.Fatal("official config.xml mutated despite missing target file")
	}
}

func TestSyncOfficialMetadataWritesEncryptFlagsAndTmpCache(t *testing.T) {
	ctx := context.Background()
	root, _ := adoptFixture(t)
	payload := []byte("synced-payload-166")
	adoptPut(t, root, "Client/WindowsNoEditor/HT/Content/Paks/a.pak", payload)
	digest := fmt.Sprintf("%x", md5.Sum(payload))

	rawResList := []byte(fmt.Sprintf(`<?xml version="1.0" encoding="utf-8" ?><ResList version="1.6.6" tag="baseTag"><Res filename="HT/Content/Paks/a.pak" md5="%s" filesize="%d" /></ResList>`, digest, len(payload)))
	rawLastDiff := []byte(`<?xml version="1.0" encoding="utf-8" ?><PatchList version="1.6.6" />`)
	listHash := fmt.Sprintf("%x", md5.Sum(rawResList))
	diffHash := fmt.Sprintf("%x", md5.Sum(rawLastDiff))

	cfg := gameres.Config{
		ResVersion: "1.6.6",
		Tag:        "baseTag",
		BaseTag:    "baseTag",
		ListHash:   listHash,
		DiffHash:   diffHash,
		CheckHash:  "27642b",
		Compressed: true,
		Encrypt:    true,
	}
	manifest := gameres.ResList{
		Version: "1.6.6",
		Tag:     "baseTag",
		Files:   []gameres.File{{Path: "HT/Content/Paks/a.pak", MD5: digest, Size: int64(len(payload))}},
	}
	rawXML := gameres.ManifestXML{ResList: rawResList, LastDiff: rawLastDiff}

	if err := SyncOfficialMetadata(ctx, root, cfg, manifest, "PC_160_FHD", rawXML, nil); err != nil {
		t.Fatalf("SyncOfficialMetadata failed: %v", err)
	}

	gotCfgBytes, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(adoptOfficialDir+"config.xml")))
	if err != nil {
		t.Fatal(err)
	}
	gotCfg, err := gameres.ParseConfig(gotCfgBytes)
	if err != nil {
		t.Fatalf("ParseConfig failed: %v\n%s", err, gotCfgBytes)
	}
	if !gotCfg.Compressed || !gotCfg.Encrypt {
		t.Fatalf("synced config.xml missing Compressed/Encrypt flags:\n%s", gotCfgBytes)
	}

	// Both PatcherSDK/tmp/ResList.xml and tmp/lastdiff.xml must be PatcherXML0 containers
	// whose decoded plaintext matches the delivery XML and listHash/diffHash.
	for name, want := range map[string][]byte{
		"ResList.xml":  rawResList,
		"lastdiff.xml": rawLastDiff,
	} {
		sealed, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(adoptOfficialDir+"tmp/"+name)))
		if err != nil {
			t.Fatalf("missing tmp/%s: %v", name, err)
		}
		plain, err := gameres.OpenContainer(sealed)
		if err != nil {
			t.Fatalf("tmp/%s is not valid PatcherXML0: %v", name, err)
		}
		if string(plain) != string(want) {
			t.Fatalf("tmp/%s plaintext mismatch:\ngot:  %s\nwant: %s", name, plain, want)
		}
	}
}

func TestSyncOfficialMetadataCrossBranchDropsStaleTagsAndUpdatesPatcherConfig(t *testing.T) {
	ctx := context.Background()
	root, _ := adoptFixture(t)
	oldCfg := `<?xml version="1.0" encoding="utf-8" ?>
<config>
    <LocalBranch>PC_150</LocalBranch>
    <ResVersion>1.5.14</ResVersion>
    <AppVersion>0.0</AppVersion>
    <UpdateResVersion>0.0</UpdateResVersion>
    <Tag>baseTag</Tag>
    <ResSize>10</ResSize>
    <ResCount>1</ResCount>
    <BaseVerson appVersion="0.0">
        <Res section="0.101" version="0.101.13" Tag="pakchunk101" ResSize="100" ResCount="1" />
        <Res section="0.102" version="0.102.65" Tag="pakchunk102" ResSize="200" ResCount="1" />
    </BaseVerson>
    <Extra>
        <diffHash>11111111111111111111111111111111</diffHash>
        <listHash>22222222222222222222222222222222</listHash>
        <BaseTag><item name="baseTag" /></BaseTag>
        <speed>60</speed>
    </Extra>
</config>
`
	oldResPlain := `<?xml version="1.0" encoding="utf-8" ?>
<ResList version="1.5.14" tag="baseTag">
    <BaseVersion version="0.101.13" tag="pakchunk101">
        <ResList><Res filename="Client/WindowsNoEditor/HT/Content/TagPatchPaks/pakchunk101-Windows.sig" md5="aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa" timestamp="1" filesize="1" /></ResList>
    </BaseVersion>
    <Removed><Item name="Client/WindowsNoEditor/HT/Old.pak" version="1.5.13" /></Removed>
    <Res filename="Client/WindowsNoEditor/HT/Content/Paks/a.pak" md5="bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb" timestamp="1" filesize="10" />
</ResList>
`
	oldResSealed, err := gameres.SealContainer([]byte(oldResPlain))
	if err != nil {
		t.Fatal(err)
	}
	adoptPut(t, root, adoptOfficialDir+"config.xml", []byte(oldCfg))
	adoptPut(t, root, adoptOfficialDir+"ResList.xml", oldResSealed)
	adoptPut(t, root, "NTELauncher/ResFilesM/1289/PatcherConfig/PatcherConfig.json", []byte(
		`{"appVersion":"0.0","minVersion":"0.0","gameResUrl":["https://cdn.example.invalid/clientRes"],"gameGetServerListUrl":["https://cdn.example.invalid/list.json"],"branchName":"PC_150","updateBranchName":"old_Updata","appId":"1289","gameUpdateAssetUrl":["https://cdn.example.invalid/clientRes"]}`,
	))

	payload := []byte("pc160-payload")
	adoptPut(t, root, "Client/WindowsNoEditor/HT/Content/Paks/a.pak", payload)
	digest := fmt.Sprintf("%x", md5.Sum(payload))
	rawResList := []byte(fmt.Sprintf(`<?xml version="1.0" encoding="utf-8" ?><ResList version="1.6.6" tag="baseTag"><Res filename="HT/Content/Paks/a.pak" md5="%s" filesize="%d" /></ResList>`, digest, len(payload)))
	rawLastDiff := []byte(`<?xml version="1.0" encoding="utf-8" ?><PatchList version="1.6.6" />`)

	cfg := gameres.Config{
		ResVersion:   "1.6.6",
		UpdateBranch: "publish_Updata",
		Tag:          "baseTag",
		BaseTag:      "baseTag",
		ListHash:     fmt.Sprintf("%x", md5.Sum(rawResList)),
		DiffHash:     fmt.Sprintf("%x", md5.Sum(rawLastDiff)),
		CheckHash:    "27642b",
		Compressed:   true,
		Encrypt:      true,
		BaseVersionTags: []gameres.ConfigTagVersion{
			{Section: "1.6", Version: "1.6.6", Tag: "baseTag"},
			{Section: "0.101", Version: "0.101.5", Tag: "ManageResTag"},
			{Section: "0.102", Version: "0.102.5", Tag: "MoviesTag"},
		},
	}
	manifest := gameres.ResList{
		Version: "1.6.6",
		Tag:     "baseTag",
		Files:   []gameres.File{{Path: "HT/Content/Paks/a.pak", MD5: digest, Size: int64(len(payload))}},
	}

	if err := SyncOfficialMetadata(ctx, root, cfg, manifest, "PC_160_FHD", gameres.ManifestXML{ResList: rawResList, LastDiff: rawLastDiff}, nil); err != nil {
		t.Fatalf("SyncOfficialMetadata cross-branch failed: %v", err)
	}

	// config.xml must drop PC_150's BaseVerson tags (which caused remote<local errors)
	// while keeping speed and setting LocalBranch + Compressed/Encrypt.
	gotCfgBytes, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(adoptOfficialDir+"config.xml")))
	if err != nil {
		t.Fatal(err)
	}
	gotCfgText := string(gotCfgBytes)
	if strings.Contains(gotCfgText, "BaseVerson") || strings.Contains(gotCfgText, "pakchunk101") || strings.Contains(gotCfgText, "pakchunk102") {
		t.Fatalf("cross-branch config.xml retained stale BaseVerson:\n%s", gotCfgText)
	}
	if !strings.Contains(gotCfgText, "<LocalBranch>PC_160_FHD</LocalBranch>") || !strings.Contains(gotCfgText, "<speed>60</speed>") || !strings.Contains(gotCfgText, "<Compressed>1</Compressed>") || !strings.Contains(gotCfgText, "<Encrypt>1</Encrypt>") {
		t.Fatalf("cross-branch config.xml missing required fields:\n%s", gotCfgText)
	}

	// ResList.xml must also drop old-branch BaseVersion and Removed.
	gotResSealed, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(adoptOfficialDir+"ResList.xml")))
	if err != nil {
		t.Fatal(err)
	}
	gotResPlain, err := gameres.OpenContainer(gotResSealed)
	if err != nil {
		t.Fatal(err)
	}
	gotResText := string(gotResPlain)
	if strings.Contains(gotResText, "BaseVersion") || strings.Contains(gotResText, "pakchunk101") || strings.Contains(gotResText, "<Removed>") {
		t.Fatalf("cross-branch ResList.xml retained stale tags/removed:\n%s", gotResText)
	}

	// Coexisting official NTELauncher PatcherConfig.json must switch branchName and
	// updateBranchName while preserving server-list and appId fields.
	gotPatcherCfgBytes, err := os.ReadFile(filepath.Join(root, "NTELauncher/ResFilesM/1289/PatcherConfig/PatcherConfig.json"))
	if err != nil {
		t.Fatal(err)
	}
	var gotPatcherCfg map[string]any
	if err := json.Unmarshal(gotPatcherCfgBytes, &gotPatcherCfg); err != nil {
		t.Fatalf("unmarshal PatcherConfig.json: %v", err)
	}
	if gotPatcherCfg["branchName"] != "PC_160_FHD" || gotPatcherCfg["updateBranchName"] != "publish_Updata" || gotPatcherCfg["appId"] != "1289" {
		t.Fatalf("PatcherConfig.json mismatch: %#v", gotPatcherCfg)
	}
	urls, ok := gotPatcherCfg["gameGetServerListUrl"].([]any)
	if !ok || len(urls) != 1 || urls[0] != "https://cdn.example.invalid/list.json" {
		t.Fatalf("PatcherConfig.json lost gameGetServerListUrl: %#v", gotPatcherCfg)
	}
}

func TestSyncOfficialMetadataPrunesIncompatibleTagsEvenWhenLocalBranchMatches(t *testing.T) {
	ctx := context.Background()
	root, _ := adoptFixture(t)
	// Simulates an install that was already migrated to PC_160_FHD by an older Oddward
	// build that carried over PC_150's pakchunk101/pakchunk102 BaseVerson tags.
	staleCfg := `<?xml version="1.0" encoding="utf-8" ?>
<config>
    <LocalBranch>PC_160_FHD</LocalBranch>
    <ResVersion>1.6.6</ResVersion>
    <AppVersion>0.0</AppVersion>
    <UpdateResVersion>0.0</UpdateResVersion>
    <Tag>baseTag</Tag>
    <ResSize>10</ResSize>
    <ResCount>1</ResCount>
    <BaseVerson appVersion="0.0">
        <Res section="0.101" version="0.101.13" Tag="pakchunk101" ResSize="100" ResCount="1" />
        <Res section="0.102" version="0.102.5" Tag="MoviesTag" ResSize="200" ResCount="1" />
    </BaseVerson>
    <Extra>
        <listHash>22222222222222222222222222222222</listHash>
        <BaseTag><item name="baseTag" /></BaseTag>
        <speed>50</speed>
    </Extra>
</config>
`
	staleResPlain := `<?xml version="1.0" encoding="utf-8" ?>
<ResList version="1.6.6" tag="baseTag">
    <BaseVersion version="0.101.13" tag="pakchunk101">
        <ResList><Res filename="Client/WindowsNoEditor/HT/Content/TagPatchPaks/pakchunk101-Windows.sig" md5="aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa" timestamp="1" filesize="1" /></ResList>
    </BaseVersion>
    <BaseVersion version="0.102.5" tag="MoviesTag">
        <ResList><Res filename="Client/WindowsNoEditor/HT/Content/TagPatchPaks/movies.pak" md5="cccccccccccccccccccccccccccccccc" timestamp="1" filesize="1" /></ResList>
    </BaseVersion>
    <Res filename="Client/WindowsNoEditor/HT/Content/Paks/a.pak" md5="bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb" timestamp="1" filesize="10" />
</ResList>
`
	staleResSealed, err := gameres.SealContainer([]byte(staleResPlain))
	if err != nil {
		t.Fatal(err)
	}
	adoptPut(t, root, adoptOfficialDir+"config.xml", []byte(staleCfg))
	adoptPut(t, root, adoptOfficialDir+"ResList.xml", staleResSealed)

	payload := []byte("pc160-hotfix")
	adoptPut(t, root, "Client/WindowsNoEditor/HT/Content/Paks/a.pak", payload)
	digest := fmt.Sprintf("%x", md5.Sum(payload))
	cfg := gameres.Config{
		ResVersion: "1.6.7",
		Tag:        "baseTag",
		BaseTag:    "baseTag",
		ListHash:   strings.Repeat("d", 32),
		Compressed: true,
		Encrypt:    true,
		BaseVersionTags: []gameres.ConfigTagVersion{
			{Section: "1.6", Version: "1.6.7", Tag: "baseTag"},
			{Section: "0.101", Version: "0.101.5", Tag: "ManageResTag"},
			{Section: "0.102", Version: "0.102.5", Tag: "MoviesTag"},
		},
	}
	manifest := gameres.ResList{
		Version: "1.6.7",
		Tag:     "baseTag",
		Files:   []gameres.File{{Path: "HT/Content/Paks/a.pak", MD5: digest, Size: int64(len(payload))}},
	}
	if err := SyncOfficialMetadata(ctx, root, cfg, manifest, "PC_160_FHD", gameres.ManifestXML{}, nil); err != nil {
		t.Fatalf("SyncOfficialMetadata self-heal failed: %v", err)
	}

	gotCfgBytes, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(adoptOfficialDir+"config.xml")))
	if err != nil {
		t.Fatal(err)
	}
	gotCfgText := string(gotCfgBytes)
	if strings.Contains(gotCfgText, "pakchunk101") {
		t.Fatalf("config.xml failed to prune unknown tag pakchunk101:\n%s", gotCfgText)
	}
	if !strings.Contains(gotCfgText, `Tag="MoviesTag"`) {
		t.Fatalf("config.xml dropped valid MoviesTag:\n%s", gotCfgText)
	}

	gotResSealed, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(adoptOfficialDir+"ResList.xml")))
	if err != nil {
		t.Fatal(err)
	}
	gotResPlain, err := gameres.OpenContainer(gotResSealed)
	if err != nil {
		t.Fatal(err)
	}
	gotResText := string(gotResPlain)
	if strings.Contains(gotResText, "pakchunk101") {
		t.Fatalf("ResList.xml failed to prune unknown tag pakchunk101:\n%s", gotResText)
	}
	if !strings.Contains(gotResText, `tag="MoviesTag"`) {
		t.Fatalf("ResList.xml dropped valid MoviesTag:\n%s", gotResText)
	}
}

func TestSyncOfficialMetadataRejectsMismatchedRawXMLWithoutMutation(t *testing.T) {
	ctx := context.Background()
	root, _ := adoptFixture(t)
	origCfg, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(adoptOfficialDir+"config.xml")))
	if err != nil {
		t.Fatal(err)
	}
	payload := []byte("hello")
	adoptPut(t, root, "Client/WindowsNoEditor/HT/Content/Paks/a.pak", payload)
	digest := fmt.Sprintf("%x", md5.Sum(payload))
	cfg := gameres.Config{
		ResVersion: "1.6.6",
		ListHash:   strings.Repeat("a", 32),
		DiffHash:   strings.Repeat("b", 32),
	}
	manifest := gameres.ResList{
		Version: "1.6.6",
		Tag:     "baseTag",
		Files:   []gameres.File{{Path: "HT/Content/Paks/a.pak", MD5: digest, Size: int64(len(payload))}},
	}
	err = SyncOfficialMetadata(ctx, root, cfg, manifest, "PC_160_FHD", gameres.ManifestXML{
		ResList: []byte("<ResList/>"),
	}, nil)
	if err == nil {
		t.Fatal("expected error on rawXML listHash mismatch")
	}
	afterCfg, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(adoptOfficialDir+"config.xml")))
	if err != nil {
		t.Fatal(err)
	}
	if string(afterCfg) != string(origCfg) {
		t.Fatal("official config.xml mutated despite rawXML hash mismatch")
	}
}

func TestSyncOfficialMetadataWritesSyncedTagsAndEditionPatcherConfig(t *testing.T) {
	ctx := context.Background()
	root, _ := adoptFixture(t)
	adoptPut(t, root, "NTELauncher/ResFilesM/1289/PatcherConfig/PatcherConfig.json", []byte(`{"appId":"1289","branchName":"PC_150","updateBranchName":"old_Updata"}`))
	adoptPut(t, root, "NTELauncher/ResFilesM/1289/PatcherConfig/hd/PatcherConfig.json", []byte(`{"appId":"1289","branchName":"PC_160_HD","updateBranchName":"old_Updata"}`))
	adoptPut(t, root, "NTELauncher/ResFilesM/1289/PatcherConfig/fhd/PatcherConfig.json", []byte(`{"appId":"1289","branchName":"PC_160_FHD","updateBranchName":"old_Updata"}`))

	basePayload := []byte("base-163")
	moviePayload := []byte("movie-163-hd")
	managePayload := []byte("manage-163-hd")
	adoptPut(t, root, "Client/WindowsNoEditor/HT/Content/Paks/a.pak", basePayload)
	adoptPut(t, root, "Client/WindowsNoEditor/HT/Content/Movies/FFMpeg_Mana/login.usm", moviePayload)
	adoptPut(t, root, "Client/WindowsNoEditor/HT/Content/Paks/pakchunk6-Windows.pak", managePayload)
	baseMD5 := fmt.Sprintf("%x", md5.Sum(basePayload))
	movieMD5 := fmt.Sprintf("%x", md5.Sum(moviePayload))
	manageMD5 := fmt.Sprintf("%x", md5.Sum(managePayload))

	cfg := gameres.Config{
		ResVersion:   "1.6.3",
		UpdateBranch: "publish_Updata",
		Tag:          "baseTag",
		BaseTag:      "baseTag",
		ListHash:     strings.Repeat("a", 32),
		Compressed:   true,
		Encrypt:      true,
		BaseVersionTags: []gameres.ConfigTagVersion{
			{Section: "1.6", Version: "1.6.3", Tag: "baseTag"},
			{Section: "0.101", Version: "0.101.3", Tag: "ManageResTag"},
			{Section: "0.102", Version: "0.102.3", Tag: "MoviesTag"},
		},
	}
	manifest := gameres.ResList{
		Version: "1.6.3",
		Tag:     "baseTag",
		Files:   []gameres.File{{Path: "HT/Content/Paks/a.pak", MD5: baseMD5, Size: int64(len(basePayload))}},
	}
	syncedTags := []gameres.TagGroup{
		{
			Tag:     "ManageResTag",
			Version: "0.101.3",
			Files:   []gameres.File{{Path: "HT/Content/Paks/pakchunk6-Windows.pak", MD5: manageMD5, Size: int64(len(managePayload))}},
		},
		{
			Tag:     "MoviesTag",
			Version: "0.102.3",
			Files:   []gameres.File{{Path: "HT/Content/Movies/FFMpeg_Mana/login.usm", MD5: movieMD5, Size: int64(len(moviePayload))}},
		},
	}

	if err := SyncOfficialMetadata(ctx, root, cfg, manifest, "PC_160_HD", gameres.ManifestXML{}, syncedTags); err != nil {
		t.Fatalf("SyncOfficialMetadata failed: %v", err)
	}

	gotCfgBytes, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(adoptOfficialDir+"config.xml")))
	if err != nil {
		t.Fatal(err)
	}
	gotCfg, err := gameres.ParseConfig(gotCfgBytes)
	if err != nil {
		t.Fatalf("ParseConfig synced config.xml: %v\n%s", err, gotCfgBytes)
	}
	if len(gotCfg.BaseVersionTags) != 2 {
		t.Fatalf("expected 2 synced BaseVersionTags, got %+v\n%s", gotCfg.BaseVersionTags, gotCfgBytes)
	}
	if !strings.Contains(string(gotCfgBytes), `section="0.101" version="0.101.3" Tag="ManageResTag" ResSize="13" ResCount="1"`) ||
		!strings.Contains(string(gotCfgBytes), `section="0.102" version="0.102.3" Tag="MoviesTag" ResSize="12" ResCount="1"`) {
		t.Fatalf("unexpected BaseVerson block:\n%s", gotCfgBytes)
	}

	gotResSealed, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(adoptOfficialDir+"ResList.xml")))
	if err != nil {
		t.Fatal(err)
	}
	gotResPlain, err := gameres.OpenContainer(gotResSealed)
	if err != nil {
		t.Fatal(err)
	}
	gotRes, err := gameres.ParseResList(gotResPlain)
	if err != nil {
		t.Fatalf("ParseResList synced ResList.xml: %v\n%s", err, gotResPlain)
	}
	if len(gotRes.Tags) != 2 || gotRes.Tags[0].Tag != "ManageResTag" || gotRes.Tags[1].Tag != "MoviesTag" {
		t.Fatalf("synced ResList tags = %+v", gotRes.Tags)
	}

	// Top-level and hd/ PatcherConfig.json must update; fhd/ must remain untouched.
	var topCfg, hdCfg, fhdCfg map[string]any
	for path, dst := range map[string]*map[string]any{
		"NTELauncher/ResFilesM/1289/PatcherConfig/PatcherConfig.json":     &topCfg,
		"NTELauncher/ResFilesM/1289/PatcherConfig/hd/PatcherConfig.json":  &hdCfg,
		"NTELauncher/ResFilesM/1289/PatcherConfig/fhd/PatcherConfig.json": &fhdCfg,
	} {
		raw, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(path)))
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(raw, dst); err != nil {
			t.Fatal(err)
		}
	}
	if topCfg["branchName"] != "PC_160_HD" || topCfg["updateBranchName"] != "publish_Updata" {
		t.Fatalf("top PatcherConfig = %+v", topCfg)
	}
	if hdCfg["branchName"] != "PC_160_HD" || hdCfg["updateBranchName"] != "publish_Updata" {
		t.Fatalf("hd PatcherConfig = %+v", hdCfg)
	}
	if fhdCfg["branchName"] != "PC_160_FHD" || fhdCfg["updateBranchName"] != "old_Updata" {
		t.Fatalf("fhd PatcherConfig should stay untouched on HD sync: %+v", fhdCfg)
	}
}

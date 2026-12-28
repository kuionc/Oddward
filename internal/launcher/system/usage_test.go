// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package system

import (
	"bytes"
	"context"
	"crypto/md5"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/nerv-base/Oddward/internal/database/dbtest"
	"github.com/nerv-base/Oddward/internal/gameinstall"
	"github.com/nerv-base/Oddward/internal/voicepack"
)

func testUsagePut(t *testing.T, root, rel string, data []byte) int64 {
	t.Helper()
	full := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return int64(len(data))
}

func testUsagePE() []byte {
	pe := make([]byte, 4096)
	copy(pe, "MZ")
	binary.LittleEndian.PutUint32(pe[60:64], 64)
	copy(pe[64:68], "PE\x00\x00")
	binary.LittleEndian.PutUint16(pe[68:70], 0x8664)
	binary.LittleEndian.PutUint16(pe[84:86], 2)
	binary.LittleEndian.PutUint16(pe[86:88], 2)
	binary.LittleEndian.PutUint16(pe[88:90], 0x20b)
	return pe
}

func testUsageVoiceConfig(t *testing.T, files ...string) []byte {
	t.Helper()
	entry := func(id, name string, list ...string) map[string]any {
		return map[string]any{"id": id, "name": name, "files": map[string]any{"Windows": list}}
	}
	raw, err := json.Marshal(map[string]any{
		"resources": []map[string]any{
			entry("SoundPermanent_101", "zh_base", files...),
			entry("SoundPermanent_102", "jp_base", "TagPatchPaks/pakchunk102-Windows.pak"),
			entry("SoundPermanent_103", "en_base", "TagPatchPaks/pakchunk103-Windows.pak"),
			entry("SoundPermanent_104", "kr_base", "TagPatchPaks/pakchunk104-Windows.pak"),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	enc, err := voicepack.EncodeResConfig(raw)
	if err != nil {
		t.Fatal(err)
	}
	return enc
}

func TestGameDownloadBackendGameUsageUsesInstallRecord(t *testing.T) {
	db := dbtest.Open(t)
	stateRoot := t.TempDir()
	root := filepath.Join(t.TempDir(), "install")

	pe := testUsagePE()
	movie := bytes.Repeat([]byte("M"), 6000)
	voice := bytes.Repeat([]byte("V"), 7000)
	shot := bytes.Repeat([]byte("S"), 8000)
	staged := bytes.Repeat([]byte("T"), 9000)

	const (
		exeRel   = "Client/WindowsNoEditor/HT/Binaries/Win64/HTGame.exe"
		patchRel = "Client/WindowsNoEditor/PatcherConfig/Patch_Windows.json"
		movieRel = "Client/WindowsNoEditor/HT/Content/Paks/tagged_movie.pak"
		voiceRel = "Client/WindowsNoEditor/HT/Content/TagPatchPaks/pakchunk101-Windows.pak"
		shotRel  = "Client/WindowsNoEditor/Selfie/123456/ScreenShots/snap.png"
		stageRel = ".oddward/cache/blobs/tmp.blob"
	)

	exeSize := testUsagePut(t, root, exeRel, pe)
	patchSize := testUsagePut(t, root, patchRel, []byte(`{"appId":"1289","branchName":"PC_160_FHD"}`))
	movieSize := testUsagePut(t, root, movieRel, movie)
	voiceSize := testUsagePut(t, root, voiceRel, voice)
	shotSize := testUsagePut(t, root, shotRel, shot)
	stageSize := testUsagePut(t, root, stageRel, staged)
	resCfgSize := testUsagePut(t, root, voicepack.ResConfigRelPath, testUsageVoiceConfig(t, "TagPatchPaks/pakchunk101-Windows.pak"))

	manifest := []byte(fmt.Sprintf(`<ResList version="1.6.6" tag="baseTag">
	<Res filename="%s" md5="%x" filesize="%d"/>
	<BaseVersion version="0.102.5" tag="MoviesTag">
		<ResList><Res filename="%s" md5="%x" filesize="%d"/></ResList>
	</BaseVersion>
</ResList>`, exeRel, md5.Sum(pe), len(pe), movieRel, md5.Sum(movie), len(movie)))
	manifestSize := testUsagePut(t, root, "NTELauncher/UserData/Patcher/PatcherSDK/ResList.xml", manifest)
	cfg := []byte(fmt.Sprintf(`<config><ResVersion>1.6.6</ResVersion><LocalBranch>PC_160_FHD</LocalBranch><ResSize>%d</ResSize><BaseVerson appVersion="0.0"><Res section="0.102" version="0.102.5" Tag="MoviesTag" ResSize="%d" ResCount="1"/></BaseVerson><Extra><listHash>%x</listHash></Extra></config>`, len(pe), len(movie), md5.Sum(manifest)))
	cfgSize := testUsagePut(t, root, "NTELauncher/UserData/Patcher/PatcherSDK/config.xml", cfg)

	store, err := gameinstall.NewStore(db, filepath.Join(stateRoot, "installs"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.AdoptQuick(context.Background(), root, nil); err != nil {
		t.Fatalf("AdoptQuick failed: %v", err)
	}

	b := &GameDownloadBackend{DB: db, StateRoot: stateRoot}
	logical, allocated, err := b.GameUsage(context.Background(), root)
	if err != nil {
		t.Fatalf("GameUsage failed: %v", err)
	}

	want := [5]int64{
		0: exeSize,
		1: movieSize,
		2: voiceSize,
		3: shotSize,
		4: patchSize + stageSize + resCfgSize + manifestSize + cfgSize,
	}
	if logical != want {
		t.Fatalf("logical = %v, want %v", logical, want)
	}
	for i := range allocated {
		if allocated[i] < logical[i] {
			t.Fatalf("slot %d allocated=%d < logical=%d", i, allocated[i], logical[i])
		}
	}
}

func TestGameDownloadBackendGameUsageFallsBackWhenUnadopted(t *testing.T) {
	b := &GameDownloadBackend{DB: dbtest.Open(t), StateRoot: t.TempDir()}
	root := filepath.Join(t.TempDir(), "unadopted")
	pakSize := testUsagePut(t, root, "Client/WindowsNoEditor/HT/Content/Paks/base.pak", bytes.Repeat([]byte("a"), 5000))
	movSize := testUsagePut(t, root, "Client/WindowsNoEditor/HT/Content/Movies/FFMpeg_Mana/login.usm", bytes.Repeat([]byte("b"), 6000))

	logical, _, err := b.GameUsage(context.Background(), root)
	if err != nil {
		t.Fatalf("GameUsage failed: %v", err)
	}
	if logical[0] != pakSize || logical[1] != movSize {
		t.Fatalf("logical = %v, want base=%d movie=%d", logical, pakSize, movSize)
	}
}

func TestGameDownloadBackendGameUsageRejectsJunctionEscape(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "game")
	outside := filepath.Join(base, "outside")
	testUsagePut(t, root, "Client/WindowsNoEditor/HT/Content/Paks/a.pak", bytes.Repeat([]byte("a"), 4096))
	testUsagePut(t, outside, "escape.bin", bytes.Repeat([]byte("x"), 32768))

	link := filepath.Join(root, "escape")
	if out, err := exec.Command("cmd", "/d", "/c", "mklink", "/J", link, outside).CombinedOutput(); err != nil {
		t.Fatalf("mklink /J failed: %v: %s", err, out)
	}
	defer os.Remove(link)

	b := &GameDownloadBackend{}
	logical, allocated, err := b.GameUsage(context.Background(), root)
	if !errors.Is(err, gameinstall.ErrUnsafeTarget) {
		t.Fatalf("err = %v, want ErrUnsafeTarget (logical=%v allocated=%v)", err, logical, allocated)
	}
}

func TestGameDownloadBackendGameUsageRejectsCanceledContextAndEmptyRoot(t *testing.T) {
	b := &GameDownloadBackend{}
	if _, _, err := b.GameUsage(context.Background(), ""); err == nil {
		t.Fatal("expected error for empty root")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := b.GameUsage(ctx, t.TempDir()); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
}

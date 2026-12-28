// SPDX-License-Identifier: GPL-3.0-or-later

package gameinstall

import (
	"bytes"
	"context"
	"crypto/md5"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/nerv-base/Oddward/internal/voicepack"
)

func usageWriteFile(t *testing.T, root, rel string, data []byte) int64 {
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

func usageBuildResConfig(t *testing.T, zhFiles ...string) []byte {
	t.Helper()
	makeEntry := func(id, name string, files ...string) map[string]any {
		return map[string]any{
			"id":    id,
			"name":  name,
			"files": map[string]any{"Windows": files},
		}
	}
	doc := map[string]any{
		"resources": []map[string]any{
			makeEntry("SoundPermanent_101", "zh_base", zhFiles...),
			makeEntry("SoundPermanent_102", "jp_base", "TagPatchPaks/pakchunk102-Windows.pak"),
			makeEntry("SoundPermanent_103", "en_base", "TagPatchPaks/pakchunk103-Windows.pak"),
			makeEntry("SoundPermanent_104", "kr_base", "TagPatchPaks/pakchunk104-Windows.pak"),
		},
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	enc, err := voicepack.EncodeResConfig(raw)
	if err != nil {
		t.Fatal(err)
	}
	return enc
}

func usageMD5(data []byte) string {
	return fmt.Sprintf("%x", md5.Sum(data))
}

func TestMeasureUsageClassifiesByRealTagsAndResConfig(t *testing.T) {
	root := filepath.Join(t.TempDir(), "game")

	baseExe := bytes.Repeat([]byte("E"), 5000)
	movieTaggedPak := bytes.Repeat([]byte("M"), 5100)
	baseTaggedMovie := bytes.Repeat([]byte("B"), 5200)
	extraMovie := bytes.Repeat([]byte("X"), 5300)
	manageNonVoice := bytes.Repeat([]byte("N"), 5400)
	voicePak := bytes.Repeat([]byte("V"), 5500)
	voiceSig := bytes.Repeat([]byte("S"), 5600)
	unlistedTagPak := bytes.Repeat([]byte("U"), 5700)
	shotPNG := bytes.Repeat([]byte("P"), 5800)
	shotMP4 := bytes.Repeat([]byte("R"), 5900)
	shotKey := bytes.Repeat([]byte("K"), 6000)
	altShot := bytes.Repeat([]byte("A"), 6100)
	staged := bytes.Repeat([]byte("T"), 6200)
	launcherFile := bytes.Repeat([]byte("L"), 6300)
	savedLog := bytes.Repeat([]byte("G"), 6400)

	const (
		exeRel            = "Client/WindowsNoEditor/HT/Binaries/Win64/HTGame.exe"
		movieTaggedPakRel = "Client/WindowsNoEditor/HT/Content/Paks/pakchunk99-movies.pak"
		baseTaggedMovRel  = "Client/WindowsNoEditor/HT/Content/Movies/FFMpeg_Mana/legacy.usm"
		extraMovieRel     = "Client/WindowsNoEditor/HT/Content/Movies/FFMpeg_Mana/extra.usm"
		manageNonVoiceRel = "Client/WindowsNoEditor/HT/Content/Paks/pakchunk6-Windows.pak"
		voicePakRel       = "Client/WindowsNoEditor/HT/Content/TagPatchPaks/pakchunk101-Windows.pak"
		voiceSigRel       = "Client/WindowsNoEditor/HT/Content/TagPatchPaks/pakchunk101-Windows.sig"
		unlistedTagPakRel = "Client/WindowsNoEditor/HT/Content/TagPatchPaks/nonvoice.pak"
		shotPNGRel        = "Client/WindowsNoEditor/Selfie/100001/ScreenShots/26_11_24.png"
		shotMP4Rel        = "Client/WindowsNoEditor/Selfie/100001/FFMpeg/26_11_24.mp4"
		shotKeyRel        = "Client/WindowsNoEditor/Selfie/100001/FFMpeg/26_11_24_KeyFrame.jpg"
		altShotRel        = "Client/WindowsNoEditor/HT/Selfie/100002/ScreenShots/alt.png"
		stagedRel         = ".oddward/cache/blobs/staged.pak"
		launcherRel       = "NTELauncher/UserData/Patcher/PatcherSDK/config.xml"
		savedLogRel       = "Client/WindowsNoEditor/HT/Saved/Logs/game.log"
	)

	usageWriteFile(t, root, exeRel, baseExe)
	usageWriteFile(t, root, movieTaggedPakRel, movieTaggedPak)
	usageWriteFile(t, root, baseTaggedMovRel, baseTaggedMovie)
	usageWriteFile(t, root, extraMovieRel, extraMovie)
	usageWriteFile(t, root, manageNonVoiceRel, manageNonVoice)
	usageWriteFile(t, root, voicePakRel, voicePak)
	usageWriteFile(t, root, voiceSigRel, voiceSig)
	usageWriteFile(t, root, unlistedTagPakRel, unlistedTagPak)
	usageWriteFile(t, root, shotPNGRel, shotPNG)
	usageWriteFile(t, root, shotMP4Rel, shotMP4)
	usageWriteFile(t, root, shotKeyRel, shotKey)
	usageWriteFile(t, root, altShotRel, altShot)
	usageWriteFile(t, root, stagedRel, staged)
	usageWriteFile(t, root, launcherRel, launcherFile)
	usageWriteFile(t, root, savedLogRel, savedLog)

	resConfig := usageBuildResConfig(t, "TagPatchPaks/pakchunk101-Windows.pak", "TagPatchPaks/pakchunk101-Windows.sig")
	resConfigSize := usageWriteFile(t, root, voicepack.ResConfigRelPath, resConfig)

	record := &InstallRecord{
		Targets: []InstallTarget{
			{Path: exeRel, MD5: usageMD5(baseExe), Size: int64(len(baseExe))},
			{Path: baseTaggedMovRel, MD5: usageMD5(baseTaggedMovie), Size: int64(len(baseTaggedMovie))},
			{Path: movieTaggedPakRel, MD5: usageMD5(movieTaggedPak), Size: int64(len(movieTaggedPak))},
			{Path: manageNonVoiceRel, MD5: usageMD5(manageNonVoice), Size: int64(len(manageNonVoice))},
		},
		TargetTags: map[string]string{
			movieTaggedPakRel: "MoviesTag",
			manageNonVoiceRel: "ManageResTag",
		},
		TagVersions: map[string]string{
			"MoviesTag":    "0.102.1",
			"ManageResTag": "0.101.1",
		},
	}

	gotLogical, gotAllocated, err := MeasureUsage(context.Background(), root, record)
	if err != nil {
		t.Fatalf("MeasureUsage failed: %v", err)
	}

	wantLogical := [UsageCategoryCount]int64{
		UsageBase:        int64(len(baseExe) + len(baseTaggedMovie) + len(manageNonVoice)),
		UsageMovies:      int64(len(movieTaggedPak) + len(extraMovie)),
		UsageVoice:       int64(len(voicePak) + len(voiceSig)),
		UsageScreenshots: int64(len(shotPNG) + len(shotMP4) + len(shotKey) + len(altShot)),
		UsageOther:       int64(len(unlistedTagPak)+len(staged)+len(launcherFile)+len(savedLog)) + resConfigSize,
	}
	if gotLogical != wantLogical {
		t.Fatalf("logical = %v, want %v", gotLogical, wantLogical)
	}
	for i := 0; i < UsageCategoryCount; i++ {
		if gotAllocated[i] < gotLogical[i] {
			t.Fatalf("category %d allocated=%d < logical=%d", i, gotAllocated[i], gotLogical[i])
		}
	}
}

func TestMeasureUsageFallsBackToOfficialResListAndLayout(t *testing.T) {
	root := filepath.Join(t.TempDir(), "official")
	baseData := bytes.Repeat([]byte("1"), 4500)
	movieData := bytes.Repeat([]byte("2"), 4600)
	voiceData := bytes.Repeat([]byte("3"), 4700)
	otherData := bytes.Repeat([]byte("4"), 4800)

	const (
		baseRel  = "Client/WindowsNoEditor/HT/Content/Paks/base.pak"
		movieRel = "Client/WindowsNoEditor/HT/Content/Paks/tagged_movie.pak"
		voiceRel = "Client/WindowsNoEditor/HT/Content/TagPatchPaks/pakchunk101-Windows.pak"
		otherRel = "Client/WindowsNoEditor/HT/Content/Paks/stray.tmp"
	)
	usageWriteFile(t, root, baseRel, baseData)
	usageWriteFile(t, root, movieRel, movieData)
	usageWriteFile(t, root, voiceRel, voiceData)
	usageWriteFile(t, root, otherRel, otherData)

	manifest := []byte(fmt.Sprintf(`<ResList version="1.6.6" tag="baseTag">
	<Res filename="%s" md5="%s" filesize="%d"/>
	<BaseVersion version="0.102.5" tag="MoviesTag">
		<ResList><Res filename="%s" md5="%s" filesize="%d"/></ResList>
	</BaseVersion>
	<BaseVersion version="0.101.5" tag="ManageResTag">
		<ResList><Res filename="%s" md5="%s" filesize="%d"/></ResList>
	</BaseVersion>
</ResList>`,
		baseRel, usageMD5(baseData), len(baseData),
		movieRel, usageMD5(movieData), len(movieData),
		voiceRel, usageMD5(voiceData), len(voiceData),
	))
	manifestSize := usageWriteFile(t, root, adoptOfficialDir+"ResList.xml", manifest)

	gotLogical, _, err := MeasureUsage(context.Background(), root, nil)
	if err != nil {
		t.Fatalf("MeasureUsage failed: %v", err)
	}
	wantLogical := [UsageCategoryCount]int64{
		UsageBase:   int64(len(baseData)),
		UsageMovies: int64(len(movieData)),
		UsageVoice:  int64(len(voiceData)),
		UsageOther:  int64(len(otherData)) + manifestSize,
	}
	if gotLogical != wantLogical {
		t.Fatalf("logical = %v, want %v", gotLogical, wantLogical)
	}
}

func TestMeasureUsageUntaggedLayoutFallback(t *testing.T) {
	root := filepath.Join(t.TempDir(), "untagged")
	exe := bytes.Repeat([]byte("a"), 4100)
	pak := bytes.Repeat([]byte("b"), 4200)
	eng := bytes.Repeat([]byte("c"), 4300)
	mov1 := bytes.Repeat([]byte("d"), 4400)
	mov2 := bytes.Repeat([]byte("e"), 4500)
	voice := bytes.Repeat([]byte("f"), 4600)
	shot := bytes.Repeat([]byte("g"), 4700)
	stage := bytes.Repeat([]byte("h"), 4800)
	misc := bytes.Repeat([]byte("i"), 4900)

	usageWriteFile(t, root, "Client/WindowsNoEditor/HT/Binaries/Win64/HTGame.exe", exe)
	usageWriteFile(t, root, "Client/WindowsNoEditor/HT/Content/Paks/pakchunk0-Windows.pak", pak)
	usageWriteFile(t, root, "Client/WindowsNoEditor/Engine/Binaries/Win64/x.dll", eng)
	usageWriteFile(t, root, "Client/WindowsNoEditor/HT/Content/Movies/FFMpeg_Mana/a.usm", mov1)
	usageWriteFile(t, root, "Client/WindowsNoEditor/HT/Content/FFMpeg_Mana/b.usm", mov2)
	usageWriteFile(t, root, "Client/WindowsNoEditor/HT/Content/TagPatchPaks/pakchunk102-Windows.pak", voice)
	usageWriteFile(t, root, "Client/WindowsNoEditor/Selfie/12345/ScreenShots/s.png", shot)
	usageWriteFile(t, root, ".oddward/txn/1/staged/0", stage)
	usageWriteFile(t, root, "random.tmp", misc)

	gotLogical, _, err := MeasureUsage(context.Background(), root, nil)
	if err != nil {
		t.Fatalf("MeasureUsage failed: %v", err)
	}
	wantLogical := [UsageCategoryCount]int64{
		UsageBase:        int64(len(exe) + len(pak) + len(eng)),
		UsageMovies:      int64(len(mov1) + len(mov2)),
		UsageVoice:       int64(len(voice)),
		UsageScreenshots: int64(len(shot)),
		UsageOther:       int64(len(stage) + len(misc)),
	}
	if gotLogical != wantLogical {
		t.Fatalf("logical = %v, want %v", gotLogical, wantLogical)
	}
}

func TestMeasureUsageDeduplicatesHardlinksAndPrefersHigherCategory(t *testing.T) {
	root := filepath.Join(t.TempDir(), "hardlinks")
	payload := bytes.Repeat([]byte("H"), 12288)
	basePath := filepath.Join(root, filepath.FromSlash("Client/WindowsNoEditor/HT/Content/Paks/a.pak"))
	baseDupPath := filepath.Join(root, filepath.FromSlash("Client/WindowsNoEditor/HT/Content/Paks/b.pak"))
	stageLinkPath := filepath.Join(root, filepath.FromSlash(".oddward/cache/blobs/blob"))

	usageWriteFile(t, root, "Client/WindowsNoEditor/HT/Content/Paks/a.pak", payload)
	if err := os.MkdirAll(filepath.Dir(stageLinkPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(basePath, baseDupPath); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(basePath, stageLinkPath); err != nil {
		t.Fatal(err)
	}

	gotLogical, gotAllocated, err := MeasureUsage(context.Background(), root, nil)
	if err != nil {
		t.Fatalf("MeasureUsage failed: %v", err)
	}
	if gotLogical[UsageBase] != int64(len(payload)) || gotLogical[UsageOther] != 0 {
		t.Fatalf("logical dedup failed: got %v, want base=%d other=0", gotLogical, len(payload))
	}
	if gotAllocated[UsageBase] < int64(len(payload)) || gotAllocated[UsageOther] != 0 {
		t.Fatalf("allocated dedup failed: got %v, want base>=%d other=0", gotAllocated, len(payload))
	}
}

func TestMeasureUsageRejectsLinksAndEscapes(t *testing.T) {
	t.Run("junction", func(t *testing.T) {
		if runtime.GOOS != "windows" {
			t.Skip("directory junctions are Windows-specific; Linux symlink coverage is in the symlink subtest")
		}
		base := t.TempDir()
		root := filepath.Join(base, "game")
		outside := filepath.Join(base, "outside")
		usageWriteFile(t, root, "Client/WindowsNoEditor/HT/Content/Paks/a.pak", bytes.Repeat([]byte("a"), 4096))
		usageWriteFile(t, outside, "secret.bin", bytes.Repeat([]byte("s"), 65536))

		link := filepath.Join(root, "Client", "WindowsNoEditor", "HT", "Content", "Escape")
		if err := os.MkdirAll(filepath.Dir(link), 0o700); err != nil {
			t.Fatal(err)
		}
		if out, err := exec.Command("cmd", "/d", "/c", "mklink", "/J", link, outside).CombinedOutput(); err != nil {
			t.Fatalf("mklink /J failed: %v: %s", err, out)
		}
		defer os.Remove(link)

		logical, allocated, err := MeasureUsage(context.Background(), root, nil)
		if !errors.Is(err, ErrUnsafeTarget) {
			t.Fatalf("err = %v, want ErrUnsafeTarget (logical=%v allocated=%v)", err, logical, allocated)
		}
		if logical != ([UsageCategoryCount]int64{}) || allocated != ([UsageCategoryCount]int64{}) {
			t.Fatalf("expected zeroed totals on error, got logical=%v allocated=%v", logical, allocated)
		}
	})

	t.Run("symlink", func(t *testing.T) {
		base := t.TempDir()
		root := filepath.Join(base, "game")
		outside := filepath.Join(base, "outside.bin")
		usageWriteFile(t, root, "Client/WindowsNoEditor/HT/Content/Paks/a.pak", bytes.Repeat([]byte("a"), 4096))
		if err := os.WriteFile(outside, bytes.Repeat([]byte("s"), 65536), 0o600); err != nil {
			t.Fatal(err)
		}
		link := filepath.Join(root, "Client", "WindowsNoEditor", "HT", "Content", "Paks", "escape.pak")
		if err := os.Symlink(outside, link); err != nil {
			t.Skipf("symlink unavailable without privilege: %v", err)
		}
		defer os.Remove(link)

		logical, allocated, err := MeasureUsage(context.Background(), root, nil)
		if !errors.Is(err, ErrUnsafeTarget) {
			t.Fatalf("err = %v, want ErrUnsafeTarget (logical=%v allocated=%v)", err, logical, allocated)
		}
		if logical != ([UsageCategoryCount]int64{}) || allocated != ([UsageCategoryCount]int64{}) {
			t.Fatalf("expected zeroed totals on error, got logical=%v allocated=%v", logical, allocated)
		}
	})

	t.Run("root-junction", func(t *testing.T) {
		if runtime.GOOS != "windows" {
			t.Skip("directory junctions are Windows-specific")
		}
		base := t.TempDir()
		realRoot := filepath.Join(base, "real")
		usageWriteFile(t, realRoot, "Client/WindowsNoEditor/HT/Content/Paks/a.pak", bytes.Repeat([]byte("a"), 4096))
		linkRoot := filepath.Join(base, "linkroot")
		if out, err := exec.Command("cmd", "/d", "/c", "mklink", "/J", linkRoot, realRoot).CombinedOutput(); err != nil {
			t.Fatalf("mklink /J failed: %v: %s", err, out)
		}
		defer os.Remove(linkRoot)

		_, _, err := MeasureUsage(context.Background(), linkRoot, nil)
		if !errors.Is(err, ErrUnsafeTarget) {
			t.Fatalf("err = %v, want ErrUnsafeTarget", err)
		}
	})

	t.Run("relative-root", func(t *testing.T) {
		_, _, err := MeasureUsage(context.Background(), "relative/path", nil)
		if !errors.Is(err, ErrUnsafeTarget) {
			t.Fatalf("err = %v, want ErrUnsafeTarget", err)
		}
	})
}

func TestMeasureUsageRespectsContextCancel(t *testing.T) {
	root := filepath.Join(t.TempDir(), "cancel")
	usageWriteFile(t, root, "Client/WindowsNoEditor/HT/Content/Paks/a.pak", bytes.Repeat([]byte("a"), 4096))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := MeasureUsage(ctx, root, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
}

func TestMeasureUsageReportsClusterAllocation(t *testing.T) {
	root := filepath.Join(t.TempDir(), "alloc")
	data := bytes.Repeat([]byte("Z"), 5000)
	usageWriteFile(t, root, "Client/WindowsNoEditor/HT/Content/Paks/a.pak", data)
	logical, allocated, err := MeasureUsage(context.Background(), root, nil)
	if err != nil {
		t.Fatalf("MeasureUsage failed: %v", err)
	}
	if logical[UsageBase] != 5000 {
		t.Fatalf("logical = %d, want 5000", logical[UsageBase])
	}
	if allocated[UsageBase] < 5000 {
		t.Fatalf("allocated = %d, want >= 5000", allocated[UsageBase])
	}
}

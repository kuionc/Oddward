// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package system

import (
	"bytes"
	"context"
	"crypto/md5"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/nerv-base/Oddward/internal/database"
	"github.com/nerv-base/Oddward/internal/gameinstall"
	"github.com/nerv-base/Oddward/internal/gameres"
	"github.com/nerv-base/Oddward/internal/launcher"
	"github.com/nerv-base/Oddward/internal/launcher/state"
	"github.com/nerv-base/Oddward/internal/voicepack"
)

type voiceHTTPReq struct {
	path   string
	rng    string
	status int
}

type voiceFixture struct {
	installRoot  string
	stateRoot    string
	settingsPath string
	db           *database.DB
	server       *httptest.Server
	payloads     map[string][]byte
	langFiles    map[voicepack.Language][]string
	pakObjects   map[voicepack.Language]gameres.Object
	entryPaths   map[string]bool // 仅存在于 Package/Entry 的相对路径（禁止走独立 CAS URL）
	hits         atomic.Int64
	resHits      atomic.Int64
	reqMu        sync.Mutex
	requests     []voiceHTTPReq
	manifestXML  []byte
	listHash     string
	version      string
	branch       string
}

func (f *voiceFixture) resetRequests() {
	f.reqMu.Lock()
	f.requests = nil
	f.reqMu.Unlock()
}

func (f *voiceFixture) snapshotRequests() []voiceHTTPReq {
	f.reqMu.Lock()
	defer f.reqMu.Unlock()
	out := make([]voiceHTTPReq, len(f.requests))
	copy(out, f.requests)
	return out
}

func serveBytesWithRange(w http.ResponseWriter, r *http.Request, body []byte) int {
	w.Header().Set("Accept-Ranges", "bytes")
	rng := r.Header.Get("Range")
	if rng == "" {
		w.Header().Set("Content-Length", strconv.Itoa(len(body)))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(body)
		return http.StatusOK
	}
	spec, ok := strings.CutPrefix(rng, "bytes=")
	if !ok || strings.Contains(spec, ",") {
		w.Header().Set("Content-Range", fmt.Sprintf("bytes */%d", len(body)))
		w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
		return http.StatusRequestedRangeNotSatisfiable
	}
	parts := strings.SplitN(spec, "-", 2)
	if len(parts) != 2 || parts[0] == "" {
		w.Header().Set("Content-Range", fmt.Sprintf("bytes */%d", len(body)))
		w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
		return http.StatusRequestedRangeNotSatisfiable
	}
	start, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil || start < 0 || start >= int64(len(body)) {
		w.Header().Set("Content-Range", fmt.Sprintf("bytes */%d", len(body)))
		w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
		return http.StatusRequestedRangeNotSatisfiable
	}
	end := int64(len(body)) - 1
	if parts[1] != "" {
		end, err = strconv.ParseInt(parts[1], 10, 64)
		if err != nil || end < start {
			w.Header().Set("Content-Range", fmt.Sprintf("bytes */%d", len(body)))
			w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
			return http.StatusRequestedRangeNotSatisfiable
		}
		if end >= int64(len(body)) {
			end = int64(len(body)) - 1
		}
	}
	chunk := body[start : end+1]
	w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, len(body)))
	w.Header().Set("Content-Length", strconv.Itoa(len(chunk)))
	w.WriteHeader(http.StatusPartialContent)
	_, _ = w.Write(chunk)
	return http.StatusPartialContent
}

func md5Hex(data []byte) string {
	sum := md5.Sum(data)
	return hex.EncodeToString(sum[:])
}

func newVoiceFixture(t *testing.T, withLocalResList bool) *voiceFixture {
	t.Helper()
	base := t.TempDir()
	installRoot := filepath.Join(base, "game")
	stateRoot := filepath.Join(base, "oddward-state")
	settingsPath := filepath.Join(base, "ht-saved", "Config", "Windows", "GameUserSettings.ini")
	if err := os.MkdirAll(filepath.Join(installRoot, "Client", "WindowsNoEditor", "HT", "Content", "PatchPaks"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(installRoot, "Client", "WindowsNoEditor", "HT", "Content", "Paks"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(installRoot, "Client", "WindowsNoEditor", "HT", "Content", "TagPatchPaks"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(installRoot, "NTELauncher", "UserData", "Patcher", "PatcherSDK"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(settingsPath), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(stateRoot, 0755); err != nil {
		t.Fatal(err)
	}

	db, err := database.Open(context.Background(), database.Options{Path: filepath.Join(stateRoot, database.FileName), NoBackup: true})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	langSpecs := []struct {
		lang voicepack.Language
		id   string
		name string
		num  string
	}{
		{voicepack.LangZH, "SoundPermanent_101", "zh_base", "101"},
		{voicepack.LangJA, "SoundPermanent_102", "jp_base", "102"},
		{voicepack.LangEN, "SoundPermanent_103", "en_base", "103"},
		{voicepack.LangKO, "SoundPermanent_104", "kr_base", "104"},
	}

	var resources []any
	langFiles := make(map[voicepack.Language][]string, 4)
	payloads := map[string][]byte{}
	byObject := map[string][]byte{}
	pakObjects := make(map[voicepack.Language]gameres.Object, 4)
	entryPaths := map[string]bool{}
	var tagXML strings.Builder

	// 构造真实 1.6.8 混合结构：每语言 1 个顶层 <Res> (.pak) + 3 个 <Package><Pak><Entry> (.sig/.ucas/.utoc)。
	for _, ls := range langSpecs {
		pakRel := fmt.Sprintf("TagPatchPaks/pakchunk%s-Windows.pak", ls.num)
		sigRel := fmt.Sprintf("TagPatchPaks/pakchunk%s-Windows.sig", ls.num)
		ucasRel := fmt.Sprintf("TagPatchPaks/pakchunk%s-Windows.ucas", ls.num)
		utocRel := fmt.Sprintf("TagPatchPaks/pakchunk%s-Windows.utoc", ls.num)
		all := []string{pakRel, sigRel, ucasRel, utocRel}
		langFiles[ls.lang] = all
		resources = append(resources, map[string]any{
			"id":    ls.id,
			"name":  ls.name,
			"files": map[string]any{"Windows": all},
		})

		// 顶层 <Res> 独立 CAS 对象。
		pakFull := voicepack.ContentPrefix + pakRel
		pakData := []byte("synthetic-top-level-pak-payload-for:" + pakRel)
		payloads[pakFull] = pakData
		pakDigest := md5Hex(pakData)
		byObject[fmt.Sprintf("%s.%d", pakDigest, len(pakData))] = pakData
		fmt.Fprintf(&tagXML, `<Res filename="HT/Content/%s" md5="%s" filesize="%d"/>`, pakRel, pakDigest, len(pakData))

		// 包内条目拼入单个容器 Pak（带前后/间隔填充字节，确保非零偏移校验生效）；
		// 仅把容器 Pak 放入 byObject，绝不放入单个条目的独立 CAS 对象，以便捕获错误的 SourceCAS 请求。
		var container bytes.Buffer
		var entriesXML strings.Builder
		container.WriteString("PAK-HDR-" + ls.num + ":")
		for idx, rel := range all[1:] {
			full := voicepack.ContentPrefix + rel
			data := []byte(fmt.Sprintf("synthetic-entry-%d-payload-for:%s", idx, rel))
			payloads[full] = data
			entryPaths[full] = true
			if idx > 0 {
				container.WriteString("|SEP|")
			}
			offset := int64(container.Len())
			container.Write(data)
			fmt.Fprintf(&entriesXML, `<Entry name="HT/Content/%s" offset="%d" size="%d" md5="%s"/>`, rel, offset, len(data), md5Hex(data))
		}
		container.WriteString(":PAK-TAIL")
		containerBytes := container.Bytes()
		cObj := gameres.Object{MD5: md5Hex(containerBytes), Size: int64(len(containerBytes))}
		pakObjects[ls.lang] = cObj
		byObject[cObj.String()] = containerBytes
		fmt.Fprintf(&tagXML, `<Package><Pak md5="%s" filesize="%d">%s</Pak></Package>`, cObj.MD5, cObj.Size, entriesXML.String())
	}

	rawCat := map[string]any{"resources": resources}
	catJSON, _ := json.Marshal(rawCat)
	catEnc, err := voicepack.EncodeResConfig(catJSON)
	if err != nil {
		t.Fatalf("encode resconfig: %v", err)
	}
	if err := os.WriteFile(filepath.Join(installRoot, filepath.FromSlash(voicepack.ResConfigRelPath)), catEnc, 0644); err != nil {
		t.Fatal(err)
	}

	// 默认先装好中文全部语音文件（顶层 + 包条目），方便验证开关与不误删其他语言。
	for _, rel := range langFiles[voicepack.LangZH] {
		full := voicepack.ContentPrefix + rel
		if err := os.WriteFile(filepath.Join(installRoot, filepath.FromSlash(full)), payloads[full], 0644); err != nil {
			t.Fatal(err)
		}
	}

	version, branch := "1.6.8", "PC_160_FHD"
	basePayload := []byte("base-file")
	manifestXML := []byte(fmt.Sprintf(`<ResList version="%s" tag="baseTag"><Res filename="HT/Content/Paks/base.pak" md5="%s" filesize="%d"/><BaseVersion version="%s" tag="ManageResTag">%s</BaseVersion></ResList>`,
		version, md5Hex(basePayload), len(basePayload), version, tagXML.String()))
	listHash := md5Hex(manifestXML)
	zipBytes := preloadSyntheticArchive(t, manifestXML)

	// 写入最小官方本地 config.xml 供 gamelocate/ReadOfficialVersions 识别。
	cfgXML := []byte(fmt.Sprintf(`<config><ResVersion>%s</ResVersion><LocalBranch>%s</LocalBranch><Extra><listHash>%s</listHash></Extra></config>`, version, branch, listHash))
	if err := os.WriteFile(filepath.Join(installRoot, "NTELauncher", "UserData", "Patcher", "PatcherSDK", "config.xml"), cfgXML, 0644); err != nil {
		t.Fatal(err)
	}
	// 放置一个最小的 Patch_Windows.json 供 gamelocate.Inspect 识别分支。
	patchCfgDir := filepath.Join(installRoot, "Client", "WindowsNoEditor", "PatcherConfig")
	_ = os.MkdirAll(patchCfgDir, 0755)
	_ = os.WriteFile(filepath.Join(patchCfgDir, "Patch_Windows.json"), []byte(`{"appId":"1289","branchName":"PC_160_FHD"}`), 0644)
	_ = os.MkdirAll(filepath.Join(installRoot, "Client", "WindowsNoEditor", "HT", "Binaries", "Win64"), 0755)
	pe := make([]byte, 90)
	copy(pe, "MZ")
	binary.LittleEndian.PutUint32(pe[60:64], 64)
	copy(pe[64:68], "PE\x00\x00")
	binary.LittleEndian.PutUint16(pe[68:70], 0x8664)
	binary.LittleEndian.PutUint16(pe[84:86], 2)
	binary.LittleEndian.PutUint16(pe[86:88], 2)
	binary.LittleEndian.PutUint16(pe[88:90], 0x20b)
	_ = os.WriteFile(filepath.Join(installRoot, "Client", "WindowsNoEditor", "HT", "Binaries", "Win64", "HTGame.exe"), pe, 0644)

	if withLocalResList {
		sealed, err := gameres.SealContainer(manifestXML)
		if err != nil {
			t.Fatalf("seal reslist: %v", err)
		}
		if err := os.WriteFile(filepath.Join(installRoot, "NTELauncher", "UserData", "Patcher", "PatcherSDK", "ResList.xml"), sealed, 0644); err != nil {
			t.Fatal(err)
		}
	}

	// 写入合成加密的 GameUserSettings.ini（CRLF、无末尾换行）。
	iniPlain := []string{
		"[Internationalization]",
		"Language=zh-CN",
		"[/Script/HTGame.HTGameUserSettings]",
		"ResolutionSizeX=1920",
		"AudioCulture=zh",
		"bUseVSync=True",
	}
	iniBytes, err := voicepack.EncodeGameUserSettings(iniPlain, "\r\n", false)
	if err != nil {
		t.Fatalf("encode settings: %v", err)
	}
	if err := os.WriteFile(settingsPath, iniBytes, 0644); err != nil {
		t.Fatal(err)
	}

	f := &voiceFixture{
		installRoot:  installRoot,
		stateRoot:    stateRoot,
		settingsPath: settingsPath,
		db:           db,
		payloads:     payloads,
		langFiles:    langFiles,
		pakObjects:   pakObjects,
		entryPaths:   entryPaths,
		manifestXML:  manifestXML,
		listHash:     listHash,
		version:      version,
		branch:       branch,
	}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.hits.Add(1)
		record := func(status int) {
			f.reqMu.Lock()
			f.requests = append(f.requests, voiceHTTPReq{path: r.URL.Path, rng: r.Header.Get("Range"), status: status})
			f.reqMu.Unlock()
		}
		switch r.URL.Path {
		case "/clientRes/PC_160_FHD/Version/Windows/version/1.6.8/config.xml":
			_, _ = w.Write(cfgXML)
			record(http.StatusOK)
		case "/clientRes/PC_160_FHD/Version/Windows/version/1.6.8/ResList.bin.zip":
			_, _ = w.Write(zipBytes)
			record(http.StatusOK)
		default:
			const casPrefix = "/clientRes/PC_160_FHD/Res/"
			if strings.HasPrefix(r.URL.Path, casPrefix) {
				f.resHits.Add(1)
				parts := strings.Split(strings.TrimPrefix(r.URL.Path, casPrefix), "/")
				if len(parts) == 2 {
					if body, ok := byObject[parts[1]]; ok {
						record(serveBytesWithRange(w, r, body))
						return
					}
				}
			}
			http.NotFound(w, r)
			record(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	f.server = srv
	return f
}

func (f *voiceFixture) newBackend() *VoicePackBackend {
	return &VoicePackBackend{
		DB:           f.db,
		StateRoot:    f.stateRoot,
		Client:       f.server.Client(),
		Version:      "test",
		roots:        []string{f.server.URL + "/clientRes"},
		settingsPath: f.settingsPath,
		processes:    func(context.Context) (downloadProcesses, error) { return downloadProcesses{}, nil },
		free:         func(string) (int64, error) { return 10 << 30, nil },
	}
}

func TestVoicePackDownloadCommitSwitchAndCacheReuse(t *testing.T) {
	f := newVoiceFixture(t, false)
	b := f.newBackend()
	ctx := context.Background()

	// 放一个用户手动维护的无关文件，确保提交绝不会删掉它。
	userFile := filepath.Join(f.installRoot, "Client", "WindowsNoEditor", "HT", "Content", "TagPatchPaks", "custom-user.pak")
	if err := os.WriteFile(userFile, []byte("keep-me"), 0644); err != nil {
		t.Fatal(err)
	}

	origSettings, _ := os.ReadFile(f.settingsPath)
	f.resetRequests()
	snap, err := b.Download(ctx, f.installRoot, "ja", true, nil)
	if err != nil {
		t.Fatalf("Download ja: %v", err)
	}
	if snap.CurrentCulture != "ja" || !snap.Items[1].Active {
		t.Fatalf("expected ja active, got culture=%q items=%+v", snap.CurrentCulture, snap.Items)
	}
	// 验证顶层 .pak 和所有 Package/Entry 条目文件内容逐字节匹配。
	for _, rel := range f.langFiles[voicepack.LangJA] {
		full := voicepack.ContentPrefix + rel
		got, rerr := os.ReadFile(filepath.Join(f.installRoot, filepath.FromSlash(full)))
		if rerr != nil || !bytes.Equal(got, f.payloads[full]) {
			t.Fatalf("ja file %s mismatch: got=%q want=%q err=%v", rel, got, f.payloads[full], rerr)
		}
	}
	// 验证 Package/Entry 均经容器 Pak URL + HTTP Range/206 拉取，未请求单个条目独立 CAS URL。
	jaPakObj := f.pakObjects[voicepack.LangJA]
	jaPakURL := fmt.Sprintf("/clientRes/PC_160_FHD/Res/%s/%s", jaPakObj.MD5[:1], jaPakObj.String())
	reqs := f.snapshotRequests()
	var pakRangeHits int
	for _, rq := range reqs {
		if rq.status == http.StatusNotFound {
			t.Fatalf("unexpected 404 request (likely wrong CAS URL for Package/Entry): %+v", rq)
		}
		if rq.path == jaPakURL && rq.rng != "" && rq.status == http.StatusPartialContent {
			pakRangeHits++
		}
	}
	if pakRangeHits != 3 {
		t.Fatalf("expected 3 HTTP 206 Range hits on container pak %s, got %d (reqs=%+v)", jaPakURL, pakRangeHits, reqs)
	}
	// 验证中文与用户自定义文件仍完好。
	if _, err := os.Stat(userFile); err != nil {
		t.Fatalf("user file was removed: %v", err)
	}
	for _, rel := range f.langFiles[voicepack.LangZH] {
		zhPath := voicepack.ContentPrefix + rel
		if got, err := os.ReadFile(filepath.Join(f.installRoot, filepath.FromSlash(zhPath))); err != nil || !bytes.Equal(got, f.payloads[zhPath]) {
			t.Fatalf("zh file %s altered: %v", rel, err)
		}
	}
	// 验证设置文件只修改了 AudioCulture 一行，Language=zh-CN 未变。
	newSettings, _ := os.ReadFile(f.settingsPath)
	doc, err := voicepack.ParseGameUserSettings(newSettings)
	if err != nil || doc.CurrentCulture != "ja" || doc.TextLanguage != "zh-CN" {
		t.Fatalf("settings after switch invalid: doc=%+v err=%v", doc, err)
	}
	if bytes.Equal(origSettings, newSettings) {
		t.Fatal("settings bytes did not change")
	}
	// 验证 Oddward 数据目录下保留了设置备份。
	baks, err := filepath.Glob(filepath.Join(f.stateRoot, "voicepack-backups", "*", "GameUserSettings.ini.bak"))
	if err != nil || len(baks) != 1 {
		t.Fatalf("expected 1 settings backup, got %v (err=%v)", baks, err)
	}
	bakBytes, _ := os.ReadFile(baks[0])
	if !bytes.Equal(bakBytes, origSettings) {
		t.Fatal("backup content mismatch")
	}

	// 再次切换回中文并切到日语，验证零额外 HTTP 请求且不重复下载已安装文件。
	hitsBefore := f.hits.Load()
	bOffline := f.newBackend()
	// 放本地 ResList.xml 验证离线对账。
	sealed, _ := gameres.SealContainer(f.manifestXML)
	_ = os.WriteFile(filepath.Join(f.installRoot, "NTELauncher", "UserData", "Patcher", "PatcherSDK", "ResList.xml"), sealed, 0644)
	if _, err := bOffline.Switch(ctx, f.installRoot, "zh"); err != nil {
		t.Fatalf("Switch zh offline: %v", err)
	}
	if f.hits.Load() != hitsBefore {
		t.Fatalf("expected zero HTTP requests with verified local ResList.xml, got +%d", f.hits.Load()-hitsBefore)
	}
}

func TestVoicePackCommitRollbackRestoresExistingAndDropsNew(t *testing.T) {
	f := newVoiceFixture(t, true)
	b := f.newBackend()
	b.failAfterReplace = 1
	ctx := context.Background()

	// 给日语第一个文件（顶层 .pak）先写入旧版本字节，其余包内条目保持缺失。
	ja1 := filepath.Join(f.installRoot, filepath.FromSlash(voicepack.ContentPrefix+f.langFiles[voicepack.LangJA][0]))
	oldBytes := []byte("old-ja-content-v1")
	if err := os.WriteFile(ja1, oldBytes, 0644); err != nil {
		t.Fatal(err)
	}

	if _, err := b.Download(ctx, f.installRoot, "ja", false, nil); err == nil {
		t.Fatal("expected injected failure")
	}
	got, err := os.ReadFile(ja1)
	if err != nil || !bytes.Equal(got, oldBytes) {
		t.Fatalf("old file not rolled back: got=%q err=%v", got, err)
	}
	for _, rel := range f.langFiles[voicepack.LangJA][1:] {
		p := filepath.Join(f.installRoot, filepath.FromSlash(voicepack.ContentPrefix+rel))
		if _, err := os.Stat(p); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("new file %s should not remain after rollback, err=%v", rel, err)
		}
	}
}

func TestVoicePackCrashRecoveryOnNextLoad(t *testing.T) {
	f := newVoiceFixture(t, true)
	b := f.newBackend()
	ctx := context.Background()

	targetRel := voicepack.ContentPrefix + "TagPatchPaks/pakchunk103-Windows.pak"
	targetFull := filepath.Join(f.installRoot, filepath.FromSlash(targetRel))
	oldData := []byte("orig-en-bytes")
	newData := []byte("partial-new-en-bytes")
	if err := os.WriteFile(targetFull, newData, 0644); err != nil {
		t.Fatal(err)
	}
	backupDir := filepath.Join(downloadWork(f.installRoot), "voicepack-backups", "vp-crash-1")
	if err := os.MkdirAll(backupDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(backupDir, "0000.bak"), oldData, 0600); err != nil {
		t.Fatal(err)
	}
	installKey := mustInstallKey(t, f.installRoot)
	if err := b.saveVoiceTxn(ctx, voiceTxnRecord{
		TxnID:      "vp-crash-1",
		InstallKey: installKey,
		Kind:       "commit",
		Language:   "en",
		Phase:      voiceTxnApplying,
		BackupDir:  backupDir,
		Entries: []voiceTxnEntry{{
			Path:       targetRel,
			TargetMD5:  md5Hex(newData),
			TargetSize: int64(len(newData)),
			Existed:    true,
			BackupName: "0000.bak",
			PrevMD5:    md5Hex(oldData),
			PrevSize:   int64(len(oldData)),
			Applied:    true,
		}},
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := b.Load(ctx, f.installRoot); err != nil {
		t.Fatalf("Load recovery: %v", err)
	}
	restored, err := os.ReadFile(targetFull)
	if err != nil || !bytes.Equal(restored, oldData) {
		t.Fatalf("crash recovery did not restore backup: got=%q err=%v", restored, err)
	}
	unfinished, err := b.listUnfinishedVoiceTxns(ctx, installKey)
	if err != nil || len(unfinished) != 0 {
		t.Fatalf("expected 0 unfinished txns after recovery, got %+v (err=%v)", unfinished, err)
	}
}

func TestVoicePackGuardsRunningProcessLockSpaceAndDeleteList(t *testing.T) {
	f := newVoiceFixture(t, true)
	ctx := context.Background()

	// 1. 游戏运行中拒绝切换与提交。
	bRun := f.newBackend()
	bRun.processes = func(context.Context) (downloadProcesses, error) { return downloadProcesses{game: true}, nil }
	if _, err := bRun.Switch(ctx, f.installRoot, "zh"); !errors.Is(err, voicepack.ErrGameRunning) {
		t.Fatalf("expected ErrGameRunning on Switch, got %v", err)
	}
	if _, err := bRun.Download(ctx, f.installRoot, "ja", false, nil); !errors.Is(err, voicepack.ErrGameRunning) {
		t.Fatalf("expected ErrGameRunning on Download, got %v", err)
	}

	// 2. 跨线程互斥锁占用时拒绝切换（Windows named mutex 对同一线程可重入）。
	b := f.newBackend()
	locked := make(chan struct{})
	release := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		lock, lerr := acquireDownloadMutation(f.installRoot)
		if lerr != nil {
			done <- lerr
			close(locked)
			return
		}
		close(locked)
		<-release
		done <- lock.Close()
	}()
	<-locked
	if _, err := b.Switch(ctx, f.installRoot, "zh"); err == nil {
		close(release)
		<-done
		t.Fatal("expected mutex contention failure")
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatalf("release mutex: %v", err)
	}

	// 2b. gamedl 工作目录锁占用时也拒绝切换。
	workLease, err := acquireDownloadWork(f.installRoot)
	if err != nil {
		t.Fatalf("acquire work lock: %v", err)
	}
	if _, err := b.Switch(ctx, f.installRoot, "zh"); err == nil {
		_ = workLease.Close()
		t.Fatal("expected work lock contention failure")
	}
	_ = workLease.Close()

	// 3. 空间不足拒绝下载。
	bLow := f.newBackend()
	bLow.free = func(string) (int64, error) { return 1024, nil }
	if _, err := bLow.Download(ctx, f.installRoot, "ja", false, nil); err == nil {
		t.Fatal("expected insufficient space error")
	}

	// 4. 目标语言文件不完整拒绝切换。
	if _, err := b.Switch(ctx, f.installRoot, "en"); !errors.Is(err, voicepack.ErrIncompleteFiles) {
		t.Fatalf("expected ErrIncompleteFiles on Switch en, got %v", err)
	}

	// 5. managerestagdelete.data 含目标语言路径时拒绝下载与切换。
	delPath := filepath.Join(f.installRoot, filepath.FromSlash(voicepack.DeleteListRelPath))
	if err := os.WriteFile(delPath, []byte("/TagPatchPaks/pakchunk104-Windows.pak\r\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Download(ctx, f.installRoot, "ko", false, nil); !errors.Is(err, voicepack.ErrDeleteListBlocked) {
		t.Fatalf("expected ErrDeleteListBlocked on ko, got %v", err)
	}
	// 无关语言正常放行。
	if _, err := b.Switch(ctx, f.installRoot, "zh"); err != nil {
		t.Fatalf("unrelated language zh should still switch: %v", err)
	}
}

func TestVoicePackSettingsFailureRestoresOriginalAndCatalogFailClosed(t *testing.T) {
	f := newVoiceFixture(t, true)
	b := f.newBackend()
	ctx := context.Background()

	// 准备日语全部文件（顶层 + 包条目）完整。
	for _, rel := range f.langFiles[voicepack.LangJA] {
		full := voicepack.ContentPrefix + rel
		_ = os.WriteFile(filepath.Join(f.installRoot, filepath.FromSlash(full)), f.payloads[full], 0644)
	}
	origSettings, _ := os.ReadFile(f.settingsPath)
	b.failSettingsWrite = func() error { return errors.New("模拟设置写入失败") }
	if _, err := b.Switch(ctx, f.installRoot, "ja"); err == nil {
		t.Fatal("expected injected settings write error")
	}
	after, _ := os.ReadFile(f.settingsPath)
	if !bytes.Equal(after, origSettings) {
		t.Fatal("original settings bytes not preserved on write failure")
	}

	// 破坏 resconfig.data 后 Load 失败关闭。
	_ = os.WriteFile(filepath.Join(f.installRoot, filepath.FromSlash(voicepack.ResConfigRelPath)), []byte("corrupted"), 0644)
	snap, err := b.Load(ctx, f.installRoot)
	if !errors.Is(err, voicepack.ErrCatalogMalformed) || snap.CatalogError == "" {
		t.Fatalf("expected catalog fail-closed, snap=%+v err=%v", snap, err)
	}
}

func TestVoicePackBlobCacheReuseSkipsHTTP(t *testing.T) {
	f := newVoiceFixture(t, true)
	b := f.newBackend()
	ctx := context.Background()

	// 预先将英语语音包（顶层 + 包条目）的全部目标对象写入 .oddward/cache/blobs，验证直接复用缓存而不发 HTTP 请求。
	blobDir := filepath.Join(downloadWork(f.installRoot), "cache", "blobs")
	if err := os.MkdirAll(blobDir, 0700); err != nil {
		t.Fatal(err)
	}
	for _, rel := range f.langFiles[voicepack.LangEN] {
		data := f.payloads[voicepack.ContentPrefix+rel]
		name := fmt.Sprintf("%s.%d", md5Hex(data), len(data))
		if err := os.WriteFile(filepath.Join(blobDir, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	hitsBefore := f.hits.Load()
	snap, err := b.Download(ctx, f.installRoot, "en", true, nil)
	if err != nil {
		t.Fatalf("Download en with cache: %v", err)
	}
	if f.hits.Load() != hitsBefore {
		t.Fatalf("expected 0 HTTP hits when blobs are cached, got +%d", f.hits.Load()-hitsBefore)
	}
	if snap.CurrentCulture != "en" || !snap.Items[2].Active {
		t.Fatalf("expected en active, got culture=%q items=%+v", snap.CurrentCulture, snap.Items)
	}
}

func TestVoicePackSpacePreflightUsesDoubleDownloadPeak(t *testing.T) {
	f := newVoiceFixture(t, true)
	ctx := context.Background()

	// 先在日语顶层文件放入旧字节，使 maxExistingReplace > 0。
	oldBytes := []byte("old-ja-size-1234567890")
	ja0 := filepath.Join(f.installRoot, filepath.FromSlash(voicepack.ContentPrefix+f.langFiles[voicepack.LangJA][0]))
	if err := os.WriteFile(ja0, oldBytes, 0644); err != nil {
		t.Fatal(err)
	}

	var downloadBytes, largest int64
	for _, rel := range f.langFiles[voicepack.LangJA] {
		sz := int64(len(f.payloads[voicepack.ContentPrefix+rel]))
		downloadBytes += sz
		if sz > largest {
			largest = sz
		}
	}
	maxExistingReplace := int64(len(oldBytes))
	oldPeak := downloadBytes + maxExistingReplace + largest
	correctPeak := 2*downloadBytes + maxExistingReplace + largest

	// 将假可用空间设在旧估算 + 余量 与 正确峰值 + 余量 之间，必须提前拒绝下载且零 /Res/ 请求。
	freeBetween := oldPeak + voiceMinSpaceMargin + 1
	if freeBetween >= correctPeak+voiceMinSpaceMargin {
		t.Fatalf("fixture too small for gap test: old=%d correct=%d", oldPeak, correctPeak)
	}
	b := f.newBackend()
	b.free = func(string) (int64, error) { return freeBetween, nil }
	resBefore := f.resHits.Load()
	if _, err := b.Download(ctx, f.installRoot, "ja", false, nil); !errors.Is(err, gameinstall.ErrNoSpace) {
		t.Fatalf("expected ErrNoSpace for free=%d (oldReq=%d newReq=%d), got %v", freeBetween, oldPeak+voiceMinSpaceMargin, correctPeak+voiceMinSpaceMargin, err)
	}
	if f.resHits.Load() != resBefore {
		t.Fatalf("expected 0 /Res/ HTTP requests on space rejection, got +%d", f.resHits.Load()-resBefore)
	}
}

// 在扫描确认文件存在后、打开句柄前，同步执行另一次加载的回滚。
type voiceScanDuringRollback struct {
	*os.Root
	rollback func()
}

func (r voiceScanDuringRollback) Open(name string) (*os.File, error) {
	r.rollback()
	return r.Root.Open(name)
}

func TestVoicePackLoadDoesNotRollbackWhileLocked(t *testing.T) {
	seedPending := func(t *testing.T, f *voiceFixture, b *VoicePackBackend, txnID string) (existingFull, newFull, backupDir string, oldData, newData []byte) {
		t.Helper()
		ctx := context.Background()
		existingRel := voicepack.ContentPrefix + f.langFiles[voicepack.LangEN][0]
		newRel := voicepack.ContentPrefix + f.langFiles[voicepack.LangEN][1]
		existingFull = filepath.Join(f.installRoot, filepath.FromSlash(existingRel))
		newFull = filepath.Join(f.installRoot, filepath.FromSlash(newRel))
		oldData = []byte("orig-en-bytes")
		newData = []byte("partial-new-en-bytes")
		if err := os.WriteFile(existingFull, newData, 0644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(newFull, newData, 0644); err != nil {
			t.Fatal(err)
		}
		backupDir = filepath.Join(downloadWork(f.installRoot), "voicepack-backups", txnID)
		if err := os.MkdirAll(backupDir, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(backupDir, "0000.bak"), oldData, 0600); err != nil {
			t.Fatal(err)
		}
		installKey := mustInstallKey(t, f.installRoot)
		if err := b.saveVoiceTxn(ctx, voiceTxnRecord{
			TxnID:      txnID,
			InstallKey: installKey,
			Kind:       "commit",
			Language:   "en",
			Phase:      voiceTxnApplying,
			BackupDir:  backupDir,
			Entries: []voiceTxnEntry{
				{
					Path:       existingRel,
					TargetMD5:  md5Hex(newData),
					TargetSize: int64(len(newData)),
					Existed:    true,
					BackupName: "0000.bak",
					PrevMD5:    md5Hex(oldData),
					PrevSize:   int64(len(oldData)),
					Applied:    true,
				},
				{
					Path:       newRel,
					TargetMD5:  md5Hex(newData),
					TargetSize: int64(len(newData)),
					Existed:    false,
					Applied:    true,
				},
			},
		}); err != nil {
			t.Fatal(err)
		}
		return existingFull, newFull, backupDir, oldData, newData
	}

	assertUnmodified := func(t *testing.T, f *voiceFixture, b *VoicePackBackend, existingFull, newFull, backupDir string, newData []byte) {
		t.Helper()
		if got, err := os.ReadFile(existingFull); err != nil || !bytes.Equal(got, newData) {
			t.Fatalf("existing file modified while locked: got=%q err=%v", got, err)
		}
		if got, err := os.ReadFile(newFull); err != nil || !bytes.Equal(got, newData) {
			t.Fatalf("new file modified while locked: got=%q err=%v", got, err)
		}
		if _, err := os.Stat(backupDir); err != nil {
			t.Fatalf("backup dir removed while locked: %v", err)
		}
		pending, err := b.listUnfinishedVoiceTxns(context.Background(), mustInstallKey(t, f.installRoot))
		if err != nil || len(pending) != 1 {
			t.Fatalf("expected pending txn to remain untouched while locked, got %+v err=%v", pending, err)
		}
	}

	t.Run("mutation_lock_held", func(t *testing.T) {
		f := newVoiceFixture(t, true)
		b := f.newBackend()
		ctx := context.Background()
		existingFull, newFull, backupDir, oldData, newData := seedPending(t, f, b, "vp-lock-mut")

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
		if err != nil {
			close(release)
			<-done
			t.Fatalf("Load returned error instead of RecoveryError snapshot: %v", err)
		}
		if snap.RecoveryError == "" {
			close(release)
			<-done
			t.Fatal("expected non-empty RecoveryError when mutation lock is held")
		}
		assertUnmodified(t, f, b, existingFull, newFull, backupDir, newData)

		// 锁持有期间 Download 也必须拒绝继续，不触碰网络或文件。
		resBefore := f.resHits.Load()
		if _, derr := b.Download(ctx, f.installRoot, "ja", false, nil); !errors.Is(derr, voicepack.ErrRecoveryRequired) {
			close(release)
			<-done
			t.Fatalf("expected ErrRecoveryRequired on Download while locked, got %v", derr)
		}
		if f.resHits.Load() != resBefore {
			close(release)
			<-done
			t.Fatal("Download should not hit /Res/ while recovery lock is busy")
		}

		close(release)
		if err := <-done; err != nil {
			t.Fatalf("release mutation lock: %v", err)
		}

		// 释放锁后再次 Load 必须正常恢复。
		snapAfter, err := b.Load(ctx, f.installRoot)
		if err != nil || snapAfter.RecoveryError != "" {
			t.Fatalf("Load after unlock failed: snap=%+v err=%v", snapAfter, err)
		}
		if got, err := os.ReadFile(existingFull); err != nil || !bytes.Equal(got, oldData) {
			t.Fatalf("expected restored old bytes after unlock, got=%q err=%v", got, err)
		}
		if _, err := os.Stat(newFull); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("expected new file deleted after unlock, err=%v", err)
		}
	})

	t.Run("work_lock_held", func(t *testing.T) {
		f := newVoiceFixture(t, true)
		b := f.newBackend()
		ctx := context.Background()
		existingFull, newFull, backupDir, oldData, newData := seedPending(t, f, b, "vp-lock-work")

		workLease, err := acquireDownloadWork(f.installRoot)
		if err != nil {
			t.Fatalf("acquire work lock: %v", err)
		}
		snap, err := b.Load(ctx, f.installRoot)
		if err != nil {
			_ = workLease.Close()
			t.Fatalf("Load returned error instead of RecoveryError snapshot: %v", err)
		}
		if snap.RecoveryError == "" {
			_ = workLease.Close()
			t.Fatal("expected non-empty RecoveryError when work lock is held")
		}
		assertUnmodified(t, f, b, existingFull, newFull, backupDir, newData)

		if err := workLease.Close(); err != nil {
			t.Fatalf("release work lock: %v", err)
		}
		// 释放锁后 Switch 在持锁路径内完成恢复并正常切换到已安装的中文。
		snapSwitch, err := b.Switch(ctx, f.installRoot, "zh")
		if err != nil || snapSwitch.RecoveryError != "" {
			t.Fatalf("Switch after unlock failed: snap=%+v err=%v", snapSwitch, err)
		}
		if got, err := os.ReadFile(existingFull); err != nil || !bytes.Equal(got, oldData) {
			t.Fatalf("expected restored old bytes after Switch recovery, got=%q err=%v", got, err)
		}
		if _, err := os.Stat(newFull); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("expected new file deleted after Switch recovery, err=%v", err)
		}
	})

	t.Run("rollback_between_stat_and_open", func(t *testing.T) {
		f := newVoiceFixture(t, true)
		b := f.newBackend()
		seedPending(t, f, b, "vp-stat-open")
		root, err := os.OpenRoot(f.installRoot)
		if err != nil {
			t.Fatal(err)
		}
		defer root.Close()
		rel := voicepack.ContentPrefix + f.langFiles[voicepack.LangEN][1]
		key := strings.ToUpper(rel)
		cat := voicepack.Catalog{Languages: map[voicepack.Language]voicepack.LanguageCatalog{
			voicepack.LangEN: {Resources: []voicepack.ResourceEntry{{Files: []string{rel}}}},
		}}
		stamps := map[string]voiceFileStamp{key: {}}
		recovered := false
		reader := voiceScanDuringRollback{Root: root, rollback: func() {
			snap, err := b.Load(t.Context(), f.installRoot)
			if err != nil || snap.RecoveryError != "" {
				t.Fatalf("语音包回滚失败：%v %s", err, snap.RecoveryError)
			}
			recovered = true
		}}
		local, err := scanVoiceLocalStateWithStamps(reader, cat, voicepack.LangEN, stamps, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		if !recovered || len(local.Files) != 0 || len(stamps) != 0 {
			t.Fatalf("回滚后仍有文件或指纹：recovered=%t files=%v stamps=%v", recovered, local.Files, stamps)
		}
	})

	t.Run("concurrent_loads", func(t *testing.T) {
		f := newVoiceFixture(t, true)
		b := f.newBackend()
		ctx := context.Background()
		existingFull, newFull, _, oldData, _ := seedPending(t, f, b, "vp-lock-conc")

		var wg sync.WaitGroup
		errs := make(chan error, 6)
		for range 6 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				_, err := b.Load(ctx, f.installRoot)
				errs <- err
			}()
		}
		wg.Wait()
		close(errs)
		for err := range errs {
			if err != nil {
				t.Fatalf("concurrent Load error: %v", err)
			}
		}
		if got, err := os.ReadFile(existingFull); err != nil || !bytes.Equal(got, oldData) {
			t.Fatalf("expected restored old bytes after concurrent loads, got=%q err=%v", got, err)
		}
		if _, err := os.Stat(newFull); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("expected new file deleted after concurrent loads, err=%v", err)
		}
		if pending, err := b.listUnfinishedVoiceTxns(ctx, mustInstallKey(t, f.installRoot)); err != nil || len(pending) != 0 {
			t.Fatalf("expected 0 unfinished txns after concurrent loads, got %+v err=%v", pending, err)
		}
	})
}

func TestVoicePackCommitPersistsAppliedBeforeReplace(t *testing.T) {
	prepareCommit := func(t *testing.T, f *voiceFixture, b *VoicePackBackend) (voiceContext, voicepack.LanguagePlan, map[string]string, string, string, []byte) {
		t.Helper()
		ctx := context.Background()
		vc, err := b.inspectLocalInputs(ctx, f.installRoot, voiceRecoveryReadOnly)
		if err != nil {
			t.Fatalf("inspectLocalInputs: %v", err)
		}
		// 第 0 个文件（顶层 .pak）先写入旧字节（Existed=true），第 1 个文件（Package/Entry .sig）保持缺失（Existed=false）。
		existingRel := voicepack.ContentPrefix + f.langFiles[voicepack.LangJA][0]
		newRel := voicepack.ContentPrefix + f.langFiles[voicepack.LangJA][1]
		existingFull := filepath.Join(f.installRoot, filepath.FromSlash(existingRel))
		newFull := filepath.Join(f.installRoot, filepath.FromSlash(newRel))
		oldBytes := []byte("old-ja-before-commit")
		if err := os.WriteFile(existingFull, oldBytes, 0644); err != nil {
			t.Fatal(err)
		}
		installRoot, err := os.OpenRoot(vc.root)
		if err != nil {
			t.Fatal(err)
		}
		defer installRoot.Close()
		localState, err := scanVoiceLocalState(installRoot, vc.catalog, voicepack.LangJA)
		if err != nil {
			t.Fatal(err)
		}
		plan, err := voicepack.BuildPlan(vc.catalog, vc.manifest, voicepack.LangJA, vc.deleteList, localState)
		if err != nil {
			t.Fatal(err)
		}
		blobDir := t.TempDir()
		blobPaths := make(map[string]string, len(plan.Files))
		for i, spec := range plan.Files {
			data := f.payloads[spec.Path]
			bp := filepath.Join(blobDir, fmt.Sprintf("blob-%d", i))
			if err := os.WriteFile(bp, data, 0600); err != nil {
				t.Fatal(err)
			}
			blobPaths[spec.Path] = bp
		}
		return vc, plan, blobPaths, existingFull, newFull, oldBytes
	}

	t.Run("crash_after_applied_before_replace_existing", func(t *testing.T) {
		f := newVoiceFixture(t, true)
		b := f.newBackend()
		ctx := context.Background()
		vc, plan, blobPaths, existingFull, _, oldBytes := prepareCommit(t, f, b)

		var sawApplied, sawBackup bool
		b.beforeReplace = func(index int) error {
			if index != 0 {
				return nil
			}
			pending, err := b.listUnfinishedVoiceTxns(ctx, vc.installKey)
			if err != nil || len(pending) != 1 {
				return fmt.Errorf("unexpected pending txns: %+v err=%v", pending, err)
			}
			e := pending[0].Entries[0]
			sawApplied = e.Applied && e.Existed && e.BackupName != ""
			if sawApplied {
				bak, rerr := os.ReadFile(filepath.Join(pending[0].BackupDir, e.BackupName))
				sawBackup = rerr == nil && bytes.Equal(bak, oldBytes)
			}
			return errors.New("模拟 Applied 落盘后、替换前崩溃")
		}
		if err := b.commitVoiceFiles(ctx, vc, voicepack.LangJA, plan, blobPaths, ""); err == nil {
			t.Fatal("expected simulated crash error")
		}
		if !sawApplied || !sawBackup {
			t.Fatalf("expected Applied=true and verified backup persisted before replace, applied=%v backup=%v", sawApplied, sawBackup)
		}
		// 替换尚未发生，原文件仍为旧字节。
		if got, err := os.ReadFile(existingFull); err != nil || !bytes.Equal(got, oldBytes) {
			t.Fatalf("existing file changed before replace: got=%q err=%v", got, err)
		}
		// 下次 Load 必须安全完成回滚并保留旧内容。
		snap, err := b.Load(ctx, f.installRoot)
		if err != nil || snap.RecoveryError != "" {
			t.Fatalf("Load recovery failed: snap=%+v err=%v", snap, err)
		}
		if got, err := os.ReadFile(existingFull); err != nil || !bytes.Equal(got, oldBytes) {
			t.Fatalf("existing file altered after recovery: got=%q err=%v", got, err)
		}
		if pending, err := b.listUnfinishedVoiceTxns(ctx, vc.installKey); err != nil || len(pending) != 0 {
			t.Fatalf("expected 0 unfinished txns after recovery, got %+v err=%v", pending, err)
		}
	})

	t.Run("crash_after_applied_before_replace_new_keeps_unrelated_user_file", func(t *testing.T) {
		f := newVoiceFixture(t, true)
		b := f.newBackend()
		ctx := context.Background()
		vc, plan, blobPaths, _, newFull, _ := prepareCommit(t, f, b)

		var sawApplied bool
		b.beforeReplace = func(index int) error {
			if index != 1 {
				return nil
			}
			pending, err := b.listUnfinishedVoiceTxns(ctx, vc.installKey)
			if err != nil || len(pending) != 1 {
				return fmt.Errorf("unexpected pending txns: %+v err=%v", pending, err)
			}
			e := pending[0].Entries[1]
			sawApplied = e.Applied && !e.Existed
			return errors.New("模拟新建文件 Applied 落盘后、写入前崩溃")
		}
		if err := b.commitVoiceFiles(ctx, vc, voicepack.LangJA, plan, blobPaths, ""); err == nil {
			t.Fatal("expected simulated crash error")
		}
		if !sawApplied {
			t.Fatal("expected Applied=true persisted before creating new file")
		}
		// 放置内容不同的用户文件，恢复不得误删。
		userBytes := []byte("unrelated-user-file-keep-me")
		if err := os.WriteFile(newFull, userBytes, 0644); err != nil {
			t.Fatal(err)
		}
		snap, err := b.Load(ctx, f.installRoot)
		if err != nil || snap.RecoveryError != "" {
			t.Fatalf("Load recovery failed: snap=%+v err=%v", snap, err)
		}
		if got, err := os.ReadFile(newFull); err != nil || !bytes.Equal(got, userBytes) {
			t.Fatalf("recovery wrongly modified/removed unrelated user file: got=%q err=%v", got, err)
		}
		if pending, err := b.listUnfinishedVoiceTxns(ctx, vc.installKey); err != nil || len(pending) != 0 {
			t.Fatalf("expected 0 unfinished txns after recovery, got %+v err=%v", pending, err)
		}
	})

	t.Run("crash_after_replace_before_subsequent_save", func(t *testing.T) {
		f := newVoiceFixture(t, true)
		b := f.newBackend()
		ctx := context.Background()
		vc, plan, blobPaths, existingFull, newFull, oldBytes := prepareCommit(t, f, b)

		b.afterReplaceCrash = 2
		if err := b.commitVoiceFiles(ctx, vc, voicepack.LangJA, plan, blobPaths, ""); err == nil {
			t.Fatal("expected simulated post-replace crash")
		}
		// 确认事务仍停在 applying，且两个文件在盘上确实已写入新字节。
		pending, err := b.listUnfinishedVoiceTxns(ctx, vc.installKey)
		if err != nil || len(pending) != 1 || pending[0].Phase != voiceTxnApplying {
			t.Fatalf("expected applying txn left after crash, got %+v err=%v", pending, err)
		}
		if !pending[0].Entries[0].Applied || !pending[0].Entries[1].Applied {
			t.Fatalf("expected Applied=true on both replaced entries, got %+v", pending[0].Entries)
		}
		wantNew0 := f.payloads[voicepack.ContentPrefix+f.langFiles[voicepack.LangJA][0]]
		wantNew1 := f.payloads[voicepack.ContentPrefix+f.langFiles[voicepack.LangJA][1]]
		if got, rerr := os.ReadFile(existingFull); rerr != nil || !bytes.Equal(got, wantNew0) {
			t.Fatalf("expected entry 0 replaced before crash, got=%q err=%v", got, rerr)
		}
		if got, rerr := os.ReadFile(newFull); rerr != nil || !bytes.Equal(got, wantNew1) {
			t.Fatalf("expected entry 1 created before crash, got=%q err=%v", got, rerr)
		}

		// 下次 Load 必须恢复旧文件并删除匹配目标哈希的新建文件。
		snap, err := b.Load(ctx, f.installRoot)
		if err != nil || snap.RecoveryError != "" {
			t.Fatalf("Load recovery failed: snap=%+v err=%v", snap, err)
		}
		if got, err := os.ReadFile(existingFull); err != nil || !bytes.Equal(got, oldBytes) {
			t.Fatalf("existing file not restored after post-replace crash: got=%q err=%v", got, err)
		}
		if _, err := os.Stat(newFull); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("new file not deleted after post-replace crash, err=%v", err)
		}
		if pending, err := b.listUnfinishedVoiceTxns(ctx, vc.installKey); err != nil || len(pending) != 0 {
			t.Fatalf("expected 0 unfinished txns after recovery, got %+v err=%v", pending, err)
		}
	})
}

func TestVoicePackRangeIgnored200AndCorruptEntryRejected(t *testing.T) {
	t.Run("range_ignored_returns_200", func(t *testing.T) {
		f := newVoiceFixture(t, true)
		jaPakObj := f.pakObjects[voicepack.LangJA]
		jaPakURL := fmt.Sprintf("/clientRes/PC_160_FHD/Res/%s/%s", jaPakObj.MD5[:1], jaPakObj.String())
		// 替换服务 handler：对容器 Pak 忽略 Range 并直接返回 200 整包，gamedl 必须失败关闭。
		origSrv := f.server
		badSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == jaPakURL {
				w.Header().Set("Content-Type", "application/octet-stream")
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte("wrong-full-container-body"))
				return
			}
			origSrv.Config.Handler.ServeHTTP(w, r)
		}))
		defer badSrv.Close()
		b := f.newBackend()
		b.Client = badSrv.Client()
		b.roots = []string{badSrv.URL + "/clientRes"}
		origSettings, _ := os.ReadFile(f.settingsPath)
		if _, err := b.Download(context.Background(), f.installRoot, "ja", true, nil); err == nil {
			t.Fatal("expected error when server ignores Range and returns 200 for SourcePakRange")
		}
		for _, rel := range f.langFiles[voicepack.LangJA] {
			p := filepath.Join(f.installRoot, filepath.FromSlash(voicepack.ContentPrefix+rel))
			if _, err := os.Stat(p); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("target file %s should not be installed on range mismatch, err=%v", rel, err)
			}
		}
		if after, _ := os.ReadFile(f.settingsPath); !bytes.Equal(after, origSettings) {
			t.Fatal("settings altered after failed range download")
		}
	})

	t.Run("corrupt_entry_bytes_in_206", func(t *testing.T) {
		f := newVoiceFixture(t, true)
		jaPakObj := f.pakObjects[voicepack.LangJA]
		jaPakURL := fmt.Sprintf("/clientRes/PC_160_FHD/Res/%s/%s", jaPakObj.MD5[:1], jaPakObj.String())
		origSrv := f.server
		badSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == jaPakURL {
				// 返回合法 206 头与正确长度，但内容被篡改。
				rng := r.Header.Get("Range")
				spec, ok := strings.CutPrefix(rng, "bytes=")
				if ok {
					parts := strings.SplitN(spec, "-", 2)
					start, _ := strconv.ParseInt(parts[0], 10, 64)
					end, _ := strconv.ParseInt(parts[1], 10, 64)
					corrupt := bytes.Repeat([]byte("X"), int(end-start+1))
					w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, jaPakObj.Size))
					w.Header().Set("Content-Length", strconv.Itoa(len(corrupt)))
					w.WriteHeader(http.StatusPartialContent)
					_, _ = w.Write(corrupt)
					return
				}
			}
			origSrv.Config.Handler.ServeHTTP(w, r)
		}))
		defer badSrv.Close()
		b := f.newBackend()
		b.Client = badSrv.Client()
		b.roots = []string{badSrv.URL + "/clientRes"}
		if _, err := b.Download(context.Background(), f.installRoot, "ja", true, nil); err == nil {
			t.Fatal("expected MD5 error for corrupted 206 entry bytes")
		}
		for _, rel := range f.langFiles[voicepack.LangJA] {
			p := filepath.Join(f.installRoot, filepath.FromSlash(voicepack.ContentPrefix+rel))
			if _, err := os.Stat(p); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("target file %s should not be installed on corrupt entry, err=%v", rel, err)
			}
		}
	})
}

func TestVoicePackRealScale224FilesEndToEnd(t *testing.T) {
	base := t.TempDir()
	installRoot := filepath.Join(base, "game")
	stateRoot := filepath.Join(base, "oddward-state")
	settingsPath := filepath.Join(base, "ht-saved", "Config", "Windows", "GameUserSettings.ini")
	for _, dir := range []string{
		filepath.Join(installRoot, "Client", "WindowsNoEditor", "HT", "Content", "PatchPaks"),
		filepath.Join(installRoot, "Client", "WindowsNoEditor", "HT", "Content", "Paks"),
		filepath.Join(installRoot, "Client", "WindowsNoEditor", "HT", "Content", "TagPatchPaks"),
		filepath.Join(installRoot, "NTELauncher", "UserData", "Patcher", "PatcherSDK"),
		filepath.Join(installRoot, "Client", "WindowsNoEditor", "PatcherConfig"),
		filepath.Join(installRoot, "Client", "WindowsNoEditor", "HT", "Binaries", "Win64"),
		filepath.Dir(settingsPath),
		stateRoot,
	} {
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
	}
	db, err := database.Open(context.Background(), database.Options{Path: filepath.Join(stateRoot, database.FileName), NoBackup: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })

	// 严格复刻 1.6.8 的 224 文件分布：101=4+52, 102=4+52, 103=5+51, 104=6+50。
	specs := []struct {
		lang     voicepack.Language
		id, name string
		num      string
		resCnt   int
		entryCnt int
	}{
		{voicepack.LangZH, "SoundPermanent_101", "zh_base", "101", 4, 52},
		{voicepack.LangJA, "SoundPermanent_102", "jp_base", "102", 4, 52},
		{voicepack.LangEN, "SoundPermanent_103", "en_base", "103", 5, 51},
		{voicepack.LangKO, "SoundPermanent_104", "kr_base", "104", 6, 50},
	}
	var resources []any
	payloads := map[string][]byte{}
	byObject := map[string][]byte{}
	langAll := map[voicepack.Language][]string{}
	var tagXML strings.Builder
	totalRes, totalEntry := 0, 0
	jaPakURLs := map[string]bool{}
	for _, sp := range specs {
		var files []string
		for i := range sp.resCnt {
			rel := fmt.Sprintf("TagPatchPaks/pakchunk%s_%d-Windows.pak", sp.num, i)
			files = append(files, rel)
			data := []byte(fmt.Sprintf("res-%s-%d-body", sp.num, i))
			full := voicepack.ContentPrefix + rel
			payloads[full] = data
			digest := md5Hex(data)
			byObject[fmt.Sprintf("%s.%d", digest, len(data))] = data
			fmt.Fprintf(&tagXML, `<Res filename="HT/Content/%s" md5="%s" filesize="%d"/>`, rel, digest, len(data))
			totalRes++
		}
		// 分成 2 个容器 Pak，模拟多容器混排。
		for pIdx := range 2 {
			start := pIdx * (sp.entryCnt / 2)
			end := (pIdx + 1) * (sp.entryCnt / 2)
			if pIdx == 1 {
				end = sp.entryCnt
			}
			var buf bytes.Buffer
			var eXML strings.Builder
			buf.WriteString("HDR-")
			for i := start; i < end; i++ {
				ext := ".ucas"
				if i%3 == 0 {
					ext = ".sig"
				} else if i%3 == 1 {
					ext = ".utoc"
				}
				rel := fmt.Sprintf("TagPatchPaks/pakchunk%s_%d-Windows%s", sp.num, i, ext)
				files = append(files, rel)
				data := []byte(fmt.Sprintf("entry-%s-%d-%s", sp.num, i, ext))
				full := voicepack.ContentPrefix + rel
				payloads[full] = data
				buf.WriteString("|")
				off := int64(buf.Len())
				buf.Write(data)
				fmt.Fprintf(&eXML, `<Entry name="HT/Content/%s" offset="%d" size="%d" md5="%s"/>`, rel, off, len(data), md5Hex(data))
				totalEntry++
			}
			buf.WriteString("-END")
			cBytes := buf.Bytes()
			cObj := gameres.Object{MD5: md5Hex(cBytes), Size: int64(len(cBytes))}
			byObject[cObj.String()] = cBytes
			if sp.lang == voicepack.LangJA {
				jaPakURLs[fmt.Sprintf("/clientRes/PC_160_FHD/Res/%s/%s", cObj.MD5[:1], cObj.String())] = true
			}
			fmt.Fprintf(&tagXML, `<Package><Pak md5="%s" filesize="%d">%s</Pak></Package>`, cObj.MD5, cObj.Size, eXML.String())
		}
		langAll[sp.lang] = files
		resources = append(resources, map[string]any{
			"id":    sp.id,
			"name":  sp.name,
			"files": map[string]any{"Windows": files},
		})
	}
	if totalRes != 19 || totalEntry != 205 {
		t.Fatalf("unexpected fixture counts: res=%d entry=%d", totalRes, totalEntry)
	}
	catJSON, _ := json.Marshal(map[string]any{"resources": resources})
	catEnc, err := voicepack.EncodeResConfig(catJSON)
	if err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(installRoot, filepath.FromSlash(voicepack.ResConfigRelPath)), catEnc, 0644)
	for _, rel := range langAll[voicepack.LangZH] {
		full := voicepack.ContentPrefix + rel
		_ = os.WriteFile(filepath.Join(installRoot, filepath.FromSlash(full)), payloads[full], 0644)
	}
	basePayload := []byte("base")
	manifestXML := []byte(fmt.Sprintf(`<ResList version="1.6.8" tag="baseTag"><Res filename="HT/Content/Paks/base.pak" md5="%s" filesize="%d"/><BaseVersion version="1.6.8" tag="ManageResTag">%s</BaseVersion></ResList>`,
		md5Hex(basePayload), len(basePayload), tagXML.String()))
	listHash := md5Hex(manifestXML)
	cfgXML := []byte(fmt.Sprintf(`<config><ResVersion>1.6.8</ResVersion><LocalBranch>PC_160_FHD</LocalBranch><Extra><listHash>%s</listHash></Extra></config>`, listHash))
	_ = os.WriteFile(filepath.Join(installRoot, "NTELauncher", "UserData", "Patcher", "PatcherSDK", "config.xml"), cfgXML, 0644)
	sealed, err := gameres.SealContainer(manifestXML)
	if err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(installRoot, "NTELauncher", "UserData", "Patcher", "PatcherSDK", "ResList.xml"), sealed, 0644)
	_ = os.WriteFile(filepath.Join(installRoot, "Client", "WindowsNoEditor", "PatcherConfig", "Patch_Windows.json"), []byte(`{"appId":"1289","branchName":"PC_160_FHD"}`), 0644)
	pe := make([]byte, 90)
	copy(pe, "MZ")
	binary.LittleEndian.PutUint32(pe[60:64], 64)
	copy(pe[64:68], "PE\x00\x00")
	binary.LittleEndian.PutUint16(pe[68:70], 0x8664)
	binary.LittleEndian.PutUint16(pe[84:86], 2)
	binary.LittleEndian.PutUint16(pe[86:88], 2)
	binary.LittleEndian.PutUint16(pe[88:90], 0x20b)
	_ = os.WriteFile(filepath.Join(installRoot, "Client", "WindowsNoEditor", "HT", "Binaries", "Win64", "HTGame.exe"), pe, 0644)
	iniBytes, _ := voicepack.EncodeGameUserSettings([]string{
		"[Internationalization]",
		"Language=zh-CN",
		"[/Script/HTGame.HTGameUserSettings]",
		"AudioCulture=zh",
	}, "\r\n", true)
	_ = os.WriteFile(settingsPath, iniBytes, 0644)

	var pakRange206, resRange206, notFound atomic.Int64
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		const prefix = "/clientRes/PC_160_FHD/Res/"
		if strings.HasPrefix(r.URL.Path, prefix) {
			parts := strings.Split(strings.TrimPrefix(r.URL.Path, prefix), "/")
			if len(parts) == 2 {
				if body, ok := byObject[parts[1]]; ok {
					st := serveBytesWithRange(w, r, body)
					if st == http.StatusPartialContent {
						if jaPakURLs[r.URL.Path] {
							pakRange206.Add(1)
						} else {
							resRange206.Add(1)
						}
					}
					return
				}
			}
		}
		notFound.Add(1)
		http.NotFound(w, r)
	}))
	defer srv.Close()

	b := &VoicePackBackend{
		DB:           db,
		StateRoot:    stateRoot,
		Client:       srv.Client(),
		Version:      "test",
		roots:        []string{srv.URL + "/clientRes"},
		settingsPath: settingsPath,
		processes:    func(context.Context) (downloadProcesses, error) { return downloadProcesses{}, nil },
		free:         func(string) (int64, error) { return 10 << 30, nil },
	}
	snap, err := b.Download(context.Background(), installRoot, "ja", true, nil)
	if err != nil {
		t.Fatalf("Download 56-file ja failed: %v", err)
	}
	if snap.CurrentCulture != "ja" || !snap.Items[1].Active {
		t.Fatalf("expected ja active, got %q", snap.CurrentCulture)
	}
	if notFound.Load() != 0 {
		t.Fatalf("unexpected 404 requests: %d", notFound.Load())
	}
	if pakRange206.Load() != 52 || resRange206.Load() != 4 {
		t.Fatalf("expected 52 container-pak 206 hits + 4 top-level-res 206 hits, got pak=%d res=%d", pakRange206.Load(), resRange206.Load())
	}
	for _, rel := range langAll[voicepack.LangJA] {
		full := voicepack.ContentPrefix + rel
		got, rerr := os.ReadFile(filepath.Join(installRoot, filepath.FromSlash(full)))
		if rerr != nil || !bytes.Equal(got, payloads[full]) {
			t.Fatalf("ja file %s mismatch: err=%v", rel, rerr)
		}
	}
}

func TestVoicePackSwitchTxnRecoveryGameRunningAndFailedTxn(t *testing.T) {
	t.Run("switch_txn_locked_then_recovered", func(t *testing.T) {
		f := newVoiceFixture(t, true)
		b := f.newBackend()
		ctx := context.Background()
		origSettings, _ := os.ReadFile(f.settingsPath)
		altered, _ := voicepack.EncodeGameUserSettings([]string{
			"[Internationalization]",
			"Language=zh-CN",
			"[/Script/HTGame.HTGameUserSettings]",
			"AudioCulture=en",
		}, "\r\n", false)
		if err := os.WriteFile(f.settingsPath, altered, 0644); err != nil {
			t.Fatal(err)
		}
		bakDir := filepath.Join(f.stateRoot, "voicepack-backups", "vp-switch-crash")
		if err := os.MkdirAll(bakDir, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(bakDir, "GameUserSettings.ini.bak"), origSettings, 0600); err != nil {
			t.Fatal(err)
		}
		installKey := mustInstallKey(t, f.installRoot)
		if err := b.saveVoiceTxn(ctx, voiceTxnRecord{
			TxnID:        "vp-switch-crash",
			InstallKey:   installKey,
			Kind:         "switch",
			Language:     "en",
			Phase:        voiceTxnApplying,
			BackupDir:    bakDir,
			SettingsPath: f.settingsPath,
		}); err != nil {
			t.Fatal(err)
		}
		// 持有 mutation 锁期间 Load 不得回滚设置文件。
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
		if err != nil || snap.RecoveryError == "" {
			close(release)
			<-done
			t.Fatalf("expected RecoveryError under lock, snap=%+v err=%v", snap, err)
		}
		if got, _ := os.ReadFile(f.settingsPath); !bytes.Equal(got, altered) {
			close(release)
			<-done
			t.Fatal("settings modified while locked")
		}
		close(release)
		<-done
		// 释放锁后 Load 必须恢复原 GameUserSettings.ini。
		snapAfter, err := b.Load(ctx, f.installRoot)
		if err != nil || snapAfter.RecoveryError != "" {
			t.Fatalf("Load after unlock failed: snap=%+v err=%v", snapAfter, err)
		}
		if got, _ := os.ReadFile(f.settingsPath); !bytes.Equal(got, origSettings) {
			t.Fatal("settings not restored from switch backup")
		}
	})

	t.Run("game_running_and_failed_txn_fail_closed", func(t *testing.T) {
		f := newVoiceFixture(t, true)
		b := f.newBackend()
		ctx := context.Background()
		installKey := mustInstallKey(t, f.installRoot)
		targetRel := voicepack.ContentPrefix + f.langFiles[voicepack.LangEN][0]
		targetFull := filepath.Join(f.installRoot, filepath.FromSlash(targetRel))
		curBytes := []byte("still-dirty")
		_ = os.WriteFile(targetFull, curBytes, 0644)
		bakDir := filepath.Join(downloadWork(f.installRoot), "voicepack-backups", "vp-run-crash")
		_ = os.MkdirAll(bakDir, 0700)
		_ = os.WriteFile(filepath.Join(bakDir, "0000.bak"), []byte("orig"), 0600)
		_ = b.saveVoiceTxn(ctx, voiceTxnRecord{
			TxnID:      "vp-run-crash",
			InstallKey: installKey,
			Kind:       "commit",
			Language:   "en",
			Phase:      voiceTxnApplying,
			BackupDir:  bakDir,
			Entries:    []voiceTxnEntry{{Path: targetRel, Existed: true, BackupName: "0000.bak", PrevMD5: md5Hex([]byte("orig")), PrevSize: 4, Applied: true}},
		})
		b.processes = func(context.Context) (downloadProcesses, error) { return downloadProcesses{game: true}, nil }
		snap, err := b.Load(ctx, f.installRoot)
		if err != nil || snap.RecoveryError == "" {
			t.Fatalf("expected RecoveryError while game running, snap=%+v err=%v", snap, err)
		}
		if got, _ := os.ReadFile(targetFull); !bytes.Equal(got, curBytes) {
			t.Fatal("file modified while game running")
		}

		// 将记录改为 failed，即便游戏退出也必须失败关闭且不删备份。
		b.processes = func(context.Context) (downloadProcesses, error) { return downloadProcesses{}, nil }
		_ = b.saveVoiceTxn(ctx, voiceTxnRecord{
			TxnID:      "vp-run-crash",
			InstallKey: installKey,
			Kind:       "commit",
			Language:   "en",
			Phase:      voiceTxnFailed,
			BackupDir:  bakDir,
			Err:        "备份损坏",
		})
		snapFailed, err := b.Load(ctx, f.installRoot)
		if err != nil || !strings.Contains(snapFailed.RecoveryError, "备份损坏") {
			t.Fatalf("expected failed txn error, snap=%+v err=%v", snapFailed, err)
		}
		if _, err := os.Stat(bakDir); err != nil {
			t.Fatalf("backup dir should be preserved for failed txn: %v", err)
		}
	})
}

func TestVoicePackMidDownloadDeleteListAndGameStartAbortCommit(t *testing.T) {
	t.Run("game_starts_before_commit", func(t *testing.T) {
		f := newVoiceFixture(t, true)
		b := f.newBackend()
		var gameRunning atomic.Bool
		b.processes = func(context.Context) (downloadProcesses, error) {
			return downloadProcesses{game: gameRunning.Load()}, nil
		}
		// 进度到达校验阶段（下载完成后、提交前）模拟游戏启动。
		_, err := b.Download(context.Background(), f.installRoot, "ja", true, func(pr launcher.VoicePackProgress) {
			if pr.Phase == state.VoicePhaseVerifying {
				gameRunning.Store(true)
			}
		})
		if !errors.Is(err, voicepack.ErrGameRunning) {
			t.Fatalf("expected ErrGameRunning when game starts before commit, got %v", err)
		}
		for _, rel := range f.langFiles[voicepack.LangJA] {
			p := filepath.Join(f.installRoot, filepath.FromSlash(voicepack.ContentPrefix+rel))
			if _, serr := os.Stat(p); !errors.Is(serr, os.ErrNotExist) {
				t.Fatalf("file %s should not be committed while game running, err=%v", rel, serr)
			}
		}
	})

	t.Run("delete_list_added_before_commit", func(t *testing.T) {
		f := newVoiceFixture(t, true)
		b := f.newBackend()
		delPath := filepath.Join(f.installRoot, filepath.FromSlash(voicepack.DeleteListRelPath))
		_, err := b.Download(context.Background(), f.installRoot, "ja", true, func(pr launcher.VoicePackProgress) {
			if pr.Phase == state.VoicePhaseCommitting {
				_ = os.WriteFile(delPath, []byte("/TagPatchPaks/pakchunk102-Windows.sig\r\n"), 0644)
			}
		})
		if !errors.Is(err, voicepack.ErrDeleteListBlocked) {
			t.Fatalf("expected ErrDeleteListBlocked when delete list updated before commit, got %v", err)
		}
		for _, rel := range f.langFiles[voicepack.LangJA] {
			p := filepath.Join(f.installRoot, filepath.FromSlash(voicepack.ContentPrefix+rel))
			if _, serr := os.Stat(p); !errors.Is(serr, os.ErrNotExist) {
				t.Fatalf("file %s should not be committed when blocked by delete list, err=%v", rel, serr)
			}
		}
	})
}

func mustInstallKey(t *testing.T, root string) string {
	t.Helper()
	vc, err := (&VoicePackBackend{StateRoot: t.TempDir()}).inspectLocalInputs(context.Background(), root, voiceRecoveryReadOnly)
	if err != nil && vc.installKey == "" {
		t.Fatalf("install key: %v", err)
	}
	return vc.installKey
}

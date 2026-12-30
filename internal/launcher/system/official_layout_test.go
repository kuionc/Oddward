// SPDX-License-Identifier: GPL-3.0-or-later

package system

import (
	"bytes"
	"context"
	"crypto/md5"
	"debug/pe"
	"encoding/binary"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nerv-base/Oddward/internal/database/dbtest"
	"github.com/nerv-base/Oddward/internal/gameinstall"
	"github.com/nerv-base/Oddward/internal/gameres"
	"github.com/nerv-base/Oddward/internal/launcher"
	"github.com/nerv-base/Oddward/internal/launcher/state"
)

func qualityOfficialInstall(t *testing.T, layout, branch string, content []byte) (string, []byte) {
	t.Helper()
	root := filepath.Join(t.TempDir(), "quality-install")
	contentRel := layout + "/Client/WindowsNoEditor"
	exe := bytes.NewBuffer(make([]byte, 64))
	copy(exe.Bytes(), "MZ")
	binary.LittleEndian.PutUint32(exe.Bytes()[60:], 64)
	exe.WriteString("PE\x00\x00")
	if err := binary.Write(exe, binary.LittleEndian, pe.FileHeader{Machine: pe.IMAGE_FILE_MACHINE_AMD64, SizeOfOptionalHeader: 240, Characteristics: pe.IMAGE_FILE_EXECUTABLE_IMAGE}); err != nil {
		t.Fatal(err)
	}
	if err := binary.Write(exe, binary.LittleEndian, pe.OptionalHeader64{Magic: 0x20b, NumberOfRvaAndSizes: 16}); err != nil {
		t.Fatal(err)
	}
	preloadSystemPut(t, root, contentRel+"/HT/Binaries/Win64/HTGame.exe", exe.Bytes())
	preloadSystemPut(t, root, contentRel+"/PatcherConfig/Patch_Windows.json", []byte(`{"appId":"1289","branchName":"`+branch+`","updateBranchName":"publish_Updata","gameResUrl":["https://example.invalid"],"gameGetServerListUrl":["https://example.invalid/serverlist.json"]}`))
	preloadSystemPut(t, root, contentRel+"/HT/Content/Paks/demo.pak", content)
	obj := adapterObject(content)
	manifest := []byte(fmt.Sprintf(`<ResList version="1.6.10" tag="baseTag"><Res filename="Client/WindowsNoEditor/HT/Content/Paks/demo.pak" md5="%s" filesize="%d"/></ResList>`, obj.MD5, obj.Size))
	sealed, err := gameres.SealContainer(manifest)
	if err != nil {
		t.Fatal(err)
	}
	cfg := []byte(fmt.Sprintf(`<config><LocalBranch>%s</LocalBranch><ResVersion>1.6.10</ResVersion><ResSize>%d</ResSize><Extra><listHash>%x</listHash></Extra></config>`, branch, obj.Size, md5.Sum(manifest)))
	sdk := "NTELauncher/UserData/Patcher/" + layout + "/PatcherSDK/"
	preloadSystemPut(t, root, sdk+"config.xml", cfg)
	preloadSystemPut(t, root, sdk+"ResList.xml", sealed)
	preloadSystemPut(t, root, "NTELauncher/ResFilesM/1289/PatcherConfig/PatcherConfig.json", []byte(`{"appId":"1289","branchName":"`+branch+`","updateBranchName":"publish_Updata"}`))
	preloadSystemPut(t, root, "NTELauncher/ResFilesM/1289/PatcherConfig/"+layout+"/PatcherConfig.json", []byte(`{"appId":"1289","branchName":"`+branch+`","updateBranchName":"publish_Updata"}`))
	preloadSystemPut(t, root, "NTELauncher/ResFilesM/1289/PatcherConfig/PatcherPath.json", []byte(`{"ResRoot":"../..","Patcher":"Patcher/PatcherSDK","check_dir_list":["Client/WindowsNoEditor/HT/Content/Paks"]}`))
	preloadSystemPut(t, root, "NTELauncher/NTEGame.exe", []byte("launcher-placeholder"))
	preloadSystemPut(t, root, "NTELauncher/Config/Config.ini", []byte("[General]\nOneAppId=1289\n"))
	preloadSystemPut(t, root, "NTELauncher/WPGameClientSDK_64.dll", []byte("bridge"))
	bridge := filepath.Join(root, "NTELauncher", "WPGameClientSDK_64.dll")
	preloadSystemPut(t, root, contentRel+"/HT/Binaries/Win64/GameLauncher.config", []byte(bridge))
	return root, exe.Bytes()
}

func TestPrefixManifestLayoutKeepsDeliveryLogical(t *testing.T) {
	in := gameres.ResList{
		Version: "1.6.10", Tag: "baseTag",
		Files:    []gameres.File{{Path: "Client/WindowsNoEditor/HT/Content/Paks/a.pak", MD5: strings.Repeat("a", 32), Size: 1}},
		Packages: []gameres.Package{{Entries: []gameres.Entry{{Path: "Client/WindowsNoEditor/HT/Content/Paks/b.pak", MD5: strings.Repeat("b", 32), Size: 1}}}},
		Tags:     []gameres.TagGroup{{Tag: "MoviesTag", Version: "1", Files: []gameres.File{{Path: "Client/WindowsNoEditor/HT/Content/Movies/c.usm", MD5: strings.Repeat("c", 32), Size: 1}}}},
	}
	out := prefixManifestLayout(in, "fhd")
	if in.Files[0].Path != "Client/WindowsNoEditor/HT/Content/Paks/a.pak" || in.Packages[0].Entries[0].Path != "Client/WindowsNoEditor/HT/Content/Paks/b.pak" || in.Tags[0].Files[0].Path != "Client/WindowsNoEditor/HT/Content/Movies/c.usm" {
		t.Fatalf("input manifest mutated: %+v", in)
	}
	if out.Files[0].Path != "fhd/Client/WindowsNoEditor/HT/Content/Paks/a.pak" || out.Packages[0].Entries[0].Path != "fhd/Client/WindowsNoEditor/HT/Content/Paks/b.pak" || out.Tags[0].Files[0].Path != "fhd/Client/WindowsNoEditor/HT/Content/Movies/c.usm" {
		t.Fatalf("prefixed manifest = %+v", out)
	}
}

func TestUpdateCommitOfficialFHDLayout(t *testing.T) {
	ctx := context.Background()
	oldContent := []byte("old-fhd-payload")
	newContent := []byte("new-fhd-payload-longer")
	root, _ := qualityOfficialInstall(t, "fhd", "PC_160_FHD", oldContent)
	newObj := adapterObject(newContent)
	casPath := fmt.Sprintf("/%s/Res/%c/%s", "PC_160_FHD", newObj.MD5[0], newObj)
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == casPath {
			http.ServeContent(w, r, "new", time.Time{}, bytes.NewReader(newContent))
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()
	backend := &GameDownloadBackend{
		DB: dbtest.Open(t), StateRoot: t.TempDir(), Client: srv.Client(), roots: []string{srv.URL},
		free:      func(string) (int64, error) { return 8 << 30, nil },
		processes: func(context.Context) (downloadProcesses, error) { return downloadProcesses{}, nil },
	}
	store, err := backend.installStore()
	if err != nil {
		t.Fatal(err)
	}
	adopted, err := store.AdoptQuick(ctx, root, nil)
	if err != nil || adopted.State != gameinstall.Adopted {
		t.Fatalf("AdoptQuick = %+v %v", adopted, err)
	}
	delivery := gameDelivery{
		Branch:         "PC_160_FHD",
		Config:         gameres.Config{ResVersion: "1.6.11", Tag: "baseTag", BaseTag: "baseTag", ListHash: strings.Repeat("b", 32), CheckHash: "newh", ResSize: newObj.Size},
		ConfigResponse: downloadResponse{Root: srv.URL, URL: srv.URL + "/config.xml"},
		Manifest:       gameres.ResList{Version: "1.6.11", Tag: "baseTag", Files: []gameres.File{{Path: "HT/Content/Paks/demo.pak", MD5: newObj.MD5, Size: newObj.Size}}},
	}
	p, err := backend.buildDownloadPlan(ctx, root, state.DownloadUpdate, delivery, adopted.Record, "")
	if err != nil {
		t.Fatal(err)
	}
	if p.layout != "fhd" || len(p.plan.Targets) != 1 || p.plan.Targets[0].Path != "fhd/Client/WindowsNoEditor/HT/Content/Paks/demo.pak" {
		t.Fatalf("plan layout=%q targets=%+v", p.layout, p.plan.Targets)
	}
	backend.putPlan(root, p)
	req := launcher.DownloadRequest{Root: root, Kind: state.DownloadUpdate, Effect: state.Effect{Kind: state.EffectDownloadRun, Token: 1}}
	if got := backend.HandleDownload(ctx, req, nil); got.Kind != state.DownloadVerified {
		t.Fatalf("run = %+v", got)
	}
	req.Effect.Kind = state.EffectDownloadCommit
	if got := backend.HandleDownload(ctx, req, nil); got.Kind != state.DownloadCommitted {
		t.Fatalf("commit = %+v", got)
	}
	target := filepath.Join(root, "fhd", "Client", "WindowsNoEditor", "HT", "Content", "Paks", "demo.pak")
	if got, err := os.ReadFile(target); err != nil || !bytes.Equal(got, newContent) {
		t.Fatalf("updated fhd target = %q %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(root, "Client", "WindowsNoEditor", "HT", "Content", "Paks", "demo.pak")); !os.IsNotExist(err) {
		t.Fatalf("update leaked into flat layout: %v", err)
	}
	rec, err := store.ReadInstall(root)
	if err != nil || rec.Version != "1.6.11" || len(rec.Targets) != 1 || rec.Targets[0].Path != "fhd/Client/WindowsNoEditor/HT/Content/Paks/demo.pak" {
		t.Fatalf("record = %+v %v", rec, err)
	}
	cfgBytes, err := os.ReadFile(filepath.Join(root, "NTELauncher", "UserData", "Patcher", "fhd", "PatcherSDK", "config.xml"))
	if err != nil || !strings.Contains(string(cfgBytes), "<ResVersion>1.6.11</ResVersion>") {
		t.Fatalf("fhd official config not synced: %v %s", err, cfgBytes)
	}
	if _, err := os.Stat(filepath.Join(root, "NTELauncher", "UserData", "Patcher", "PatcherSDK", "config.xml")); !os.IsNotExist(err) {
		t.Fatalf("flat official config unexpectedly created: %v", err)
	}
}

func TestStageBootstrapFilesOfficialLayout(t *testing.T) {
	scratchAbs := t.TempDir()
	scratch, err := os.OpenRoot(scratchAbs)
	if err != nil {
		t.Fatal(err)
	}
	defer scratch.Close()
	files, err := stageBootstrapFiles(context.Background(), scratch, "task", "fhd", map[string]any{"appId": "1289"}, map[string]any{"url": "x"})
	if err != nil || len(files) != 2 {
		t.Fatalf("bootstrap files = %+v %v", files, err)
	}
	for _, f := range files {
		if !strings.HasPrefix(f.Path, "fhd/Client/WindowsNoEditor/PatcherConfig/") {
			t.Fatalf("bootstrap path = %q", f.Path)
		}
	}
}

func TestVoicePackOfficialFHDLayout(t *testing.T) {
	f := newVoiceFixture(t, true)
	root := f.installRoot
	if err := os.MkdirAll(filepath.Join(root, "fhd"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(root, "Client"), filepath.Join(root, "fhd", "Client")); err != nil {
		t.Fatal(err)
	}
	oldSDK := filepath.Join(root, "NTELauncher", "UserData", "Patcher", "PatcherSDK")
	newSDK := filepath.Join(root, "NTELauncher", "UserData", "Patcher", "fhd", "PatcherSDK")
	if err := os.MkdirAll(filepath.Dir(newSDK), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(oldSDK, newSDK); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	b := f.newBackend()
	snap, err := b.Load(ctx, root)
	if err != nil || snap.CurrentCulture != "zh" || !snap.SettingsWritable {
		t.Fatalf("fhd load = %+v %v", snap, err)
	}
	snap, err = b.Download(ctx, root, "ja", true, nil)
	if err != nil || snap.CurrentCulture != "ja" || !snap.SettingsWritable {
		t.Fatalf("fhd download = %+v %v", snap, err)
	}
	diskVoice := filepath.Join(root, "fhd", "Client", "WindowsNoEditor", "HT", "Content", "TagPatchPaks", "pakchunk102-Windows.pak")
	if got, err := os.ReadFile(diskVoice); err != nil || !bytes.Equal(got, f.payloads[voicepackContentPath("TagPatchPaks/pakchunk102-Windows.pak")]) {
		t.Fatalf("fhd voice target = %q %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(root, "Client")); !os.IsNotExist(err) {
		t.Fatalf("voice pack leaked into flat layout: %v", err)
	}
}

func voicepackContentPath(rel string) string { return "Client/WindowsNoEditor/HT/Content/" + rel }

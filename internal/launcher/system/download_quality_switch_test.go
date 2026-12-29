// SPDX-License-Identifier: GPL-3.0-or-later

package system

import (
	"bytes"
	"context"
	"crypto/md5"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/nerv-base/Oddward/internal/database/dbtest"
	"github.com/nerv-base/Oddward/internal/gameinstall"
	"github.com/nerv-base/Oddward/internal/gameres"
	"github.com/nerv-base/Oddward/internal/launcher"
	"github.com/nerv-base/Oddward/internal/launcher/state"
)

func qualitySwitchAddLayout(t *testing.T, root, layout, branch string, content []byte) {
	t.Helper()
	bridge := filepath.Join(root, "NTELauncher", "WPGameClientSDK_64.dll")
	contentRel := layout + "/Client/WindowsNoEditor"
	preloadSystemPut(t, root, contentRel+"/HT/Binaries/Win64/GameLauncher.config", []byte(bridge))
	preloadSystemPut(t, root, contentRel+"/HT/Content/Paks/demo.pak", content)
	preloadSystemPut(t, root, contentRel+"/PatcherConfig/Patch_Windows.json", []byte(`{"appId":"1289","branchName":"`+branch+`","updateBranchName":"publish_Updata","gameResUrl":["https://example.invalid"],"gameGetServerListUrl":["https://example.invalid/`+layout+`-serverlist.json"]}`))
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
	preloadSystemPut(t, root, "NTELauncher/ResFilesM/1289/PatcherConfig/"+layout+"/PatcherConfig.json", []byte(`{"appId":"1289","branchName":"`+branch+`","updateBranchName":"publish_Updata"}`))
}

func qualitySwitchDelivery(t *testing.T, baseURL, branch, version string, payload []byte) gameDelivery {
	t.Helper()
	obj := gameres.Object{MD5: fmt.Sprintf("%x", md5.Sum(payload)), Size: int64(len(payload))}
	cfg := gameres.Config{
		ResVersion: version, Tag: "baseTag", BaseTag: "baseTag",
		ListHash: fmt.Sprintf("%x", md5.Sum([]byte(branch+version+obj.String()))), ResSize: obj.Size,
	}
	return gameDelivery{
		Branch:         branch,
		Config:         cfg,
		Manifest:       gameres.ResList{Version: version, Tag: "baseTag", Files: []gameres.File{{Path: "HT/Content/Paks/demo.pak", MD5: obj.MD5, Size: obj.Size}}},
		ConfigResponse: downloadResponse{Root: baseURL, URL: baseURL + "/observed-config.xml"},
	}
}

func qualitySwitchBackend(t *testing.T, srv *httptest.Server) *GameDownloadBackend {
	t.Helper()
	return &GameDownloadBackend{
		DB: dbtest.Open(t), StateRoot: t.TempDir(), Client: srv.Client(), roots: []string{srv.URL},
		free:      func(string) (int64, error) { return 8 << 30, nil },
		processes: func(context.Context) (downloadProcesses, error) { return downloadProcesses{}, nil },
	}
}

func qualitySwitchRun(t *testing.T, b *GameDownloadBackend, root string, p *downloadPlan) {
	t.Helper()
	b.putPlan(root, p)
	req := launcher.DownloadRequest{Root: root, Kind: state.DownloadUpdate, Effect: state.Effect{Kind: state.EffectDownloadRun, Token: 1}}
	if got := b.HandleDownload(context.Background(), req, nil); got.Kind != state.DownloadVerified {
		t.Fatalf("run = %+v", got)
	}
	req.Effect.Kind = state.EffectDownloadCommit
	if got := b.HandleDownload(context.Background(), req, nil); got.Kind != state.DownloadCommitted {
		t.Fatalf("commit = %+v", got)
	}
}

func qualitySwitchServer(t *testing.T, payload []byte) (*httptest.Server, gameDelivery) {
	t.Helper()
	delivery := qualitySwitchDelivery(t, "", "PC_160_HD", "1.6.11", payload)
	obj := gameres.Object{MD5: delivery.Manifest.Files[0].MD5, Size: delivery.Manifest.Files[0].Size}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cas, _ := gameres.CASURL(srvURL(r), "PC_160_HD", obj)
		if r.URL.Path == cas[len(srvURL(r)):] {
			http.ServeContent(w, r, "synthetic", time.Time{}, bytes.NewReader(payload))
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)
	delivery.ConfigResponse.Root = srv.URL
	delivery.ConfigResponse.URL = srv.URL + "/observed-config.xml"
	return srv, delivery
}

func qualitySwitchAttempt(t *testing.T, b *GameDownloadBackend, root string, delivery gameDelivery, base gameinstall.InstallRecord) state.Event {
	t.Helper()
	ctx := context.Background()
	p, err := b.buildDownloadPlan(ctx, root, state.DownloadUpdate, delivery, base, "")
	if err != nil {
		t.Fatal(err)
	}
	b.putPlan(root, p)
	req := launcher.DownloadRequest{Root: root, Kind: state.DownloadUpdate, Effect: state.Effect{Kind: state.EffectDownloadRun, Token: 1}}
	if got := b.HandleDownload(ctx, req, nil); got.Kind != state.DownloadVerified {
		t.Fatalf("run = %+v", got)
	}
	req.Effect.Kind = state.EffectDownloadCommit
	return b.HandleDownload(ctx, req, nil)
}

func readTreeFile(t *testing.T, root, rel string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
	if err != nil {
		t.Fatal(err)
	}
	return append([]byte(nil), data...)
}

func TestQualitySwitchFHDToHDAndBackPreservesOtherLayout(t *testing.T) {
	ctx := context.Background()
	oldFHD := []byte("old-fhd")
	oldHD := []byte("old-hd")
	newHD := []byte("new-hd-payload-1.6.11")
	newFHD := []byte("new-fhd-payload-1.6.12")
	root, exe := qualityOfficialInstall(t, "fhd", "PC_160_FHD", oldFHD)
	qualitySwitchAddLayout(t, root, "hd", "PC_160_HD", oldHD)
	preloadSystemPut(t, root, "hd/Client/WindowsNoEditor/HT/Binaries/Win64/HTGame.exe", exe)

	deliveries := map[string]struct {
		payload []byte
		obj     gameres.Object
	}{}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for branch, entry := range deliveries {
			cas, err := gameres.CASURL(srvURL(r), branch, entry.obj)
			if err == nil && r.URL.Path == cas[len(srvURL(r)):] {
				http.ServeContent(w, r, "synthetic", time.Time{}, bytes.NewReader(entry.payload))
				return
			}
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()
	register := func(branch, version string, payload []byte) gameDelivery {
		d := qualitySwitchDelivery(t, srv.URL, branch, version, payload)
		obj := gameres.Object{MD5: d.Manifest.Files[0].MD5, Size: d.Manifest.Files[0].Size}
		deliveries[branch] = struct {
			payload []byte
			obj     gameres.Object
		}{payload: payload, obj: obj}
		return d
	}
	hdDelivery := register("PC_160_HD", "1.6.11", newHD)
	fhdDelivery := register("PC_160_FHD", "1.6.12", newFHD)
	b := qualitySwitchBackend(t, srv)
	store, err := b.installStore()
	if err != nil {
		t.Fatal(err)
	}
	adopted, err := store.AdoptQuick(ctx, root, nil)
	if err != nil || adopted.Record.Branch != "PC_160_FHD" {
		t.Fatalf("adopt = %+v %v", adopted.Record, err)
	}
	fhdDemoRel := "fhd/Client/WindowsNoEditor/HT/Content/Paks/demo.pak"
	fhdPatchRel := "fhd/Client/WindowsNoEditor/PatcherConfig/Patch_Windows.json"
	fhdSDKRel := "NTELauncher/UserData/Patcher/fhd/PatcherSDK/config.xml"
	fhdCfgRel := "NTELauncher/ResFilesM/1289/PatcherConfig/fhd/PatcherConfig.json"
	hdDemoRel := "hd/Client/WindowsNoEditor/HT/Content/Paks/demo.pak"
	hdPatchRel := "hd/Client/WindowsNoEditor/PatcherConfig/Patch_Windows.json"
	hdSDKRel := "NTELauncher/UserData/Patcher/hd/PatcherSDK/config.xml"
	hdCfgRel := "NTELauncher/ResFilesM/1289/PatcherConfig/hd/PatcherConfig.json"
	fhdBefore := map[string][]byte{}
	for _, rel := range []string{fhdDemoRel, fhdPatchRel, fhdSDKRel, fhdCfgRel} {
		fhdBefore[rel] = readTreeFile(t, root, rel)
	}

	p, err := b.buildDownloadPlan(ctx, root, state.DownloadUpdate, hdDelivery, adopted.Record, "")
	if err != nil {
		t.Fatal(err)
	}
	if p.layout != "hd" || len(p.plan.Targets) != 1 || p.plan.Targets[0].Path != hdDemoRel {
		t.Fatalf("HD plan layout=%q targets=%+v", p.layout, p.plan.Targets)
	}
	if len(p.targetBaseline) != 1 || p.targetBaseline[0].Path != hdDemoRel {
		t.Fatalf("HD target baseline=%+v", p.targetBaseline)
	}
	qualitySwitchRun(t, b, root, p)
	if got := readTreeFile(t, root, hdDemoRel); !bytes.Equal(got, newHD) {
		t.Fatalf("HD target = %q", got)
	}
	rec, err := store.ReadInstall(root)
	if err != nil || rec.Branch != "PC_160_HD" || rec.Version != "1.6.11" || len(rec.Targets) != 1 || rec.Targets[0].Path != hdDemoRel {
		t.Fatalf("HD record = %+v %v", rec, err)
	}
	for rel, want := range fhdBefore {
		if got := readTreeFile(t, root, rel); !bytes.Equal(got, want) {
			t.Fatalf("FHD file changed during HD switch: %s = %q, want %q", rel, got, want)
		}
	}
	if got := readTreeFile(t, root, hdPatchRel); !bytes.Contains(got, []byte(`"branchName":"PC_160_HD"`)) || !bytes.Contains(got, []byte("hd-serverlist.json")) {
		t.Fatalf("HD Patch_Windows.json = %s", got)
	}
	if got := readTreeFile(t, root, hdSDKRel); !bytes.Contains(got, []byte("<ResVersion>1.6.11</ResVersion>")) || !bytes.Contains(got, []byte("<LocalBranch>PC_160_HD</LocalBranch>")) {
		t.Fatalf("HD SDK config = %s", got)
	}
	if got := readTreeFile(t, root, hdCfgRel); !bytes.Contains(got, []byte(`"branchName":"PC_160_HD"`)) {
		t.Fatalf("HD PatcherConfig = %s", got)
	}
	if got := readTreeFile(t, root, fhdSDKRel); !bytes.Contains(got, []byte("<ResVersion>1.6.10</ResVersion>")) {
		t.Fatalf("FHD SDK config was rewritten: %s", got)
	}
	if _, err := os.Stat(filepath.Join(root, "Client")); !os.IsNotExist(err) {
		t.Fatalf("quality switch leaked flat Client tree: %v", err)
	}

	// Switch back to FHD while HD files and metadata must stay untouched.
	hdBefore := map[string][]byte{}
	for _, rel := range []string{hdDemoRel, hdPatchRel, hdSDKRel, hdCfgRel} {
		hdBefore[rel] = readTreeFile(t, root, rel)
	}
	p, err = b.buildDownloadPlan(ctx, root, state.DownloadUpdate, fhdDelivery, rec, "")
	if err != nil {
		t.Fatal(err)
	}
	if p.layout != "fhd" || len(p.plan.Targets) != 1 || p.plan.Targets[0].Path != fhdDemoRel {
		t.Fatalf("FHD plan layout=%q targets=%+v", p.layout, p.plan.Targets)
	}
	if len(p.targetBaseline) != 1 || p.targetBaseline[0].Path != fhdDemoRel {
		t.Fatalf("FHD target baseline=%+v", p.targetBaseline)
	}
	qualitySwitchRun(t, b, root, p)
	if got := readTreeFile(t, root, fhdDemoRel); !bytes.Equal(got, newFHD) {
		t.Fatalf("FHD target = %q", got)
	}
	rec, err = store.ReadInstall(root)
	if err != nil || rec.Branch != "PC_160_FHD" || rec.Version != "1.6.12" || len(rec.Targets) != 1 || rec.Targets[0].Path != fhdDemoRel {
		t.Fatalf("FHD record = %+v %v", rec, err)
	}
	for rel, want := range hdBefore {
		if got := readTreeFile(t, root, rel); !bytes.Equal(got, want) {
			t.Fatalf("HD file changed during FHD switch: %s = %q, want %q", rel, got, want)
		}
	}
	if got := readTreeFile(t, root, fhdPatchRel); !bytes.Contains(got, []byte(`"branchName":"PC_160_FHD"`)) || !bytes.Contains(got, []byte("example.invalid/serverlist.json")) {
		t.Fatalf("FHD Patch_Windows.json = %s", got)
	}
	if got := readTreeFile(t, root, fhdSDKRel); !bytes.Contains(got, []byte("<ResVersion>1.6.12</ResVersion>")) {
		t.Fatalf("FHD SDK config = %s", got)
	}
}

func srvURL(r *http.Request) string { return "https://" + r.Host }

func TestQualitySwitchToAbsentLayoutRejectsIncompleteTarget(t *testing.T) {
	ctx := context.Background()
	oldFHD := []byte("old-fhd-only")
	newHD := []byte("new-hd-only-1.6.11")
	root, _ := qualityOfficialInstall(t, "fhd", "PC_160_FHD", oldFHD)
	srv, delivery := qualitySwitchServer(t, newHD)
	b := qualitySwitchBackend(t, srv)
	store, err := b.installStore()
	if err != nil {
		t.Fatal(err)
	}
	adopted, err := store.AdoptQuick(ctx, root, nil)
	if err != nil {
		t.Fatal(err)
	}
	fhdDemoRel := "fhd/Client/WindowsNoEditor/HT/Content/Paks/demo.pak"
	fhdPatchRel := "fhd/Client/WindowsNoEditor/PatcherConfig/Patch_Windows.json"
	fhdSDKRel := "NTELauncher/UserData/Patcher/fhd/PatcherSDK/config.xml"
	fhdCfgRel := "NTELauncher/ResFilesM/1289/PatcherConfig/fhd/PatcherConfig.json"
	before := map[string][]byte{}
	for _, rel := range []string{fhdDemoRel, fhdPatchRel, fhdSDKRel, fhdCfgRel} {
		before[rel] = readTreeFile(t, root, rel)
	}
	p, err := b.buildDownloadPlan(ctx, root, state.DownloadUpdate, delivery, adopted.Record, "")
	if err != nil {
		t.Fatal(err)
	}
	want := "hd/Client/WindowsNoEditor/HT/Content/Paks/demo.pak"
	if p.layout != "hd" || len(p.plan.Targets) != 1 || p.plan.Targets[0].Path != want || len(p.targetBaseline) != 0 {
		t.Fatalf("plan layout=%q targets=%+v baseline=%+v", p.layout, p.plan.Targets, p.targetBaseline)
	}
	if got := qualitySwitchAttempt(t, b, root, delivery, adopted.Record); got.Kind == state.DownloadCommitted {
		t.Fatalf("switch committed with absent target layout metadata: %+v", got)
	}
	if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(want))); !os.IsNotExist(err) {
		t.Fatalf("failed switch created HD target tree: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "hd/Client/WindowsNoEditor/PatcherConfig/Patch_Windows.json")); !os.IsNotExist(err) {
		t.Fatalf("failed switch created HD bootstrap config: %v", err)
	}
	for rel, want := range before {
		if got := readTreeFile(t, root, rel); !bytes.Equal(got, want) {
			t.Fatalf("FHD file changed during failed switch: %s = %q, want %q", rel, got, want)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "Client")); !os.IsNotExist(err) {
		t.Fatalf("flat Client tree was created: %v", err)
	}
}

//go:build linux

// SPDX-License-Identifier: GPL-3.0-or-later

package system

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/nerv-base/Oddward/internal/cnlogin/launch"
	"github.com/nerv-base/Oddward/internal/gameinstall"
	"github.com/nerv-base/Oddward/internal/gameres"
	"github.com/nerv-base/Oddward/internal/launcher"
	"github.com/nerv-base/Oddward/internal/launcher/state"
)

func qualitySwitchLaunchFixture(t *testing.T) (string, string) {
	t.Helper()
	root, exe := qualityOfficialInstall(t, "fhd", "PC_160_FHD", []byte("old-fhd"))
	bridge := filepath.Join(root, "NTELauncher", "WPGameClientSDK_64.dll")
	preloadSystemPut(t, root, "fhd/Client/WindowsNoEditor/HT/Binaries/Win64/GameLauncher.config", []byte(bridge))
	qualitySwitchAddLayout(t, root, "hd", "PC_160_HD", []byte("old-hd"))
	preloadSystemPut(t, root, "hd/Client/WindowsNoEditor/HT/Binaries/Win64/HTGame.exe", exe)
	preloadSystemPut(t, root, "hd/Client/WindowsNoEditor/HT/Binaries/Win64/GameLauncher.config", []byte(bridge))
	const templateRel = "NTELauncher/ResFilesM/1289/PatcherConfig/hd/PatcherConfig.json"
	return root, templateRel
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

func assertFHDStillLaunchable(t *testing.T, root string, store *gameinstall.Store) {
	t.Helper()
	rec, err := store.ReadInstall(root)
	if err != nil || rec.Branch != "PC_160_FHD" || rec.Version != "1.6.10" {
		t.Fatalf("failed switch changed install record: %+v %v", rec, err)
	}
	info, err := launch.InspectLocal(context.Background(), root)
	if err != nil || info.Layout != "fhd" || !info.Patcher.Complete() {
		t.Fatalf("failed switch broke FHD preflight: %+v %v", info, err)
	}
	if got := readTreeFile(t, root, "hd/Client/WindowsNoEditor/HT/Content/Paks/demo.pak"); string(got) != "old-hd" {
		t.Fatalf("failed switch modified HD files: %q", got)
	}
}

func TestQualitySwitchRequiresTargetLayoutPatcherConfig(t *testing.T) {
	ctx := context.Background()
	root, templateRel := qualitySwitchLaunchFixture(t)
	if err := os.Remove(filepath.Join(root, filepath.FromSlash(templateRel))); err != nil {
		t.Fatal(err)
	}
	before, err := launch.InspectLocal(ctx, root)
	if err != nil || before.Layout != "fhd" || !before.Patcher.Complete() {
		t.Fatalf("initial FHD install not launchable: %+v %v", before, err)
	}
	srv, delivery := qualitySwitchServer(t, []byte("new-hd-payload"))
	b := qualitySwitchBackend(t, srv)
	store, err := b.installStore()
	if err != nil {
		t.Fatal(err)
	}
	adopted, err := store.AdoptQuick(ctx, root, nil)
	if err != nil || adopted.Record.Branch != "PC_160_FHD" {
		t.Fatalf("adopt = %+v %v", adopted.Record, err)
	}
	if got := qualitySwitchAttempt(t, b, root, delivery, adopted.Record); got.Kind == state.DownloadCommitted {
		t.Fatalf("switch reported committed without target PatcherConfig template: %+v", got)
	}
	assertFHDStillLaunchable(t, root, store)

	preloadSystemPut(t, root, templateRel, []byte(`{"appId":"1289","branchName":"PC_160_HD","updateBranchName":"publish_Updata"}`))
	rec, err := store.ReadInstall(root)
	if err != nil {
		t.Fatal(err)
	}
	qualitySwitchRun(t, b, root, qualitySwitchPlan(t, b, root, delivery, rec))
	rec, err = store.ReadInstall(root)
	if err != nil || rec.Branch != "PC_160_HD" || rec.Version != "1.6.11" {
		t.Fatalf("completed switch record = %+v %v", rec, err)
	}
	final, err := launch.InspectLocal(ctx, root)
	if err != nil || final.Layout != "hd" || !final.Patcher.Complete() {
		t.Fatalf("completed HD switch not launchable: %+v %v", final, err)
	}
}

func qualitySwitchPlan(t *testing.T, b *GameDownloadBackend, root string, delivery gameDelivery, base gameinstall.InstallRecord) *downloadPlan {
	t.Helper()
	p, err := b.buildDownloadPlan(context.Background(), root, state.DownloadUpdate, delivery, base, "")
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestQualitySwitchRejectsIncompleteTargetMetadata(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name           string
		damage         func(t *testing.T, root string)
		sourceComplete bool
	}{
		{
			name:           "missing target patcher template",
			sourceComplete: true,
			damage: func(t *testing.T, root string) {
				if err := os.Remove(filepath.Join(root, "NTELauncher", "ResFilesM", "1289", "PatcherConfig", "hd", "PatcherConfig.json")); err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			name:           "missing top-level patcher config",
			sourceComplete: true,
			damage: func(t *testing.T, root string) {
				if err := os.Remove(filepath.Join(root, "NTELauncher", "ResFilesM", "1289", "PatcherConfig", "PatcherConfig.json")); err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			name:           "missing patcher path",
			sourceComplete: false,
			damage: func(t *testing.T, root string) {
				if err := os.Remove(filepath.Join(root, "NTELauncher", "ResFilesM", "1289", "PatcherConfig", "PatcherPath.json")); err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			name:           "missing target game pointer",
			sourceComplete: true,
			damage: func(t *testing.T, root string) {
				if err := os.Remove(filepath.Join(root, "hd", "Client", "WindowsNoEditor", "HT", "Binaries", "Win64", "GameLauncher.config")); err != nil {
					t.Fatal(err)
				}
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root, _ := qualitySwitchLaunchFixture(t)
			srv, delivery := qualitySwitchServer(t, []byte("new-hd-payload"))
			b := qualitySwitchBackend(t, srv)
			store, err := b.installStore()
			if err != nil {
				t.Fatal(err)
			}
			adopted, err := store.AdoptQuick(ctx, root, nil)
			if err != nil || adopted.Record.Branch != "PC_160_FHD" {
				t.Fatalf("adopt = %+v %v", adopted.Record, err)
			}
			tc.damage(t, root)
			if got := qualitySwitchAttempt(t, b, root, delivery, adopted.Record); got.Kind == state.DownloadCommitted {
				t.Fatalf("switch committed with %s: %+v", tc.name, got)
			}
			if tc.sourceComplete {
				assertFHDStillLaunchable(t, root, store)
			} else {
				rec, err := store.ReadInstall(root)
				if err != nil || rec.Branch != "PC_160_FHD" || rec.Version != "1.6.10" {
					t.Fatalf("failed switch changed install record: %+v %v", rec, err)
				}
				if got := readTreeFile(t, root, "hd/Client/WindowsNoEditor/HT/Content/Paks/demo.pak"); string(got) != "old-hd" {
					t.Fatalf("failed switch modified HD files: %q", got)
				}
			}
		})
	}
}

func TestQualitySwitchSyncFailureRollsBackToFHD(t *testing.T) {
	root, _ := qualitySwitchLaunchFixture(t)
	ctx := context.Background()
	srv, delivery := qualitySwitchServer(t, []byte("new-hd-payload"))
	delivery.XML = gameres.ManifestXML{ResList: []byte("<ResList/>")}
	b := qualitySwitchBackend(t, srv)
	store, err := b.installStore()
	if err != nil {
		t.Fatal(err)
	}
	adopted, err := store.AdoptQuick(ctx, root, nil)
	if err != nil || adopted.Record.Branch != "PC_160_FHD" {
		t.Fatalf("adopt = %+v %v", adopted.Record, err)
	}
	if got := qualitySwitchAttempt(t, b, root, delivery, adopted.Record); got.Kind == state.DownloadCommitted {
		t.Fatalf("switch reported committed despite metadata sync failure: %+v", got)
	}
	assertFHDStillLaunchable(t, root, store)
	top := readTreeFile(t, root, "NTELauncher/ResFilesM/1289/PatcherConfig/PatcherConfig.json")
	if !bytes.Contains(top, []byte(`"branchName":"PC_160_FHD"`)) {
		t.Fatalf("failed sync changed top patcher branch: %s", top)
	}
}

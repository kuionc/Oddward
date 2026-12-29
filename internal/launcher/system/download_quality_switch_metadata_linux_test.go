//go:build linux

// SPDX-License-Identifier: GPL-3.0-or-later

package system

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/nerv-base/Oddward/internal/cnlogin/launch"
	"github.com/nerv-base/Oddward/internal/gameinstall"
	"github.com/nerv-base/Oddward/internal/gameres"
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

func TestQualitySwitchRejectsAbsentTargetLayoutMetadata(t *testing.T) {
	ctx := context.Background()
	root, _ := qualityOfficialInstall(t, "fhd", "PC_160_FHD", []byte("old-fhd"))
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
		t.Fatalf("switch committed with absent target layout metadata: %+v", got)
	}
	rec, err := store.ReadInstall(root)
	if err != nil || rec.Branch != "PC_160_FHD" || rec.Version != "1.6.10" {
		t.Fatalf("failed switch changed install record: %+v %v", rec, err)
	}
	after, err := launch.InspectLocal(ctx, root)
	if err != nil || after.Layout != "fhd" || !after.Patcher.Complete() {
		t.Fatalf("failed switch broke FHD preflight: %+v %v", after, err)
	}
	if _, err := os.Stat(filepath.Join(root, "hd", "Client", "WindowsNoEditor", "HT", "Content", "Paks", "demo.pak")); !os.IsNotExist(err) {
		t.Fatalf("failed switch created HD target file: %v", err)
	}
}

func TestQualitySwitchInterruptedMetadataRecoveryKeepsFourViewsConsistent(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		point      string
		wantBranch string
		wantLayout string
		wantPak    string
		wantTop    string
	}{
		{point: "before-install-rename", wantBranch: "PC_160_FHD", wantLayout: "fhd", wantPak: "old-fhd", wantTop: `"branchName":"PC_160_FHD"`},
		{point: "after-install-rename", wantBranch: "PC_160_HD", wantLayout: "hd", wantPak: "new-hd-payload", wantTop: `"branchName":"PC_160_HD"`},
		{point: "after-committed", wantBranch: "PC_160_HD", wantLayout: "hd", wantPak: "new-hd-payload", wantTop: `"branchName":"PC_160_HD"`},
	} {
		t.Run(tc.point, func(t *testing.T) {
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
			crash := errors.New("synthetic abrupt stop")
			hit := false
			b.checkpoint = func(point string) error {
				if point == tc.point {
					hit = true
					return crash
				}
				return nil
			}
			got := qualitySwitchAttempt(t, b, root, delivery, adopted.Record)
			if !hit {
				t.Fatal("checkpoint was not reached")
			}
			if got.Kind == state.DownloadCommitted {
				t.Fatalf("interrupted switch reported committed: %+v", got)
			}
			// Repeat recovery twice: rollback/direction must remain idempotent.
			for i := 0; i < 2; i++ {
				status, err := store.Recover(ctx, root, downloadWork(root), func(context.Context) error { return nil })
				if err != nil || status.LaunchBlocked {
					t.Fatalf("recover %d = %+v, %v", i+1, status, err)
				}
			}
			rec, err := store.ReadInstall(root)
			if err != nil || rec.Branch != tc.wantBranch {
				t.Fatalf("install record = %+v, %v; want branch %s", rec, err, tc.wantBranch)
			}
			pak := readTreeFile(t, root, filepath.Join(tc.wantLayout, "Client/WindowsNoEditor/HT/Content/Paks/demo.pak"))
			if string(pak) != tc.wantPak {
				t.Fatalf("resource = %q, want %q", pak, tc.wantPak)
			}
			top := readTreeFile(t, root, "NTELauncher/ResFilesM/1289/PatcherConfig/PatcherConfig.json")
			if !bytes.Contains(top, []byte(tc.wantTop)) {
				t.Fatalf("top patcher config = %s, want %s", top, tc.wantTop)
			}
			info, err := launch.InspectLocal(ctx, root)
			if err != nil || info.Layout != tc.wantLayout || !info.Patcher.Complete() {
				t.Fatalf("preflight = %+v, %v; want layout %s", info, err, tc.wantLayout)
			}
		})
	}
}

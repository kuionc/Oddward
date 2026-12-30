//go:build linux

// SPDX-License-Identifier: GPL-3.0-or-later

package system

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/nerv-base/Oddward/internal/cnlogin/launch"
	"github.com/nerv-base/Oddward/internal/gameres"
	"github.com/nerv-base/Oddward/internal/launcher"
	"github.com/nerv-base/Oddward/internal/launcher/state"
)

func qualitySwitchServerFor(t *testing.T, branch, version string, payload []byte) (*httptest.Server, gameDelivery) {
	t.Helper()
	delivery := qualitySwitchDelivery(t, "", branch, version, payload)
	obj := gameres.Object{MD5: delivery.Manifest.Files[0].MD5, Size: delivery.Manifest.Files[0].Size}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cas, err := gameres.CASURL(srvURL(r), branch, obj)
		if err == nil && r.URL.Path == cas[len(srvURL(r)):] {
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

func TestQualitySwitchAfterStagedResumePublishesConsistentMetadata(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name        string
		from, to    string
		baseBranch  string
		baseVer     string
		basePayload []byte
		toBranch    string
		toVer       string
		toPayload   []byte
	}{
		{
			name: "fhd-to-hd", from: "fhd", to: "hd",
			baseBranch: "PC_160_FHD", baseVer: "1.6.10", basePayload: []byte("old-fhd"),
			toBranch: "PC_160_HD", toVer: "1.6.11", toPayload: []byte("new-hd-payload"),
		},
		{
			name: "hd-to-fhd", from: "hd", to: "fhd",
			baseBranch: "PC_160_HD", baseVer: "1.6.10", basePayload: []byte("old-hd"),
			toBranch: "PC_160_FHD", toVer: "1.6.12", toPayload: []byte("new-fhd-payload"),
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root, exe := qualityOfficialInstall(t, tc.from, tc.baseBranch, tc.basePayload)
			qualitySwitchAddLayout(t, root, tc.to, tc.toBranch, []byte("old-"+tc.to))
			preloadSystemPut(t, root, filepath.ToSlash(tc.to)+"/Client/WindowsNoEditor/HT/Binaries/Win64/HTGame.exe", exe)
			// Pointer files use the host bridge path; both layouts must stay launchable.
			bridge := filepath.Join(root, "NTELauncher", "WPGameClientSDK_64.dll")
			for _, layout := range []string{tc.from, tc.to} {
				preloadSystemPut(t, root, layout+"/Client/WindowsNoEditor/HT/Binaries/Win64/GameLauncher.config", []byte(bridge))
			}
			srv, delivery := qualitySwitchServerFor(t, tc.toBranch, tc.toVer, tc.toPayload)
			b := qualitySwitchBackend(t, srv)
			store, err := b.installStore()
			if err != nil {
				t.Fatal(err)
			}
			adopted, err := store.AdoptQuick(ctx, root, nil)
			if err != nil || adopted.Record.Branch != tc.baseBranch {
				t.Fatalf("adopt = %+v, %v; want branch %s", adopted.Record, err, tc.baseBranch)
			}
			crash := errors.New("synthetic stop after staging")
			hit := false
			b.checkpoint = func(point string) error {
				if point == "after-staged" {
					hit = true
					return crash
				}
				return nil
			}
			if got := qualitySwitchAttempt(t, b, root, delivery, adopted.Record); !hit || got.Kind == state.DownloadCommitted {
				t.Fatalf("interrupted commit hit=%v event=%+v", hit, got)
			}
			b.checkpoint = nil
			event, err := b.recoverDownload(ctx, launcher.DownloadRequest{
				Root: root, Kind: state.DownloadUpdate,
				Effect: state.Effect{Kind: state.EffectRecoverScan, Token: 2, Enabled: true},
			}, state.Event{})
			if err != nil {
				t.Fatalf("resume after staged switch: %v (event %+v)", err, event)
			}
			rec, err := store.ReadInstall(root)
			if err != nil || rec.Branch != tc.toBranch || rec.Version != tc.toVer {
				t.Fatalf("install record after resume = %+v, %v; want %s/%s", rec, err, tc.toBranch, tc.toVer)
			}
			top := readTreeFile(t, root, "NTELauncher/ResFilesM/1289/PatcherConfig/PatcherConfig.json")
			if !bytes.Contains(top, []byte(`"branchName":"`+tc.toBranch+`"`)) {
				t.Fatalf("top patcher after resume = %s, want branch %s", top, tc.toBranch)
			}
			sdk := readTreeFile(t, root, "NTELauncher/UserData/Patcher/"+tc.to+"/PatcherSDK/config.xml")
			if !bytes.Contains(sdk, []byte("<ResVersion>"+tc.toVer+"</ResVersion>")) || !bytes.Contains(sdk, []byte("<LocalBranch>"+tc.toBranch+"</LocalBranch>")) {
				t.Fatalf("target SDK metadata after resume = %s", sdk)
			}
			gotPak := readTreeFile(t, root, tc.to+"/Client/WindowsNoEditor/HT/Content/Paks/demo.pak")
			if !bytes.Equal(gotPak, tc.toPayload) {
				t.Fatalf("target pak after resume = %q, want %q", gotPak, tc.toPayload)
			}
			info, err := launch.InspectLocal(ctx, root)
			if err != nil || info.Layout != tc.to || !info.Patcher.Complete() {
				t.Fatalf("preflight after resume = %+v, %v; want layout %s", info, err, tc.to)
			}
		})
	}
}

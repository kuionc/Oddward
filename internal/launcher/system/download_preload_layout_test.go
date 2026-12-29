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

func layoutPreloadDelivery(t *testing.T, root, branch, version string, payload []byte) gameDelivery {
	t.Helper()
	obj := gameres.Object{MD5: fmt.Sprintf("%x", md5.Sum(payload)), Size: int64(len(payload))}
	manifest := []byte(fmt.Sprintf(`<ResList version="%s" tag="baseTag"><Res filename="HT/Content/Paks/demo.pak" md5="%s" filesize="%d"/></ResList>`, version, obj.MD5, obj.Size))
	cfgData := []byte(fmt.Sprintf(`<config><ResVersion>%s</ResVersion><ResSize>%d</ResSize><Extra><listHash>%x</listHash></Extra></config>`, version, obj.Size, md5.Sum(manifest)))
	cfg, err := gameres.ParseConfig(cfgData)
	if err != nil {
		t.Fatal(err)
	}
	xml := gameres.ManifestXML{ResList: manifest}
	m, g, err := gameres.ParseDelivery(cfg, xml)
	if err != nil {
		t.Fatal(err)
	}
	return gameDelivery{Config: cfg, Manifest: m, Graph: g, XML: xml, Branch: branch, ConfigResponse: downloadResponse{Data: cfgData, Root: root, URL: root + "/observed-preload/config.xml"}}
}

func TestSystemPreloadApplyKeepsOfficialLayout(t *testing.T) {
	for _, tc := range []struct{ layout, branch string }{{"fhd", "PC_160_FHD"}, {"hd", "PC_160_HD"}} {
		t.Run(tc.layout, func(t *testing.T) {
			ctx := context.Background()
			oldPayload := []byte("old")
			newPayload := []byte("new-payload-1.6.11")
			root, _ := qualityOfficialInstall(t, tc.layout, tc.branch, oldPayload)
			const releaseVersion = "1.6.11"
			released := false
			var delivery gameDelivery
			var manifestZIP []byte
			srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				cfgURL, _ := gameres.ConfigURL(delivery.ConfigResponse.Root, tc.branch)
				manifestURL, _ := gameres.ManifestURL(delivery.ConfigResponse.Root, tc.branch, releaseVersion)
				obj := gameres.Object{MD5: fmt.Sprintf("%x", md5.Sum(newPayload)), Size: int64(len(newPayload))}
				casURL, _ := gameres.CASURL(delivery.ConfigResponse.Root, delivery.Branch, obj)
				switch "https://" + r.Host + r.URL.Path {
				case cfgURL:
					if released {
						w.Write(delivery.ConfigResponse.Data)
					} else {
						fmt.Fprintf(w, `<config><ResVersion>1.6.10</ResVersion><PreReleaseStatus>start</PreReleaseStatus><PreReleaseBranch>%s</PreReleaseBranch><PreReleaseVersion>%s</PreReleaseVersion><Extra><listHash>%x</listHash></Extra></config>`, tc.branch, releaseVersion, md5.Sum([]byte(`<ResList version="1.6.10"/>`)))
					}
				case manifestURL:
					w.Write(manifestZIP)
				case casURL:
					http.ServeContent(w, r, "synthetic", time.Time{}, bytes.NewReader(newPayload))
				default:
					t.Errorf("unexpected synthetic route %s", r.URL.Path)
					http.NotFound(w, r)
				}
			}))
			defer srv.Close()
			delivery = layoutPreloadDelivery(t, srv.URL+"/clientRes", tc.branch, releaseVersion, newPayload)
			manifestZIP = preloadSyntheticArchive(t, delivery.XML.ResList)
			b := &GameDownloadBackend{
				DB: dbtest.Open(t), StateRoot: t.TempDir(), Client: srv.Client(), roots: []string{delivery.ConfigResponse.Root},
				free:      func(string) (int64, error) { return 8 << 30, nil },
				processes: func(context.Context) (downloadProcesses, error) { return downloadProcesses{}, nil },
				preloadQuery: func(context.Context, string, string) (gameDelivery, error) {
					return delivery, nil
				},
			}
			store, err := b.installStore()
			if err != nil {
				t.Fatal(err)
			}
			if _, err := store.AdoptQuick(ctx, root, nil); err != nil {
				t.Fatal(err)
			}
			request := launcher.DownloadRequest{Root: root, Kind: state.DownloadPreload}
			request.Effect.Kind = state.EffectDownloadPlan
			if event := b.HandleDownload(ctx, request, nil); event.Kind != state.DownloadPlanned {
				t.Fatalf("preload plan: %+v", event)
			}
			p := b.getPlan(root)
			if p == nil || p.layout != tc.layout || p.preload == nil {
				t.Fatalf("preload plan = %+v", p)
			}
			wantTarget := tc.layout + "/Client/WindowsNoEditor/HT/Content/Paks/demo.pak"
			if len(p.preload.Targets) != 1 || p.preload.Targets[0].Path != wantTarget {
				t.Fatalf("preload targets = %+v, want %q", p.preload.Targets, wantTarget)
			}
			request.Effect.Kind = state.EffectPreloadRun
			if event := b.HandleDownload(ctx, request, nil); event.Kind != state.PreloadStaged {
				t.Fatalf("preload stage: %+v", event)
			}
			// The formal release catches up to the staged pre-release manifest.
			released = true
			request.Effect.Kind = state.EffectPreloadCheck
			request.Effect.Enabled = true
			check := b.HandleDownload(ctx, request, nil)
			if check.Kind != state.PreloadAvailableToApply || !check.Enabled {
				t.Fatalf("preload check = %+v", check)
			}
			request.Effect.Kind = state.EffectPreloadApply
			if event := b.HandleDownload(ctx, request, nil); event.Kind != state.PreloadApplied {
				t.Fatalf("preload apply = %+v", event)
			}
			target := filepath.Join(root, filepath.FromSlash(wantTarget))
			if got, err := os.ReadFile(target); err != nil || !bytes.Equal(got, newPayload) {
				t.Fatalf("layout target = %q %v", got, err)
			}
			flatTarget := filepath.Join(root, "Client", "WindowsNoEditor", "HT", "Content", "Paks", "demo.pak")
			if _, err := os.Stat(flatTarget); !os.IsNotExist(err) {
				t.Fatalf("preload apply leaked into flat layout: %v", err)
			}
			rec, err := store.ReadInstall(root)
			if err != nil || rec.Version != releaseVersion || len(rec.Targets) != 1 || rec.Targets[0].Path != wantTarget {
				t.Fatalf("install record = %+v %v", rec, err)
			}
			sdkCfg := filepath.Join(root, "NTELauncher", "UserData", "Patcher", tc.layout, "PatcherSDK", "config.xml")
			if data, err := os.ReadFile(sdkCfg); err != nil || !bytes.Contains(data, []byte("<ResVersion>"+releaseVersion+"</ResVersion>")) {
				t.Fatalf("official config not updated in %s: %v %s", tc.layout, err, data)
			}
		})
	}
}

func TestPreloadRecordLayoutRecoversFromTargets(t *testing.T) {
	base := gameinstall.InstallRecord{Root: t.TempDir(), Branch: "PC_160_FHD"}
	r := gameinstall.PreloadRecord{Targets: []gameinstall.PreloadTarget{
		{Path: "fhd/Client/WindowsNoEditor/HT/Content/Paks/a.pak"},
		{Path: "fhd/Client/WindowsNoEditor/HT/Content/Paks/b.pak"},
	}}
	if got, err := preloadRecordLayout(base.Root, base, r); err != nil || got != "fhd" {
		t.Fatalf("layout=%q err=%v", got, err)
	}
	r.Targets[1].Path = "Client/WindowsNoEditor/HT/Content/Paks/b.pak"
	if _, err := preloadRecordLayout(base.Root, base, r); err == nil {
		t.Fatal("mixed layout record accepted")
	}
}

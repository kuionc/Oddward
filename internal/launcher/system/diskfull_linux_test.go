// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package system

import (
	"bytes"
	"context"
	"crypto/md5"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nerv-base/Oddward/internal/database"
	"github.com/nerv-base/Oddward/internal/gameinstall"
	"github.com/nerv-base/Oddward/internal/gameres"
	"github.com/nerv-base/Oddward/internal/launcher"
	"github.com/nerv-base/Oddward/internal/launcher/state"
)

// TestRealDiskFullSimulation runs the child scenario inside an unprivileged
// user+mount namespace backed by a 4 MiB tmpfs. It produces a real ENOSPC
// from the kernel without consuming host disk space or external network.
func TestRealDiskFullSimulation(t *testing.T) {
	if os.Getenv("ODDWARD_DISKFULL_CHILD") == "1" {
		runRealDiskFullScenario(t)
		return
	}
	if _, err := exec.LookPath("unshare"); err != nil {
		t.Skip("unshare is unavailable")
	}
	mountDir := filepath.Join(t.TempDir(), "diskfull-mnt")
	if err := os.MkdirAll(mountDir, 0o700); err != nil {
		t.Fatal(err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	script := `mount -t tmpfs -o size=4M,mode=0700 tmpfs "$1" || exit 99; exec "$2" -test.run=^TestRealDiskFullSimulation$ -test.v`
	cmd := exec.Command("unshare", "-r", "-m", "sh", "-c", script, "sh", mountDir, exe)
	cmd.Env = append(os.Environ(), "ODDWARD_DISKFULL_CHILD=1", "ODDWARD_DISKFULL_DIR="+mountDir)
	out, err := cmd.CombinedOutput()
	if err != nil {
		text := string(out)
		if strings.Contains(text, "Operation not permitted") || strings.Contains(text, "Permission denied") || strings.Contains(text, "unshare failed") {
			t.Skipf("unprivileged mount namespace unavailable: %v\n%s", err, text)
		}
		t.Fatalf("disk-full child failed: %v\n%s", err, text)
	}
}

func runRealDiskFullScenario(t *testing.T) {
	t.Helper()
	oldComponents := componentVersionURL
	componentVersionURL = fakeComponentManifest(t)
	t.Cleanup(func() { componentVersionURL = oldComponents })
	mountDir := os.Getenv("ODDWARD_DISKFULL_DIR")
	if mountDir == "" {
		t.Fatal("missing ODDWARD_DISKFULL_DIR")
	}
	root := filepath.Join(mountDir, "game")
	if err := os.MkdirAll(root, 0o700); err != nil {
		t.Fatal(err)
	}
	// Leave less than the 3 MiB target size free, then free it after ENOSPC.
	filler := filepath.Join(mountDir, "filler.bin")
	if err := os.WriteFile(filler, bytes.Repeat([]byte("F"), 2<<20), 0o600); err != nil {
		t.Fatal(err)
	}
	payload := bytes.Repeat([]byte("D"), 3<<20)
	obj := gameres.Object{MD5: fmt.Sprintf("%x", md5.Sum(payload)), Size: int64(len(payload))}
	casPath := fmt.Sprintf("/%s/Res/%c/%s", state.GameEditionFHD, obj.MD5[0], obj)
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != casPath {
			http.NotFound(w, r)
			return
		}
		if r.Method == http.MethodHead {
			w.Header().Set("Content-Length", fmt.Sprint(len(payload)))
			w.WriteHeader(http.StatusOK)
			return
		}
		http.ServeContent(w, r, "payload", time.Time{}, bytes.NewReader(payload))
	}))
	defer srv.Close()
	stateDir := t.TempDir()
	db, err := database.Open(context.Background(), database.Options{Path: filepath.Join(stateDir, "oddward.db"), NoBackup: true})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	backend := &GameDownloadBackend{
		DB: db, StateRoot: stateDir, Client: srv.Client(), roots: []string{srv.URL},
		free:      func(string) (int64, error) { return 8 << 30, nil },
		processes: func(context.Context) (downloadProcesses, error) { return downloadProcesses{}, nil },
	}
	delivery := gameDelivery{
		Branch: state.GameEditionFHD,
		Config: gameres.Config{
			ResVersion: "1.6.10", Tag: "baseTag", BaseTag: "baseTag",
			ListHash: fmt.Sprintf("%x", md5.Sum([]byte("list"))), ResSize: obj.Size,
		},
		ConfigResponse: downloadResponse{Root: srv.URL, URL: srv.URL + "/config.xml"},
		Manifest: gameres.ResList{
			Version: "1.6.10", Tag: "baseTag",
			Files: []gameres.File{{Path: "Client/WindowsNoEditor/HT/Content/Paks/big.pak", MD5: obj.MD5, Size: obj.Size}},
		},
	}
	// First verify a real statfs shortfall pauses before starting a transfer.
	precheckRoot := filepath.Join(mountDir, "precheck")
	if err := os.MkdirAll(precheckRoot, 0o700); err != nil {
		t.Fatal(err)
	}
	precheckBackend := &GameDownloadBackend{
		DB: db, StateRoot: stateDir, Client: srv.Client(), roots: []string{srv.URL},
		processes: func(context.Context) (downloadProcesses, error) { return downloadProcesses{}, nil },
	}
	precheckPlan, err := precheckBackend.buildDownloadPlan(context.Background(), precheckRoot, state.DownloadInstall, delivery, gameinstall.InstallRecord{}, "")
	if err != nil {
		t.Fatal(err)
	}
	precheckBackend.putPlan(precheckRoot, precheckPlan)
	precheckReq := launcher.DownloadRequest{Root: precheckRoot, Kind: state.DownloadInstall, Effect: state.Effect{Kind: state.EffectDownloadRun, Token: 1}}
	if ev := precheckBackend.HandleDownload(context.Background(), precheckReq, nil); ev.Kind != state.DownloadPaused || ev.Body != "disk-full" {
		t.Fatalf("real space precheck = kind=%v body=%q message=%q", ev.Kind, ev.Body, ev.Message)
	}

	p, err := backend.buildDownloadPlan(context.Background(), root, state.DownloadInstall, delivery, gameinstall.InstallRecord{}, "")
	if err != nil {
		t.Fatal(err)
	}
	backend.putPlan(root, p)
	req := launcher.DownloadRequest{Root: root, Kind: state.DownloadInstall, Effect: state.Effect{Kind: state.EffectDownloadRun, Token: 1}}
	events := []state.Event{}
	paused := backend.HandleDownload(context.Background(), req, func(ev state.Event) {
		if ev.Kind == state.DownloadPaused || ev.Kind == state.DownloadFailed {
			events = append(events, ev)
		}
	})
	if paused.Kind != state.DownloadPaused || paused.Body != "disk-full" {
		t.Fatalf("mid-download ENOSPC = kind=%v body=%q message=%q events=%+v", paused.Kind, paused.Body, paused.Message, events)
	}
	if err := os.Remove(filler); err != nil {
		t.Fatal(err)
	}
	req.Effect.Token = 2
	resumed := backend.HandleDownload(context.Background(), req, nil)
	if resumed.Kind != state.DownloadVerified {
		t.Fatalf("resume after freeing space = %+v", resumed)
	}
}

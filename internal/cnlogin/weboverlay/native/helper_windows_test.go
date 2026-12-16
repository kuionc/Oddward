// SPDX-License-Identifier: GPL-3.0-or-later
//go:build windows

package native

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/egoist/mygo"
	"golang.org/x/sys/windows"

	"github.com/nerv-base/Oddward/internal/cnlogin/cnproto"
	"github.com/nerv-base/Oddward/internal/cnlogin/weboverlay"
	"github.com/nerv-base/Oddward/internal/overlaywin"
	"github.com/nerv-base/Oddward/internal/process"
)

const testEnvRole = "ODDWARD_NATIVE_WEBOVERLAY_TEST_ROLE"

func TestMain(m *testing.M) {
	switch os.Getenv(testEnvRole) {
	case "run":
		handled, code := Run(os.Args[1:])
		if !handled {
			os.Exit(99)
		}
		os.Exit(code)
	case "host":
		os.Exit(runTestHostProcess())
	}
	os.Exit(m.Run())
}

// --- Stand-in Win32 game window subprocess ---

var (
	tUser32           = windows.NewLazySystemDLL("user32.dll")
	tGdi32            = windows.NewLazySystemDLL("gdi32.dll")
	tKernel32         = windows.NewLazySystemDLL("kernel32.dll")
	tRegisterClassExW = tUser32.NewProc("RegisterClassExW")
	tCreateWindowExW  = tUser32.NewProc("CreateWindowExW")
	tDestroyWindow    = tUser32.NewProc("DestroyWindow")
	tDefWindowProcW   = tUser32.NewProc("DefWindowProcW")
	tShowWindow       = tUser32.NewProc("ShowWindow")
	tUpdateWindow     = tUser32.NewProc("UpdateWindow")
	tGetMessageW      = tUser32.NewProc("GetMessageW")
	tTranslateMessage = tUser32.NewProc("TranslateMessage")
	tDispatchMessageW = tUser32.NewProc("DispatchMessageW")
	tPostMessageW     = tUser32.NewProc("PostMessageW")
	tPostQuitMessage  = tUser32.NewProc("PostQuitMessage")
	tGetModuleHandleW = tKernel32.NewProc("GetModuleHandleW")
	tCreateSolidBrush = tGdi32.NewProc("CreateSolidBrush")
)

type wndClassExW struct {
	Size       uint32
	Style      uint32
	WndProc    uintptr
	ClsExtra   int32
	WndExtra   int32
	Instance   uintptr
	Icon       uintptr
	Cursor     uintptr
	Background uintptr
	MenuName   *uint16
	ClassName  *uint16
	IconSm     uintptr
}

type winMsg struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      struct{ X, Y int32 }
}

func runTestHostProcess() int {
	runtime.LockOSThread()
	inst, _, _ := tGetModuleHandleW.Call(0)
	cls, _ := windows.UTF16PtrFromString("OddwardWebOverlayTestHost")
	title, _ := windows.UTF16PtrFromString("Oddward Web Overlay Host")
	brush, _, _ := tCreateSolidBrush.Call(0x00181818)
	var curHWND uintptr
	const wmQuitReq = 0x0400 + 77

	wndProc := syscall.NewCallback(func(hwnd uintptr, msg uint32, wp, lp uintptr) uintptr {
		if msg == wmQuitReq {
			if curHWND != 0 {
				tDestroyWindow.Call(curHWND)
				curHWND = 0
			}
			tPostQuitMessage.Call(0)
			return 0
		}
		r, _, _ := tDefWindowProcW.Call(hwnd, uintptr(msg), wp, lp)
		return r
	})
	wc := wndClassExW{
		Size:       uint32(unsafe.Sizeof(wndClassExW{})),
		WndProc:    wndProc,
		Instance:   inst,
		Background: brush,
		ClassName:  cls,
	}
	if r, _, _ := tRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc))); r == 0 {
		return 2
	}
	curHWND, _, _ = tCreateWindowExW.Call(
		0, uintptr(unsafe.Pointer(cls)), uintptr(unsafe.Pointer(title)),
		0x00CF0000|0x02000000,
		160, 120, 960, 640,
		0, 0, inst, 0,
	)
	if curHWND == 0 {
		return 3
	}
	tShowWindow.Call(curHWND, 4) // SW_SHOWNOACTIVATE
	tUpdateWindow.Call(curHWND)

	hProc, id, err := overlaywin.OpenIdentity(uint32(os.Getpid()))
	if err != nil {
		return 4
	}
	_ = overlaywin.CloseIdentity(hProc)
	fmt.Fprintf(os.Stdout, `{"pid":%d,"created":"%d","hwnd":%d}`+"\n", id.PID, id.CreationTime, uint64(curHWND))

	go func() {
		sc := bufio.NewScanner(os.Stdin)
		for sc.Scan() {
			if strings.TrimSpace(sc.Text()) == "quit" {
				break
			}
		}
		if curHWND != 0 {
			tPostMessageW.Call(curHWND, wmQuitReq, 0, 0)
		}
	}()

	var m winMsg
	for {
		ret, _, _ := tGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(ret) <= 0 {
			break
		}
		tTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		tDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
	return 0
}

type testHost struct {
	cmd     *exec.Cmd
	stdin   *os.File
	pid     uint32
	created string
	hwnd    uintptr
}

func startTestHost(t *testing.T) *testHost {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	inR, inW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	outR, outW, err := os.Pipe()
	if err != nil {
		inR.Close()
		inW.Close()
		t.Fatal(err)
	}
	cmd := exec.Command(exe)
	cmd.Env = append(os.Environ(), testEnvRole+"=host")
	cmd.Stdin = inR
	cmd.Stdout = outW
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		inR.Close()
		inW.Close()
		outR.Close()
		outW.Close()
		t.Fatal(err)
	}
	inR.Close()
	outW.Close()

	sc := bufio.NewScanner(outR)
	if !sc.Scan() {
		inW.Close()
		outR.Close()
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		t.Fatalf("host failed to start: %v", sc.Err())
	}
	var info struct {
		PID     uint32 `json:"pid"`
		Created string `json:"created"`
		HWND    uint64 `json:"hwnd"`
	}
	if err := json.Unmarshal(sc.Bytes(), &info); err != nil {
		inW.Close()
		outR.Close()
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		t.Fatal(err)
	}
	th := &testHost{
		cmd:     cmd,
		stdin:   inW,
		pid:     info.PID,
		created: info.Created,
		hwnd:    uintptr(info.HWND),
	}
	t.Cleanup(func() {
		_, _ = fmt.Fprintln(inW, "quit")
		_ = inW.Close()
		_ = outR.Close()
		done := make(chan error, 1)
		go func() { done <- cmd.Wait() }()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			_ = cmd.Process.Kill()
			<-done
		}
	})
	return th
}

func TestRunSecurityHardening(t *testing.T) {
	if handled, code := Run(nil); handled || code != 0 {
		t.Fatalf("nil args: handled=%v code=%d", handled, code)
	}
	if handled, code := Run([]string{"--other"}); handled || code != 0 {
		t.Fatalf("other args: handled=%v code=%d", handled, code)
	}
	if handled, code := Run([]string{weboverlay.Mode, "--extra"}); !handled || code != 1 {
		t.Fatalf("extra args: handled=%v code=%d", handled, code)
	}

	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	devNullR, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer devNullR.Close()
	devNullW, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer devNullW.Close()

	cmd := exec.Command(exe, weboverlay.Mode)
	cmd.Env = append(os.Environ(), testEnvRole+"=run")
	cmd.Stdin = devNullR
	cmd.Stdout = devNullW
	cmd.Stderr = devNullW
	if err := cmd.Run(); err == nil {
		t.Fatal("non-pipe invocation succeeded")
	} else if ee, ok := err.(*exec.ExitError); !ok || ee.ExitCode() != 1 {
		t.Fatalf("expected exit 1, got %v", err)
	}
}

func TestWebOverlayChildEmbedAndJSBridgeEndToEnd(t *testing.T) {
	if !mygo.WebViewAvailable() {
		t.Skip("Edge WebView2 runtime not available")
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	// Local test activity page that exercises every official JS bridge path and
	// reports assertions back to the test HTTP server.
	var (
		reportMu     sync.Mutex
		activityHits int
		uaHeader     string
		gotQuery     string
		reports      = make(chan map[string]any, 8)
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/report" {
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			reports <- body
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if r.URL.Path != "/activity" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		reportMu.Lock()
		activityHits++
		uaHeader = r.Header.Get("User-Agent")
		gotQuery = r.URL.RawQuery
		reportMu.Unlock()
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<!doctype html>
<html><body style="margin:0;background:#11aa55;color:#fff">
<script>
(function(){
  function post(obj){
    fetch("/report", {method:"POST", headers:{"Content-Type":"application/json"}, body:JSON.stringify(obj)});
  }
  window.addEventListener("error", function(e){ post({error: "window.error: " + (e && e.message || e)}); });
  window.addEventListener("unhandledrejection", function(e){ post({error: "rejection: " + (e && e.reason || e)}); });
  function run(){
    try {
      var b = window.WebViewJavascriptBridge;
      if (!b) { post({error:"missing bridge"}); return; }
      if (!window.mygo || !window.mygo.window || typeof window.mygo.window.close !== "function") {
        post({error:"missing mygo.window.close"});
        return;
      }

      // 1. Verify mygo.window.close() is denied by Intercept middleware.
      window.mygo.window.close().then(
        function(){ post({error:"window.close was allowed"}); },
        function(){
          // 2. Register nativeToJs handler.
          b.registerHandler("nativeToJs", function(data, reply){
            post({stage:"nativeToJs", raw:data});
            reply({acknowledged:true});
          });

          // 3. Query getDeviceInfo (verify official serviceId + nested extendMap + osType="4").
          b.callHandler("callWmNative", {funcname:"getDeviceInfo"}, function(resp){
            var parsed = JSON.parse(resp);
            var r = parsed.result || {};
            var ext = r.extendMap || {};
            post({stage:"deviceInfo", code:parsed.code, osType:r.osType, uid:r.uid, roleId:r.roleId, serviceId:r.serviceId, laohuuid:ext.laohuuid, laohutoken:ext.laohutoken});

            // 3b. Query custom getLoginData (must be answered locally, not forwarded to 0x8D).
            b.callHandler("callWmNative", {funcname:"custom", type:"getLoginData"}, function(lresp){
              var lp = JSON.parse(lresp);
              post({stage:"loginData", code:lp.code, appId:lp.result && lp.result.appId, serverId:lp.result && lp.result.serverId});

              // 4. Test database insert + select.
              b.callHandler("callWmNative", {funcname:"database", type:"insert", key:"k1", value:"v1"}, function(){
                b.callHandler("callWmNative", {funcname:"database", type:"select", key:"k1"}, function(sel){
                  var sp = JSON.parse(sel);
                  post({stage:"db", value:sp.result && sp.result.value});

                  // 5. Trigger custom op 0x8D call and wait for op 0x8E reply.
                  b.callHandler("callWmNative", {funcname:"custom", type:"finished-surveys", data:{surveyId:"s9"}}, function(gameResp){
                    post({stage:"customReply", raw:gameResp});
                    // 6. Ask to open external browser link, then close via invokeWmNative 3-arg signature.
                    b.callHandler("callWmNative", {funcname:"safariOpen", url:"https://act.laohu.com/ext"}, function(){
                      b.callHandler("invokeWmNative", "CloseWindow", {});
                    });
                  });
                });
              });
            });
          });
        }
      );
    } catch (err) {
      post({error: "run exception: " + err});
    }
  }
  if (window.WebViewJavascriptBridge) { run(); }
  else { document.addEventListener("WebViewJavascriptBridgeReady", run, {once:true}); }
})();
</script></body></html>`))
	}))
	defer srv.Close()

	host := startTestHost(t)
	t.Setenv(testEnvRole, "run")

	var (
		bindMu       sync.Mutex
		boundOverlay uintptr
		bindCount    int
	)
	embedFn := func(_ context.Context, _ process.Identity, overlayHWND, gameHWND uintptr) error {
		// Mirror broker.bindOverlay + broker.embedWindow exact Win32 checks.
		if overlaywin.Visible(overlayHWND) {
			return fmt.Errorf("overlay must be hidden before embed")
		}
		style, err := overlaywin.Style(overlayHWND)
		if err != nil {
			return err
		}
		if style&overlaywin.WSVisible != 0 {
			return fmt.Errorf("overlay WS_VISIBLE set before embed: %#x", style)
		}
		ex, err := overlaywin.ExStyle(overlayHWND)
		if err != nil {
			return err
		}
		if ex&overlaywin.WSExTopmost != 0 {
			return fmt.Errorf("overlay WS_EX_TOPMOST set before embed: %#x", ex)
		}
		if own := overlaywin.Owner(overlayHWND); own != 0 && own != gameHWND {
			return fmt.Errorf("overlay has unexpected owner %#x", own)
		}
		if !overlaywin.SameDPI(overlayHWND, gameHWND) {
			return fmt.Errorf("overlay DPI mismatch with game host")
		}
		client, err := overlaywin.ClientRectOf(gameHWND)
		if err != nil {
			return err
		}
		if err := overlaywin.SetChild(overlayHWND, gameHWND, client); err != nil {
			return err
		}
		bindMu.Lock()
		boundOverlay = overlayHWND
		bindCount++
		bindMu.Unlock()
		return nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	sess, err := weboverlay.Start(ctx, weboverlay.Config{
		Executable:  exe,
		Args:        []string{weboverlay.Mode},
		EmbedWindow: embedFn,
		BindWindow: func(context.Context, process.Identity, uintptr, uintptr) error {
			return fmt.Errorf("unexpected fallback bind_overlay")
		},
	}, weboverlay.ContextData{
		GameProcessID:    host.pid,
		GameCreationTime: host.created,
		UID:              "u-test-1",
		Token:            "tok-test",
		ChannelUID:       "lh-uid-9",
		ChannelToken:     "lh-tok-9",
		ChannelID:        "9",
		ChannelAppID:     "10086",
		UserInfoJSON:     []byte(`{"roleId":"role-42","serverId":"s1"}`),
		SetupJSON:        []byte(`{"sdkVersion":"5.159.0"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()

	nextEvent := func(wantKind string) weboverlay.Event {
		t.Helper()
		for {
			select {
			case ev, ok := <-sess.Events():
				if !ok {
					t.Fatalf("events closed waiting for %q (err=%v)", wantKind, sess.Err())
				}
				if ev.Kind == wantKind {
					return ev
				}
				t.Fatalf("got event %q, want %q", ev.Kind, wantKind)
			case <-time.After(30 * time.Second):
				t.Fatalf("timed out waiting for event %q (err=%v)", wantKind, sess.Err())
			}
		}
	}

	nextEvent("ready")

	// Open framed survey activity with official chrome container (dimmed backdrop + 35px titlebar + nested WebView2 child).
	if err := sess.Open(ctx, weboverlay.OpenCommand{
		URL:        []byte(srv.URL + "/activity?barStyle=1"),
		TypeJSON:   []byte(`{"type":"surveys"}`),
		ExtraJSON:  []byte(`{"signature":"sig-key"}`),
		Identifier: "uniwebviewid_1",
		WebView:    true,
	}); err != nil {
		t.Fatal(err)
	}

	opened := nextEvent("opened")
	if opened.Identifier != "uniwebviewid_1" {
		t.Fatalf("opened identifier = %q", opened.Identifier)
	}

	bindMu.Lock()
	ov, count := boundOverlay, bindCount
	bindMu.Unlock()
	if count != 1 || ov == 0 || !overlaywin.ChildOf(ov, host.hwnd) {
		t.Fatalf("expected WS_CHILD bind (count=%d ov=%#x)", count, ov)
	}

	// Collect HTTP reports & drive bidirectional JS bridge.
	seen := make(map[string]map[string]any)
	readReport := func(wantStage string) map[string]any {
		t.Helper()
		select {
		case r := <-reports:
			if msg, ok := r["error"]; ok {
				t.Fatalf("page reported error: %v", msg)
			}
			stage, _ := r["stage"].(string)
			seen[stage] = r
			if stage != wantStage {
				t.Fatalf("got stage %q, want %q (%+v)", stage, wantStage, r)
			}
			return r
		case <-time.After(45 * time.Second):
			reportMu.Lock()
			hits := activityHits
			reportMu.Unlock()
			t.Fatalf("timed out waiting for page report stage %q (activityHits=%d err=%v)", wantStage, hits, sess.Err())
			return nil
		}
	}

	devInfo := readReport("deviceInfo")
	if devInfo["uid"] != "u-test-1" || devInfo["roleId"] != "role-42" || devInfo["serviceId"] != "s1" || devInfo["osType"] != "4" || devInfo["laohuuid"] != "lh-uid-9" || devInfo["laohutoken"] != "lh-tok-9" {
		t.Fatalf("unexpected deviceInfo: %+v", devInfo)
	}
	loginData := readReport("loginData")
	if loginData["appId"] != "1289" || loginData["serverId"] != "s1" {
		t.Fatalf("unexpected loginData: %+v", loginData)
	}
	dbRep := readReport("db")
	if dbRep["value"] != "v1" {
		t.Fatalf("unexpected db report: %+v", dbRep)
	}

	// Page sent custom("finished-surveys") -> receive js_call_game.
	jsCall := nextEvent("js_call_game")
	if jsCall.HandlerName != "finished-surveys" || jsCall.Identifier != "uniwebviewid_1" || !strings.Contains(string(jsCall.Data), `"surveyId":"s9"`) {
		t.Fatalf("unexpected js_call_game: handler=%q id=%q data=%q", jsCall.HandlerName, jsCall.Identifier, jsCall.Data)
	}

	// Also push nativeToJs (op 0x78 action=4) while page is live!
	if err := sess.Control(ctx, weboverlay.ControlCommand{
		Identifier: "uniwebviewid_1",
		Action:     cnproto.WebActionNativeToJS,
		Method:     "pingFromGame",
		Params:     []byte(`{"hello":"world"}`),
		SeqID:      77,
	}); err != nil {
		t.Fatal(err)
	}
	nativeRep := readReport("nativeToJs")
	if !strings.Contains(fmt.Sprint(nativeRep["raw"]), "pingFromGame") {
		t.Fatalf("unexpected nativeToJs page report: %+v", nativeRep)
	}
	nResp := nextEvent("native_to_js_resp")
	if nResp.ID != 77 || nResp.HandlerName != "pingFromGame" || !strings.Contains(string(nResp.Data), `"acknowledged":true`) {
		t.Fatalf("unexpected native_to_js_resp: id=%d handler=%q data=%q", nResp.ID, nResp.HandlerName, nResp.Data)
	}

	// Answer custom("finished-surveys") via op 0x8E.
	if err := sess.JSResponse(ctx, weboverlay.JSResponseCommand{
		CallbackID:  jsCall.ID,
		Identifier:  "uniwebviewid_1",
		HandlerName: "finished-surveys",
		Data:        []byte(`{"code":0,"done":true}`),
	}); err != nil {
		t.Fatal(err)
	}
	customReply := readReport("customReply")
	if !strings.Contains(fmt.Sprint(customReply["raw"]), `"done":true`) {
		t.Fatalf("unexpected customReply: %+v", customReply)
	}

	// Page calls safariOpen then close.
	ext := nextEvent("open_external")
	if string(ext.URL) != "https://act.laohu.com/ext" {
		t.Fatalf("open_external URL = %q", ext.URL)
	}
	closed := nextEvent("closed")
	if closed.Identifier != "uniwebviewid_1" {
		t.Fatalf("closed identifier = %q", closed.Identifier)
	}
	// The container HWND must already be detached/closed on the game host the
	// moment "closed" (op 0x91) arrives so no black frame or stale surface lingers.
	if overlaywin.ChildOf(ov, host.hwnd) || overlaywin.Visible(ov) {
		t.Fatalf("overlay HWND %#x still visible/attached to host after closed event", ov)
	}

	reportMu.Lock()
	ua := uaHeader
	q := gotQuery
	reportMu.Unlock()
	if !strings.Contains(ua, "sdkname/pcactivtysdk sdkversion/5.159.0") {
		t.Fatalf("missing official UA suffix: %q", ua)
	}
	for _, wantParam := range []string{"uid=u-test-1", "roleid=role-42", "serverid=s1", "roleSign="} {
		if !strings.Contains(q, wantParam) {
			t.Fatalf("survey request query %q missing %q", q, wantParam)
		}
	}

	// Graceful close must exit with zero error (no WebView2 shutdown crash).
	if err := sess.Close(); err != nil {
		t.Fatalf("sess.Close returned error: %v", err)
	}
}

func TestWebOverlayRejectsStaleCreationTime(t *testing.T) {
	if !mygo.WebViewAvailable() {
		t.Skip("Edge WebView2 runtime not available")
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	host := startTestHost(t)
	createdVal, err := overlaywin.ParseCreationTime(host.created)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(testEnvRole, "run")

	var bindCalled bool
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	sess, err := weboverlay.Start(ctx, weboverlay.Config{
		Executable: exe,
		Args:       []string{weboverlay.Mode},
		EmbedWindow: func(context.Context, process.Identity, uintptr, uintptr) error {
			bindCalled = true
			return nil
		},
	}, weboverlay.ContextData{
		GameProcessID:    host.pid,
		GameCreationTime: strconv.FormatUint(createdVal+1, 10),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()
	select {
	case <-sess.Done():
	case <-time.After(15 * time.Second):
		t.Fatal("helper did not exit on stale GameCreationTime")
	}
	if bindCalled {
		t.Fatal("helper attempted bind with stale GameCreationTime")
	}
	if sess.Err() == nil {
		t.Fatal("expected non-nil error on stale GameCreationTime")
	}
}

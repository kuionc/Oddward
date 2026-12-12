// SPDX-License-Identifier: GPL-3.0-or-later
//go:build windows

package sdkhost

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"
	"time"
	"unsafe"

	"github.com/nerv-base/Oddward/internal/cnlogin/cnproto"
	"golang.org/x/sys/windows"
)

type helperCommand struct {
	Action, Pipe string
	Data         []byte
	Count        int
}
type helperResult struct {
	PID      uint32
	Creation uint64
	Window   uintptr
	Data     []byte
	Frames   [][]byte
	Err      string
}
type helperProcess struct {
	t        *testing.T
	cmd      *exec.Cmd
	input    io.WriteCloser
	enc      *json.Encoder
	dec      *json.Decoder
	identity helperResult
}

func startHelper(t *testing.T) *helperProcess {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestSDKHostHelper$")
	cmd.Env = append(os.Environ(), "ODDWARD_SDKHOST_HELPER=1")
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stderr = os.Stderr
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	p := &helperProcess{t: t, cmd: cmd, input: in, enc: json.NewEncoder(in), dec: json.NewDecoder(out)}
	t.Cleanup(func() { in.Close(); cancel(); _ = cmd.Wait() })
	if err = p.dec.Decode(&p.identity); err != nil {
		t.Fatal(err)
	}
	if p.identity.Err != "" {
		t.Fatal(p.identity.Err)
	}
	return p
}
func (p *helperProcess) request(c helperCommand) helperResult {
	p.t.Helper()
	if err := p.enc.Encode(c); err != nil {
		p.t.Fatal(err)
	}
	var r helperResult
	if err := p.dec.Decode(&r); err != nil {
		p.t.Fatal(err)
	}
	return r
}
func (p *helperProcess) ok(c helperCommand) helperResult {
	p.t.Helper()
	r := p.request(c)
	if r.Err != "" {
		p.t.Fatal(r.Err)
	}
	return r
}
func awaitEvent(t *testing.T, h *Host, kind EventKind) Event {
	t.Helper()
	select {
	case e := <-h.Events():
		if e.Kind != kind {
			t.Fatalf("event kind %d want %d (%v)", e.Kind, kind, e.Err)
		}
		return e
	case <-time.After(4 * time.Second):
		t.Fatalf("missing event %d", kind)
		return Event{}
	}
}

func fixtureFrame(op uint32, size int) []byte {
	b := make([]byte, size)
	binary.LittleEndian.PutUint32(b, cnproto.Magic)
	binary.LittleEndian.PutUint32(b[4:], op)
	binary.LittleEndian.PutUint32(b[8:], uint32(size))
	return b
}
func envRequest(pid uint32) []byte {
	b := fixtureFrame(cnproto.OpEnvInit, 796)
	binary.LittleEndian.PutUint32(b[12:], pid)
	writeWide(b[18:], "1289")
	return b
}
func registerRequest(pid uint32, hwnd uintptr) []byte {
	b := fixtureFrame(0, 1244)
	body := b[12:]
	binary.LittleEndian.PutUint32(body, uint32(hwnd))
	writeWide(body[4:], "1289")
	writeWide(body[0x104:], "0123456789abcdefghijklmnopqrstuv")
	writeWide(body[0x204:], "oneSdkConfig.config")
	writeWide(body[0x40c:], "2.0.8.0")
	for i := 12; i < len(b); i++ {
		b[i] ^= byte(pid)
	}
	return b
}
func queryRequest(pid uint32, kind, contextID int32) []byte {
	b := fixtureFrame(40, 532)
	binary.LittleEndian.PutUint32(b[12:], uint32(kind))
	copy(b[16:], "{}\x00")
	binary.LittleEndian.PutUint32(b[12+0x204:], uint32(contextID))
	for i := 12; i < len(b); i++ {
		b[i] ^= byte(pid)
	}
	return b
}

func TestPipeAuthenticatesBoundCreationAndIndependentClient(t *testing.T) {
	h := testHost(t)
	client := startHelper(t)
	other := startHelper(t)
	if err := h.BindGame(client.identity.PID, client.identity.Creation+1); err != ErrIdentity {
		t.Fatalf("creation mismatch accepted: %v", err)
	}
	// Connection metadata is observable before binding; it does not authorize
	// reading frames, and must still identify a foreign client as foreign.
	if pid := h.ConnectedClientPID(); pid != 0 {
		t.Fatalf("unconnected pipe reported pid %d", pid)
	}
	// An unbound connection can queue, but no SDK frame may be read yet.
	other.ok(helperCommand{Action: "connect", Pipe: h.PipeName()})
	if pid := h.ConnectedClientPID(); pid != other.identity.PID {
		t.Fatalf("queued client pid=%d want %d", pid, other.identity.PID)
	}
	other.ok(helperCommand{Action: "write", Data: envRequest(other.identity.PID)})
	select {
	case e := <-h.Events():
		t.Fatalf("unbound event %v", e.Kind)
	default:
	}
	if err := h.BindGame(client.identity.PID, client.identity.Creation); err != nil {
		t.Fatal(err)
	}
	if r := other.request(helperCommand{Action: "read"}); r.Err == "" || len(r.Data) > 0 {
		t.Fatal("wrong process received environment")
	}
	other.ok(helperCommand{Action: "disconnect"})
	client.ok(helperCommand{Action: "connect", Pipe: h.PipeName()})
	client.ok(helperCommand{Action: "write", Data: envRequest(client.identity.PID)})
	env := client.ok(helperCommand{Action: "read"}).Data
	if len(env) != 5668 || binary.LittleEndian.Uint32(env[4:]) != 1001 || !strings.Contains(string(env[12:]), "ArcMoblieNotify|=|") {
		t.Fatal("environment reply mismatch")
	}
	if readWide(env[0x100c:0x1214]) != h.opts.HostExecutable {
		t.Fatal("environment image mismatch")
	}
	client.ok(helperCommand{Action: "write", Data: registerRequest(client.identity.PID, client.identity.Window)})
	registration := awaitEvent(t, h, EventRegistration).Registration
	tail, err := registration.AppKeyTail()
	if err != nil || string(tail[:]) != "ghijklmnopqrstuv" {
		t.Fatal("registration derived tail mismatch")
	}
	clear(tail[:])
	registration.Zero()
	client.ok(helperCommand{Action: "write", Data: queryRequest(client.identity.PID, 1, 77)})
	if q := awaitEvent(t, h, EventQuery).Query; q.Type != 1 || q.ContextID != 77 {
		t.Fatalf("query %+v", q)
	}
	// Reconnecting the same owned SDK process remains supported.
	client.ok(helperCommand{Action: "disconnect"})
	client.ok(helperCommand{Action: "connect", Pipe: h.PipeName()})
	client.ok(helperCommand{Action: "write", Data: queryRequest(client.identity.PID, 2, -1)})
	if q := awaitEvent(t, h, EventQuery).Query; q.Type != 2 || q.ContextID != -1 {
		t.Fatalf("subscription %+v", q)
	}
}

func TestCallbacksReachOwnedWindowInOrder(t *testing.T) {
	h := testHost(t)
	client := startHelper(t)
	if err := h.BindGame(client.identity.PID, client.identity.Creation); err != nil {
		t.Fatal(err)
	}
	client.ok(helperCommand{Action: "connect", Pipe: h.PipeName()})
	client.ok(helperCommand{Action: "write", Data: envRequest(client.identity.PID)})
	client.ok(helperCommand{Action: "read"})
	client.ok(helperCommand{Action: "write", Data: registerRequest(client.identity.PID, client.identity.Window)})
	awaitEvent(t, h, EventRegistration).Registration.Zero()
	id := cnproto.LoginIdentity{GameUID: []byte("game-user"), GameToken: []byte("game-token"), ChannelUID: []byte("channel-user"), ChannelToken: []byte("channel-token"), Info: []byte(`{"synthetic":true}`)}
	defer id.Zero()
	if err := h.SendLogin(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	if err := h.Reply(context.Background(), cnproto.PreLoginReply{Code: 0, ContextID: 77, Body: []byte(`{"code":0}`)}); err != nil {
		t.Fatal(err)
	}
	frames := client.ok(helperCommand{Action: "callbacks", Count: 3}).Frames
	for i, op := range []uint32{0x40d, 2, 49} {
		if binary.LittleEndian.Uint32(frames[i][4:]) != op {
			t.Errorf("callback %d order", i)
		}
	}
	for _, b := range frames {
		for i := 12; i < len(b); i++ {
			b[i] ^= byte(os.Getpid())
		}
	}
	if string(frames[1][12:21]) != "game-user" || binary.LittleEndian.Uint32(frames[2][24:]) != 77 {
		t.Fatal("callback payload mismatch")
	}
	client.ok(helperCommand{Action: "destroy-window"})
	if err := h.SendLogin(context.Background(), id); err != ErrIdentity {
		t.Fatalf("destroyed HWND accepted: %v", err)
	}
}

func TestCloseCancelsPendingPipeRead(t *testing.T) {
	h := testHost(t)
	client := startHelper(t)
	if err := h.BindGame(client.identity.PID, client.identity.Creation); err != nil {
		t.Fatal(err)
	}
	client.ok(helperCommand{Action: "connect", Pipe: h.PipeName()})
	client.ok(helperCommand{Action: "write", Data: envRequest(client.identity.PID)})
	client.ok(helperCommand{Action: "read"})
	done := make(chan error, 1)
	go func() { done <- h.Close() }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("pending overlapped read prevented Close")
	}
	if r := client.request(helperCommand{Action: "read"}); r.Err == "" {
		t.Fatal("client pipe survived Close")
	}
}

func TestPipeRejectsOversizedMessageAndReportsFailure(t *testing.T) {
	h := testHost(t)
	client := startHelper(t)
	if err := h.BindGame(client.identity.PID, client.identity.Creation); err != nil {
		t.Fatal(err)
	}
	client.ok(helperCommand{Action: "connect", Pipe: h.PipeName()})
	_ = client.request(helperCommand{Action: "write", Data: fixtureFrame(999, 65537)})
	e := awaitEvent(t, h, EventFailure)
	if e.Err == nil {
		t.Fatal("missing protocol failure")
	}
	if windowPID(h.hwnd) != uint32(os.Getpid()) {
		t.Fatal("protocol failure destroyed active host")
	}
}

func openWebViewRequest(pid uint32, rawURL, id string) []byte {
	b := fixtureFrame(cnproto.OpOpenWebView, cnproto.OpenWebViewSize)
	copy(b[0x000C:0x200C], rawURL)
	copy(b[0x300C:0x304C], id)
	for i := 12; i < len(b); i++ {
		b[i] ^= byte(pid)
	}
	return b
}

func openURLRequest(pid uint32, rawURL string) []byte {
	b := fixtureFrame(cnproto.OpOpenURL, cnproto.OpenURLSize)
	b[0x0C] = 1
	copy(b[0x0E:0x280E], rawURL)
	for i := 12; i < len(b); i++ {
		b[i] ^= byte(pid)
	}
	return b
}

func openDlgRequest(pid uint32, dlgType uint32) []byte {
	b := fixtureFrame(cnproto.OpOpenDlg, cnproto.OpenDlgSize)
	binary.LittleEndian.PutUint32(b[0x0C:], dlgType)
	for i := 12; i < len(b); i++ {
		b[i] ^= byte(pid)
	}
	return b
}

func pipeResizeRequest(newSize uint32) []byte {
	b := fixtureFrame(cnproto.OpPipeResize, cnproto.PipeResizeSize)
	binary.LittleEndian.PutUint32(b[0x0C:], newSize)
	return b
}

func gamesUserInfoRequest(pid uint32, bodyJSON string) []byte {
	b := fixtureFrame(cnproto.OpSetGamesUserInfo, cnproto.SetGamesUserInfoSize)
	copy(b[cnproto.HeaderSize:], bodyJSON)
	for i := 12; i < len(b); i++ {
		b[i] ^= byte(pid)
	}
	return b
}

func activitySetupRequest(pid uint32, bodyJSON string) []byte {
	frameLen := len(bodyJSON) + 0x11
	b := fixtureFrame(cnproto.OpSetUpEx, frameLen)
	binary.LittleEndian.PutUint32(b[cnproto.HeaderSize:], uint32(len(bodyJSON)))
	copy(b[cnproto.HeaderSize+4:], bodyJSON)
	for i := 12; i < len(b); i++ {
		b[i] ^= byte(pid)
	}
	return b
}

func webViewControlRequest(pid uint32, id string, action int32, method, params string, seq uint32) []byte {
	b := fixtureFrame(cnproto.OpWebViewControl, cnproto.WebViewControlSize)
	copy(b[0x000C:0x004C], id)
	binary.LittleEndian.PutUint32(b[0x004C:], uint32(action))
	copy(b[0x0050:0x0450], method)
	copy(b[0x0450:0x0C50], params)
	binary.LittleEndian.PutUint32(b[0x0C50:], seq)
	for i := 12; i < len(b); i++ {
		b[i] ^= byte(pid)
	}
	return b
}

func jsResponseRequest(pid uint32, callbackID uint32, id, handler, data string) []byte {
	bodyLen := len(data) + 0xC9
	frameLen := bodyLen + 0x11
	b := fixtureFrame(cnproto.OpSendResponseToJS, frameLen)
	binary.LittleEndian.PutUint32(b[0x0C:], uint32(bodyLen))
	binary.LittleEndian.PutUint32(b[0x10:], callbackID)
	copy(b[0x14:0x54], id)
	copy(b[0x54:0xD4], handler)
	copy(b[0xD4:], data)
	for i := 12; i < len(b); i++ {
		b[i] ^= byte(pid)
	}
	return b
}

func TestWebEventOpsResizeAndLifecycleCallbacks(t *testing.T) {
	h := testHost(t)
	client := startHelper(t)
	if err := h.BindGame(client.identity.PID, client.identity.Creation); err != nil {
		t.Fatal(err)
	}
	client.ok(helperCommand{Action: "connect", Pipe: h.PipeName()})
	client.ok(helperCommand{Action: "write", Data: envRequest(client.identity.PID)})
	client.ok(helperCommand{Action: "read"})
	client.ok(helperCommand{Action: "write", Data: registerRequest(client.identity.PID, client.identity.Window)})
	awaitEvent(t, h, EventRegistration).Registration.Zero()

	// 1) op 0x73 games user info & op 0xA5 activity setup.
	client.ok(helperCommand{Action: "write", Data: gamesUserInfoRequest(client.identity.PID, `{"roleId":"r1","serverId":"s1"}`)})
	evUser := awaitEvent(t, h, EventGamesUserInfo)
	if string(evUser.Payload) != `{"roleId":"r1","serverId":"s1"}` {
		t.Fatalf("user info payload = %q", evUser.Payload)
	}
	evUser.Zero()

	client.ok(helperCommand{Action: "write", Data: activitySetupRequest(client.identity.PID, `{"sdkVersion":"5.159.0"}`)})
	evSetup := awaitEvent(t, h, EventActivitySetup)
	if string(evSetup.Payload) != `{"sdkVersion":"5.159.0"}` {
		t.Fatalf("activity setup payload = %q", evSetup.Payload)
	}
	evSetup.Zero()

	// 2) op 0x77 webview URL -> EventOpenURL + op 0x90/0x8D/0x8F/0x91 callbacks via WM_COPYDATA.
	const eventURL = "https://act.example.com/event?ticket=synthetic"
	client.ok(helperCommand{Action: "write", Data: openWebViewRequest(client.identity.PID, eventURL, "uniwebviewid_1")})
	ev := awaitEvent(t, h, EventOpenURL)
	if string(ev.OpenURL.URL) != eventURL || ev.OpenURL.Identifier != "uniwebviewid_1" || !ev.OpenURL.WebView {
		t.Fatalf("unexpected webview event: url=%q id=%q webview=%v", ev.OpenURL.URL, ev.OpenURL.Identifier, ev.OpenURL.WebView)
	}
	ev.Zero()

	if err := h.SendWebViewOpened(context.Background(), "uniwebviewid_1"); err != nil {
		t.Fatalf("SendWebViewOpened: %v", err)
	}
	if err := h.SendJSCallGame(context.Background(), 5, "uniwebviewid_1", "finished-surveys", []byte(`{"id":"1"}`)); err != nil {
		t.Fatalf("SendJSCallGame: %v", err)
	}
	if err := h.SendNativeToJSResp(context.Background(), 9, "uniwebviewid_1", "nativeToJs", []byte(`{"ok":true}`)); err != nil {
		t.Fatalf("SendNativeToJSResp: %v", err)
	}
	if err := h.SendWebViewClosed(context.Background(), "uniwebviewid_1"); err != nil {
		t.Fatalf("SendWebViewClosed: %v", err)
	}
	frames := client.ok(helperCommand{Action: "callbacks", Count: 4}).Frames
	wantOps := []uint32{cnproto.OpWebViewOpened, cnproto.OpJSCallGame, cnproto.OpNativeToJSResp, cnproto.OpWebViewClosed}
	for i, want := range wantOps {
		if got := binary.LittleEndian.Uint32(frames[i][4:]); got != want {
			t.Fatalf("callback[%d] op = %#x, want %#x", i, got, want)
		}
		for j := 12; j < len(frames[i]); j++ {
			frames[i][j] ^= byte(os.Getpid())
		}
	}
	if got := strings.TrimRight(string(frames[0][12:]), "\x00"); got != "uniwebviewid_1" {
		t.Fatalf("opened id = %q", got)
	}
	if binary.LittleEndian.Uint32(frames[1][0x10:]) != 5 || strings.TrimRight(string(frames[1][0x54:0xD4]), "\x00") != "finished-surveys" || strings.TrimRight(string(frames[1][0xD4:]), "\x00") != `{"id":"1"}` {
		t.Fatalf("js call game frame mismatch")
	}
	if binary.LittleEndian.Uint32(frames[2][0x10:]) != 9 || strings.TrimRight(string(frames[2][0xD4:]), "\x00") != `{"ok":true}` {
		t.Fatalf("nativeToJs resp frame mismatch")
	}
	if got := strings.TrimRight(string(frames[3][12:]), "\x00"); got != "uniwebviewid_1" {
		t.Fatalf("closed id = %q", got)
	}

	// 3) op 0x78 webview control & op 0x8E sendResponseToJs.
	client.ok(helperCommand{Action: "write", Data: webViewControlRequest(client.identity.PID, "uniwebviewid_1", cnproto.WebActionNativeToJS, "refresh", `{"k":1}`, 12)})
	evCtrl := awaitEvent(t, h, EventWebViewControl)
	if evCtrl.WebControl.Identifier != "uniwebviewid_1" || evCtrl.WebControl.Action != cnproto.WebActionNativeToJS || evCtrl.WebControl.Method != "refresh" || string(evCtrl.WebControl.Params) != `{"k":1}` || evCtrl.WebControl.SeqID != 12 {
		t.Fatalf("unexpected control event: %+v", evCtrl.WebControl)
	}
	evCtrl.Zero()

	client.ok(helperCommand{Action: "write", Data: jsResponseRequest(client.identity.PID, 5, "uniwebviewid_1", "finished-surveys", `{"code":0}`)})
	evResp := awaitEvent(t, h, EventJSResponse)
	if evResp.JSResponse.CallbackID != 5 || evResp.JSResponse.HandlerName != "finished-surveys" || string(evResp.JSResponse.Data) != `{"code":0}` {
		t.Fatalf("unexpected js response event")
	}
	evResp.Zero()

	// 4) Disallowed scheme is refused without breaking the pipe; subsequent ops succeed.
	client.ok(helperCommand{Action: "write", Data: openWebViewRequest(client.identity.PID, "file:///C:/Windows/win.ini", "uniwebviewid_bad")})
	client.ok(helperCommand{Action: "write", Data: openURLRequest(client.identity.PID, "https://games.example.com/open")})
	ev2 := awaitEvent(t, h, EventOpenURL)
	if string(ev2.OpenURL.URL) != "https://games.example.com/open" || ev2.OpenURL.WebView {
		t.Fatalf("unexpected openURL event: url=%q webview=%v", ev2.OpenURL.URL, ev2.OpenURL.WebView)
	}
	ev2.Zero()

	// 5) op 0x27 dlgType=5 opens compliance page with top bar.
	client.ok(helperCommand{Action: "write", Data: openDlgRequest(client.identity.PID, cnproto.DlgComplianceWebView)})
	ev3 := awaitEvent(t, h, EventOpenURL)
	if string(ev3.OpenURL.URL) != cnproto.ComplianceProtocolURL || ev3.OpenURL.WebView || !ev3.OpenURL.ShowTopBar {
		t.Fatalf("unexpected compliance event: url=%q webview=%v topbar=%v", ev3.OpenURL.URL, ev3.OpenURL.WebView, ev3.OpenURL.ShowTopBar)
	}
	ev3.Zero()

	// 6) op 0x3EA expands pipe buffer so >64KiB frames do not drop the connection.
	client.ok(helperCommand{Action: "write", Data: pipeResizeRequest(128 << 10)})
	client.ok(helperCommand{Action: "write", Data: fixtureFrame(0x76, 70000)})
	client.ok(helperCommand{Action: "write", Data: queryRequest(client.identity.PID, 1, 91)})
	if q := awaitEvent(t, h, EventQuery).Query; q.Type != 1 || q.ContextID != 91 {
		t.Fatalf("query after resized frame = %+v", q)
	}
}

func TestSDKHostHelper(t *testing.T) {
	if os.Getenv("ODDWARD_SDKHOST_HELPER") != "1" {
		return
	}
	runSDKHelper()
	os.Exit(0)
}

var helperFrames = make(chan []byte, 16)
var helperProc = windows.NewCallback(func(hwnd, msg, wparam, lparam uintptr) uintptr {
	if msg == wmCopyData {
		data := (*copyData)(unsafe.Add(nil, lparam))
		if data.Tag != cnproto.CopyDataTag || data.Size < 12 || data.Size > 65536 || windowPID(wparam) == 0 {
			return 0
		}
		packet := append([]byte(nil), unsafe.Slice(data.Data, int(data.Size))...)
		helperFrames <- packet
		return 1
	}
	if msg == wmClose {
		winDestroyWindow.Call(hwnd)
		return 0
	}
	if msg == wmDestroy {
		winPostQuit.Call(0)
		return 0
	}
	r, _, _ := winDefWindowProc.Call(hwnd, msg, wparam, lparam)
	return r
})

func runSDKHelper() {
	enc, dec := json.NewEncoder(os.Stdout), json.NewDecoder(os.Stdin)
	windowReady := make(chan uintptr, 1)
	windowDone := make(chan struct{})
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		defer close(windowDone)
		class, _ := windows.UTF16PtrFromString(fmt.Sprintf("Oddward.SDK.Test.%d", os.Getpid()))
		module, _, _ := winModuleHandle.Call(0)
		wc := windowClass{Proc: helperProc, Instance: module, Name: class}
		wc.Size = uint32(unsafe.Sizeof(wc))
		winRegisterClass.Call(uintptr(unsafe.Pointer(&wc)))
		defer winUnregisterClass.Call(uintptr(unsafe.Pointer(class)), module)
		hwnd, _, _ := winCreateWindow.Call(0, uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(class)), 0, 0, 0, 0, 0, 0, 0, module, 0)
		windowReady <- hwnd
		if hwnd == 0 {
			return
		}
		var m windowMessage
		for {
			r, _, _ := winGetMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
			if int32(r) <= 0 {
				return
			}
			winDispatchMessage.Call(uintptr(unsafe.Pointer(&m)))
		}
	}()
	hwnd := <-windowReady
	created, err := processCreation(uint32(os.Getpid()))
	first := helperResult{PID: uint32(os.Getpid()), Creation: created, Window: hwnd}
	if err != nil || hwnd == 0 {
		first.Err = "helper initialization failed"
	}
	enc.Encode(first)
	var pipe windows.Handle
	defer func() {
		if pipe != 0 {
			windows.CloseHandle(pipe)
		}
		if hwnd != 0 {
			winPostMessage.Call(hwnd, wmClose, 0, 0)
		}
		<-windowDone
	}()
	for {
		var c helperCommand
		if err := dec.Decode(&c); err != nil {
			return
		}
		r := helperResult{}
		var err error
		switch c.Action {
		case "connect":
			name, _ := windows.UTF16PtrFromString(`\\.\pipe\` + c.Pipe)
			deadline := time.Now().Add(2 * time.Second)
			for {
				pipe, err = windows.CreateFile(name, windows.GENERIC_READ|windows.GENERIC_WRITE, 0, nil, windows.OPEN_EXISTING, 0, 0)
				if err != windows.ERROR_PIPE_BUSY || time.Now().After(deadline) {
					break
				}
				runtime.Gosched()
			}
			if err == nil {
				mode := uint32(windows.PIPE_READMODE_MESSAGE)
				err = windows.SetNamedPipeHandleState(pipe, &mode, nil, nil)
			}
		case "write":
			var n uint32
			err = windows.WriteFile(pipe, c.Data, &n, nil)
		case "read":
			b := make([]byte, 65536)
			var n uint32
			err = windows.ReadFile(pipe, b, &n, nil)
			r.Data = b[:n]
		case "disconnect":
			if pipe != 0 {
				err = windows.CloseHandle(pipe)
				pipe = 0
			}
		case "callbacks":
			for i := 0; i < c.Count; i++ {
				select {
				case b := <-helperFrames:
					r.Frames = append(r.Frames, b)
				case <-time.After(5 * time.Second):
					err = fmt.Errorf("callback timeout")
				}
			}
		case "destroy-window":
			winPostMessage.Call(hwnd, wmClose, 0, 0)
			<-windowDone
			hwnd = 0
		default:
			err = fmt.Errorf("unknown helper action")
		}
		if err != nil {
			r.Err = err.Error()
		}
		enc.Encode(r)
	}
}

// SPDX-License-Identifier: GPL-3.0-or-later

package cnproto

import (
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func makeOpenWebViewFrame(pid uint32, rawURL, identifier string, seq uint32) []byte {
	b := header(OpOpenWebView, OpenWebViewSize)
	copy(b[0x000C:0x200C], rawURL)
	copy(b[0x300C:0x304C], identifier)
	binary.LittleEndian.PutUint32(b[0x304C:], seq)
	obfuscate(b, pid)
	return b
}

func makeOpenURLFrame(pid uint32, rawURL string, sysBrowser, topBar byte) []byte {
	b := header(OpOpenURL, OpenURLSize)
	b[0x0C] = sysBrowser
	b[0x0D] = topBar
	copy(b[0x0E:0x280E], rawURL)
	obfuscate(b, pid)
	return b
}

func makeOpenDlgFrame(pid uint32, dlgType uint32) []byte {
	b := header(OpOpenDlg, OpenDlgSize)
	binary.LittleEndian.PutUint32(b[0x0C:], dlgType)
	obfuscate(b, pid)
	return b
}

func makePipeResizeFrame(newSize uint32) []byte {
	b := header(OpPipeResize, PipeResizeSize)
	binary.LittleEndian.PutUint32(b[0x0C:], newSize)
	return b
}

func TestParseOpenWebView(t *testing.T) {
	const rawURL = "https://act.example.com/event?ticket=synthetic-secret-token"
	frame := makeOpenWebViewFrame(testGamePID, rawURL, "uniwebviewid_1", 7)

	got, err := ParseOpenWebView(frame, testGamePID)
	if err != nil {
		t.Fatalf("ParseOpenWebView: %v", err)
	}
	defer got.Zero()

	if string(got.URL) != rawURL {
		t.Fatalf("URL = %q, want %q", got.URL, rawURL)
	}
	if got.Identifier != "uniwebviewid_1" || !got.WebView {
		t.Fatalf("identifier=%q webview=%v", got.Identifier, got.WebView)
	}
	// Redaction check: secret query parameters must never format into logs.
	for _, formatted := range []string{
		fmt.Sprint(got),
		fmt.Sprintf("%v", got),
		fmt.Sprintf("%+v", got),
		fmt.Sprintf("%#v", got),
		fmt.Sprintf("%q", got),
	} {
		if strings.Contains(formatted, "synthetic-secret-token") || strings.Contains(formatted, "act.example.com") {
			t.Fatalf("OpenURLRequest leaked URL in formatting: %s", formatted)
		}
	}
}

func TestParseOpenWebViewRejectsBadSchemesWithoutLeaking(t *testing.T) {
	for _, bad := range []string{
		"",
		"file:///C:/Windows/win.ini",
		"javascript:alert(1)",
		"ms-msdt:/id",
		"https://act.example.com/bad\r\nheader",
		"https://",
	} {
		frame := makeOpenWebViewFrame(testGamePID, bad, "uniwebviewid_1", 1)
		if _, err := ParseOpenWebView(frame, testGamePID); err == nil {
			t.Errorf("accepted bad URL %q", bad)
		} else if bad != "" && strings.Contains(err.Error(), bad) {
			t.Errorf("error leaked rejected URL %q: %v", bad, err)
		}
	}
}

func TestParseOpenURL(t *testing.T) {
	const rawURL = "https://games.example.com/notice?id=12"
	frame := makeOpenURLFrame(testGamePID, rawURL, 1, 0)
	got, err := ParseOpenURL(frame, testGamePID)
	if err != nil {
		t.Fatalf("ParseOpenURL: %v", err)
	}
	defer got.Zero()
	if string(got.URL) != rawURL || got.WebView || got.Identifier != "" {
		t.Fatalf("got = URL:%q WebView:%v ID:%q", got.URL, got.WebView, got.Identifier)
	}
}

func TestParseOpenDlg(t *testing.T) {
	frame := makeOpenDlgFrame(testGamePID, DlgComplianceWebView)
	dlg, err := ParseOpenDlg(frame, testGamePID)
	if err != nil {
		t.Fatalf("ParseOpenDlg: %v", err)
	}
	if dlg != DlgComplianceWebView {
		t.Fatalf("dlg = %d, want %d", dlg, DlgComplianceWebView)
	}
}

func TestParsePipeResize(t *testing.T) {
	size, err := ParsePipeResize(makePipeResizeFrame(256 << 10))
	if err != nil {
		t.Fatalf("ParsePipeResize: %v", err)
	}
	if size != 256<<10 {
		t.Fatalf("size = %d, want %d", size, 256<<10)
	}
	for _, bad := range []uint32{0, HeaderSize - 1, MaxResizedFrameSize + 1} {
		if _, err := ParsePipeResize(makePipeResizeFrame(bad)); !errors.Is(err, ErrFrame) {
			t.Errorf("bad size %d: err = %v, want ErrFrame", bad, err)
		}
	}
}

func TestBuildWebViewLifecyclePackets(t *testing.T) {
	const hostPID uint32 = 0x1234
	opened, err := BuildWebViewOpenedPacket("uniwebviewid_1", hostPID)
	if err != nil {
		t.Fatalf("BuildWebViewOpenedPacket: %v", err)
	}
	closed, err := BuildWebViewClosedPacket("uniwebviewid_1", hostPID)
	if err != nil {
		t.Fatalf("BuildWebViewClosedPacket: %v", err)
	}
	for _, tc := range []struct {
		name string
		pkt  []byte
		op   uint32
	}{
		{"opened", opened, OpWebViewOpened},
		{"closed", closed, OpWebViewClosed},
	} {
		if len(tc.pkt) != WebViewEventSize {
			t.Fatalf("%s len = %d, want %d", tc.name, len(tc.pkt), WebViewEventSize)
		}
		h, err := ParseHeader(tc.pkt)
		if err != nil || h.Op != tc.op || h.Length != WebViewEventSize {
			t.Fatalf("%s header = %+v err=%v", tc.name, h, err)
		}
		plain := append([]byte(nil), tc.pkt...)
		obfuscate(plain, hostPID)
		if got := cstr(plain[HeaderSize:]); got != "uniwebviewid_1" {
			t.Fatalf("%s id = %q, want uniwebviewid_1", tc.name, got)
		}
		if !allZero(plain[HeaderSize+len("uniwebviewid_1"):]) {
			t.Fatalf("%s trailing bytes not zeroed", tc.name)
		}
	}
	if _, err := BuildWebViewOpenedPacket(strings.Repeat("x", MaxWebViewIDBytes+1), hostPID); !errors.Is(err, ErrValue) {
		t.Fatalf("oversize id err = %v, want ErrValue", err)
	}
	if _, err := BuildWebViewClosedPacket("ok", 0); !errors.Is(err, ErrValue) {
		t.Fatalf("zero hostPID err = %v, want ErrValue", err)
	}
}

func TestParseHeaderWithLimitAllowsResizedFrames(t *testing.T) {
	big := header(0x76, MaxFrameSize+4096)
	if _, err := ParseHeader(big); !errors.Is(err, ErrFrame) {
		t.Fatalf("default ParseHeader accepted oversized frame: %v", err)
	}
	h, err := ParseHeaderWithLimit(big, MaxFrameSize+4096)
	if err != nil || h.Op != 0x76 || h.Length != MaxFrameSize+4096 {
		t.Fatalf("ParseHeaderWithLimit = %+v err=%v", h, err)
	}
}

func TestParseOpenWebViewExtractsExtraTypeAndDeeplink(t *testing.T) {
	const rawURL = "https://act.example.com/event"
	b := header(OpOpenWebView, OpenWebViewSize)
	copy(b[0x000C:0x200C], rawURL)
	copy(b[0x200C:0x280C], `{"deeplink":true,"percent":0.8}`)
	copy(b[0x280C:0x300C], `{"type":"surveys"}`)
	copy(b[0x300C:0x304C], "uniwebviewid_9")
	obfuscate(b, testGamePID)

	got, err := ParseOpenWebView(b, testGamePID)
	if err != nil {
		t.Fatalf("ParseOpenWebView: %v", err)
	}
	defer got.Zero()
	if !got.OpenInSystemBrowser {
		t.Fatal("deeplink extraJson did not set OpenInSystemBrowser")
	}
	if string(got.ExtraJSON) != `{"deeplink":true,"percent":0.8}` {
		t.Fatalf("ExtraJSON = %q", got.ExtraJSON)
	}
	if string(got.TypeJSON) != `{"type":"surveys"}` {
		t.Fatalf("TypeJSON = %q", got.TypeJSON)
	}
}

func TestParseGamesUserInfoAndActivitySetup(t *testing.T) {
	userFrame := header(OpSetGamesUserInfo, SetGamesUserInfoSize)
	const userJSON = `{"roleId":"10001","serverId":"2","roleName":"Tester"}`
	copy(userFrame[HeaderSize:], userJSON)
	obfuscate(userFrame, testGamePID)
	gotUser, err := ParseGamesUserInfo(userFrame, testGamePID)
	if err != nil {
		t.Fatalf("ParseGamesUserInfo: %v", err)
	}
	if string(gotUser) != userJSON {
		t.Fatalf("user json = %q, want %q", gotUser, userJSON)
	}

	const setupJSON = `{"sdkVersion":"5.159.0","gameLanguage":"zh_CN"}`
	setupFrame := header(OpSetUpEx, len(setupJSON)+0x11)
	binary.LittleEndian.PutUint32(setupFrame[HeaderSize:], uint32(len(setupJSON)))
	copy(setupFrame[HeaderSize+4:], setupJSON)
	obfuscate(setupFrame, testGamePID)
	gotSetup, err := ParseActivitySetup(setupFrame, testGamePID)
	if err != nil {
		t.Fatalf("ParseActivitySetup: %v", err)
	}
	if string(gotSetup) != setupJSON {
		t.Fatalf("setup json = %q, want %q", gotSetup, setupJSON)
	}
}

func TestParseWebViewControlAndJSBridgeRoundTrip(t *testing.T) {
	ctrl := header(OpWebViewControl, WebViewControlSize)
	copy(ctrl[0x000C:0x004C], "uniwebviewid_1")
	binary.LittleEndian.PutUint32(ctrl[0x004C:], uint32(WebActionNativeToJS))
	copy(ctrl[0x0050:0x0450], "refreshRewards")
	copy(ctrl[0x0450:0x0C50], `{"point":10}`)
	binary.LittleEndian.PutUint32(ctrl[0x0C50:], 77)
	obfuscate(ctrl, testGamePID)

	gotCtrl, err := ParseWebViewControl(ctrl, testGamePID)
	if err != nil {
		t.Fatalf("ParseWebViewControl: %v", err)
	}
	defer gotCtrl.Zero()
	if gotCtrl.Identifier != "uniwebviewid_1" || gotCtrl.Action != WebActionNativeToJS || gotCtrl.Method != "refreshRewards" || string(gotCtrl.Params) != `{"point":10}` || gotCtrl.SeqID != 77 {
		t.Fatalf("control mismatch: %+v", gotCtrl)
	}
	if s := fmt.Sprintf("%+v", gotCtrl); strings.Contains(s, "refreshRewards") || strings.Contains(s, "point") {
		t.Fatalf("WebViewControl leaked fields: %s", s)
	}

	// Build op 0x8D and verify exact binary layout + obfuscation.
	const hostPID uint32 = 0x4567
	pkt8D, err := BuildJSCallGamePacket(9, "uniwebviewid_1", "finished-surveys", []byte(`{"done":true}`), hostPID)
	if err != nil {
		t.Fatalf("BuildJSCallGamePacket: %v", err)
	}
	wantBodyLen := len(`{"done":true}`) + 0xC9
	if len(pkt8D) != wantBodyLen+0x11 {
		t.Fatalf("op 0x8D len = %d, want %d", len(pkt8D), wantBodyLen+0x11)
	}
	plain := append([]byte(nil), pkt8D...)
	obfuscate(plain, hostPID)
	if binary.LittleEndian.Uint32(plain[4:]) != OpJSCallGame ||
		binary.LittleEndian.Uint32(plain[0x0C:]) != uint32(wantBodyLen) ||
		binary.LittleEndian.Uint32(plain[0x10:]) != 9 ||
		cstr(plain[0x14:0x54]) != "uniwebviewid_1" ||
		cstr(plain[0x54:0xD4]) != "finished-surveys" ||
		cstr(plain[0xD4:]) != `{"done":true}` {
		t.Fatal("op 0x8D layout mismatch")
	}

	// Convert op 0x8D layout to op 0x8E and verify ParseJSResponse decodes it symmetrically.
	pkt8E := append([]byte(nil), pkt8D...)
	obfuscate(pkt8E, hostPID)
	binary.LittleEndian.PutUint32(pkt8E[4:], OpSendResponseToJS)
	obfuscate(pkt8E, testGamePID)
	resp, err := ParseJSResponse(pkt8E, testGamePID)
	if err != nil {
		t.Fatalf("ParseJSResponse: %v", err)
	}
	defer resp.Zero()
	if resp.CallbackID != 9 || resp.Identifier != "uniwebviewid_1" || resp.HandlerName != "finished-surveys" || string(resp.Data) != `{"done":true}` {
		t.Fatalf("ParseJSResponse mismatch: id=%d ident=%q handler=%q data=%q", resp.CallbackID, resp.Identifier, resp.HandlerName, resp.Data)
	}

	// Build op 0x8F and check header op.
	pkt8F, err := BuildNativeToJSRespPacket(77, "uniwebviewid_1", "refreshRewards", []byte(`{"ok":true}`), hostPID)
	if err != nil {
		t.Fatalf("BuildNativeToJSRespPacket: %v", err)
	}
	if binary.LittleEndian.Uint32(pkt8F[4:]) != OpNativeToJSResp {
		t.Fatalf("op 0x8F op = %#x", binary.LittleEndian.Uint32(pkt8F[4:]))
	}
}

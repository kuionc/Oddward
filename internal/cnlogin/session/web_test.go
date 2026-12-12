// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package session

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nerv-base/Oddward/internal/cnlogin/broker"
	"github.com/nerv-base/Oddward/internal/cnlogin/cnproto"
	"github.com/nerv-base/Oddward/internal/cnlogin/sdkhost"
	"github.com/nerv-base/Oddward/internal/cnlogin/weboverlay"
)

type fakeWebUI struct {
	events    chan weboverlay.Event
	contexts  chan weboverlay.ContextData
	opens     chan weboverlay.OpenCommand
	controls  chan weboverlay.ControlCommand
	responses chan weboverlay.JSResponseCommand
	closed    atomic.Bool
	closeOnce sync.Once
}

func newFakeWebUI() *fakeWebUI {
	return &fakeWebUI{
		events:    make(chan weboverlay.Event, 16),
		contexts:  make(chan weboverlay.ContextData, 16),
		opens:     make(chan weboverlay.OpenCommand, 16),
		controls:  make(chan weboverlay.ControlCommand, 16),
		responses: make(chan weboverlay.JSResponseCommand, 16),
	}
}

func (f *fakeWebUI) UpdateContext(_ context.Context, data weboverlay.ContextData) error {
	cp := data
	cp.UserInfoJSON = append([]byte(nil), data.UserInfoJSON...)
	cp.SetupJSON = append([]byte(nil), data.SetupJSON...)
	f.contexts <- cp
	return nil
}
func (f *fakeWebUI) Open(_ context.Context, cmd weboverlay.OpenCommand) error {
	cp := cmd
	cp.URL = append([]byte(nil), cmd.URL...)
	cp.ExtraJSON = append([]byte(nil), cmd.ExtraJSON...)
	cp.TypeJSON = append([]byte(nil), cmd.TypeJSON...)
	f.opens <- cp
	return nil
}
func (f *fakeWebUI) Control(_ context.Context, cmd weboverlay.ControlCommand) error {
	cp := cmd
	cp.Params = append([]byte(nil), cmd.Params...)
	f.controls <- cp
	return nil
}
func (f *fakeWebUI) JSResponse(_ context.Context, cmd weboverlay.JSResponseCommand) error {
	cp := cmd
	cp.Data = append([]byte(nil), cmd.Data...)
	f.responses <- cp
	return nil
}
func (f *fakeWebUI) Events() <-chan weboverlay.Event { return f.events }
func (f *fakeWebUI) Close() error {
	f.closeOnce.Do(func() {
		f.closed.Store(true)
		close(f.events)
	})
	return nil
}

func TestSessionOpensInGameWebEventAndReleasesWebViewLatch(t *testing.T) {
	opened := make(chan string, 4)
	store := newFakeAccounts()
	store.ack = true
	rig := newRig(t, store, testPreLoginOK, func(d *deps) {
		d.openURL = func(u string) { opened <- u }
	})
	rig.register(t)

	// 1) WebView event (op 0x77) without WebUI helper: falls back to system browser + op 0x90 & 0x91.
	const eventURL = "https://act.example.com/survey?id=42"
	rig.host.events <- HostEvent{
		Kind: HostOpenURL,
		OpenURL: cnproto.OpenURLRequest{
			URL:        []byte(eventURL),
			Identifier: "uniwebviewid_1",
			WebView:    true,
		},
	}
	select {
	case got := <-opened:
		if got != eventURL {
			t.Fatalf("opened URL = %q, want %q", got, eventURL)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("in-game web event URL was not opened")
	}
	if id := <-rig.host.webviewOpened; id != "uniwebviewid_1" {
		t.Fatalf("webview opened id = %q", id)
	}
	if id := <-rig.host.webviewClosed; id != "uniwebviewid_1" {
		t.Fatalf("webview closed id = %q, want uniwebviewid_1", id)
	}

	// 2) Non-webview URL (op 0x10 / op 0x27 compliance): opens URL without latch release.
	const directURL = "https://safestatic.games.laohu.com/www/protocolList.html"
	rig.host.events <- HostEvent{
		Kind: HostOpenURL,
		OpenURL: cnproto.OpenURLRequest{
			URL:     []byte(directURL),
			WebView: false,
		},
	}
	select {
	case got := <-opened:
		if got != directURL {
			t.Fatalf("opened direct URL = %q, want %q", got, directURL)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("direct URL was not opened")
	}
	select {
	case id := <-rig.host.webviewClosed:
		t.Fatalf("unexpected webview close for non-webview URL: %q", id)
	case <-time.After(100 * time.Millisecond):
	}

	// 3) Disallowed scheme (defense in depth): ignored completely.
	rig.host.events <- HostEvent{
		Kind: HostOpenURL,
		OpenURL: cnproto.OpenURLRequest{
			URL:        []byte("javascript:alert(1)"),
			Identifier: "uniwebviewid_bad",
			WebView:    true,
		},
	}
	select {
	case got := <-opened:
		t.Fatalf("disallowed URL was opened: %q", got)
	case id := <-rig.host.webviewClosed:
		t.Fatalf("disallowed URL released latch: %q", id)
	case <-time.After(120 * time.Millisecond):
	}
}

func TestSessionEmbeddedWebOverlayFullBridgeLifecycle(t *testing.T) {
	extOpened := make(chan string, 4)
	wui := newFakeWebUI()
	var initCtx weboverlay.ContextData
	var webUILifetimeCtx context.Context
	var starts atomic.Int32

	store := newFakeAccounts()
	store.ack = true
	rig := newRig(t, store, testPreLoginOK, func(d *deps) {
		d.openURL = func(u string) { extOpened <- u }
		d.webUI = func(ctx context.Context, initial weboverlay.ContextData) (WebUI, error) {
			starts.Add(1)
			webUILifetimeCtx = ctx
			initCtx = initial
			initCtx.UserInfoJSON = append([]byte(nil), initial.UserInfoJSON...)
			initCtx.SetupJSON = append([]byte(nil), initial.SetupJSON...)
			return wui, nil
		}
	})
	rig.register(t)

	// Send op 0x73 + op 0xA5 before opening activity.
	rig.host.events <- HostEvent{Kind: HostGamesUserInfo, Payload: []byte(`{"roleId":"r88"}`)}
	rig.host.events <- HostEvent{Kind: HostActivitySetup, Payload: []byte(`{"sdkVersion":"5.159.0"}`)}

	// Send op 0x77 webview activity.
	const eventURL = "https://act.laohu.com/event/1"
	rig.host.events <- HostEvent{
		Kind: HostOpenURL,
		OpenURL: cnproto.OpenURLRequest{
			URL:        []byte(eventURL),
			ExtraJSON:  []byte(`{"percent":0.8}`),
			Identifier: "uniwebviewid_1",
			WebView:    true,
		},
	}

	openCmd := <-wui.opens
	if webUILifetimeCtx == nil || webUILifetimeCtx.Err() != nil {
		t.Fatalf("webUI lifetime context was canceled immediately after Start: %v", webUILifetimeCtx.Err())
	}
	if string(openCmd.URL) != eventURL || openCmd.Identifier != "uniwebviewid_1" {
		t.Fatalf("unexpected open command: url=%q id=%q", openCmd.URL, openCmd.Identifier)
	}
	if string(initCtx.UserInfoJSON) != `{"roleId":"r88"}` || string(initCtx.SetupJSON) != `{"sdkVersion":"5.159.0"}` {
		t.Fatalf("initial web context missing role/setup JSON")
	}

	// Helper reports opened -> op 0x90.
	wui.events <- weboverlay.Event{Kind: "opened", Identifier: "uniwebviewid_1"}
	if id := <-rig.host.webviewOpened; id != "uniwebviewid_1" {
		t.Fatalf("opened id = %q", id)
	}

	// Helper sends custom JS -> game (op 0x8D) and game answers (op 0x8E).
	wui.events <- weboverlay.Event{
		Kind:        "js_call_game",
		ID:          3,
		Identifier:  "uniwebviewid_1",
		HandlerName: "finished-surveys",
		Data:        []byte(`{"id":"1"}`),
	}
	if got := <-rig.host.jsCalls; got != `3:uniwebviewid_1:finished-surveys:{"id":"1"}` {
		t.Fatalf("js call = %q", got)
	}
	rig.host.events <- HostEvent{
		Kind: HostJSResponse,
		JSResponse: cnproto.JSResponse{
			CallbackID:  3,
			Identifier:  "uniwebviewid_1",
			HandlerName: "finished-surveys",
			Data:        []byte(`{"code":0}`),
		},
	}
	respCmd := <-wui.responses
	if respCmd.CallbackID != 3 || string(respCmd.Data) != `{"code":0}` {
		t.Fatalf("js response mismatch: %+v", respCmd)
	}

	// Game sends op 0x78 nativeToJs -> helper replies op 0x8F.
	rig.host.events <- HostEvent{
		Kind: HostWebViewControl,
		WebControl: cnproto.WebViewControl{
			Identifier: "uniwebviewid_1",
			Action:     cnproto.WebActionNativeToJS,
			Method:     "refresh",
			Params:     []byte(`{"x":1}`),
			SeqID:      12,
		},
	}
	ctrlCmd := <-wui.controls
	if ctrlCmd.Action != cnproto.WebActionNativeToJS || ctrlCmd.Method != "refresh" || ctrlCmd.SeqID != 12 {
		t.Fatalf("control mismatch: %+v", ctrlCmd)
	}
	wui.events <- weboverlay.Event{
		Kind:        "native_to_js_resp",
		ID:          12,
		Identifier:  "uniwebviewid_1",
		HandlerName: "refresh",
		Data:        []byte(`{"ok":true}`),
	}
	if got := <-rig.host.nativeResps; got != `12:uniwebviewid_1:refresh:{"ok":true}` {
		t.Fatalf("native resp = %q", got)
	}

	// Page asks to open external link -> goes to openURL.
	wui.events <- weboverlay.Event{Kind: "open_external", URL: []byte("https://act.laohu.com/ext")}
	if got := <-extOpened; got != "https://act.laohu.com/ext" {
		t.Fatalf("external open = %q", got)
	}

	// Overlay closes -> op 0x91.
	wui.events <- weboverlay.Event{Kind: "closed", Identifier: "uniwebviewid_1"}
	if id := <-rig.host.webviewClosed; id != "uniwebviewid_1" {
		t.Fatalf("closed id = %q", id)
	}

	// Deeplink bypasses WebUI entirely and opens directly in system browser.
	rig.host.events <- HostEvent{
		Kind: HostOpenURL,
		OpenURL: cnproto.OpenURLRequest{
			URL:                 []byte("https://act.laohu.com/deeplink"),
			Identifier:          "uniwebviewid_2",
			WebView:             true,
			OpenInSystemBrowser: true,
		},
	}
	if got := <-extOpened; got != "https://act.laohu.com/deeplink" {
		t.Fatalf("deeplink url = %q", got)
	}
	if id := <-rig.host.webviewOpened; id != "uniwebviewid_2" {
		t.Fatalf("deeplink opened id = %q", id)
	}
	if id := <-rig.host.webviewClosed; id != "uniwebviewid_2" {
		t.Fatalf("deeplink closed id = %q", id)
	}

	// Logout closes the persistent WebUI helper so ephemeral session data is wiped.
	rig.host.events <- HostEvent{Kind: HostLogout}
	deadline := time.Now().Add(2 * time.Second)
	for !wui.closed.Load() && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if !wui.closed.Load() {
		t.Fatal("logout did not close web overlay helper")
	}
	if starts.Load() != 1 {
		t.Fatalf("starts = %d, want 1", starts.Load())
	}
}

func TestSessionWebOverlayUnavailableFallsBackToSystemBrowser(t *testing.T) {
	extOpened := make(chan string, 4)
	var starts atomic.Int32
	wui := newFakeWebUI()

	store := newFakeAccounts()
	store.ack = true
	rig := newRig(t, store, testPreLoginOK, func(d *deps) {
		d.openURL = func(u string) { extOpened <- u }
		d.webUI = func(context.Context, weboverlay.ContextData) (WebUI, error) {
			starts.Add(1)
			return wui, nil
		}
	})
	rig.register(t)

	rig.host.events <- HostEvent{
		Kind: HostOpenURL,
		OpenURL: cnproto.OpenURLRequest{
			URL:        []byte("https://act.laohu.com/first"),
			Identifier: "uniwebviewid_1",
			WebView:    true,
		},
	}
	<-wui.opens
	// Simulate missing WebView2 Runtime.
	wui.events <- weboverlay.Event{Kind: "unavailable", Reason: "webview2_runtime_missing"}

	if got := <-extOpened; got != "https://act.laohu.com/first" {
		t.Fatalf("fallback url = %q", got)
	}
	if id := <-rig.host.webviewOpened; id != "uniwebviewid_1" {
		t.Fatalf("fallback opened id = %q", id)
	}
	if id := <-rig.host.webviewClosed; id != "uniwebviewid_1" {
		t.Fatalf("fallback closed id = %q", id)
	}

	// Next web event goes straight to system browser without respawning helper.
	rig.host.events <- HostEvent{
		Kind: HostOpenURL,
		OpenURL: cnproto.OpenURLRequest{
			URL:        []byte("https://act.laohu.com/second"),
			Identifier: "uniwebviewid_2",
			WebView:    true,
		},
	}
	if got := <-extOpened; got != "https://act.laohu.com/second" {
		t.Fatalf("second fallback url = %q", got)
	}
	if starts.Load() != 1 {
		t.Fatalf("helper respawned after unavailable: starts=%d", starts.Load())
	}
}

func TestBrokerHostForwardsOpenURLEvent(t *testing.T) {
	fake := &fakeBrokerHost{events: make(chan broker.Event, 4)}
	host := newBrokerHost(fake)
	defer host.Close()

	const rawURL = "https://act.example.com/event?k=v"
	fake.events <- broker.Event{
		Kind: sdkhost.EventOpenURL,
		OpenURL: cnproto.OpenURLRequest{
			URL:        []byte(rawURL),
			ExtraJSON:  []byte(`{"percent":0.8}`),
			Identifier: "uniwebviewid_2",
			WebView:    true,
			ShowTopBar: true,
		},
	}
	select {
	case ev := <-host.Events():
		if ev.Kind != HostOpenURL {
			t.Fatalf("kind = %d, want HostOpenURL", ev.Kind)
		}
		if string(ev.OpenURL.URL) != rawURL || string(ev.OpenURL.ExtraJSON) != `{"percent":0.8}` || ev.OpenURL.Identifier != "uniwebviewid_2" || !ev.OpenURL.WebView || !ev.OpenURL.ShowTopBar {
			t.Fatalf("openurl mismatch: url=%q id=%q webview=%v topbar=%v", ev.OpenURL.URL, ev.OpenURL.Identifier, ev.OpenURL.WebView, ev.OpenURL.ShowTopBar)
		}
		ev.OpenURL.Zero()
	case <-time.After(2 * time.Second):
		t.Fatal("openurl event not forwarded through remoteHost")
	}
}

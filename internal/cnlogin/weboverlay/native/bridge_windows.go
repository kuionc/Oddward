// SPDX-License-Identifier: GPL-3.0-or-later
//go:build windows

package native

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/egoist/mygo"

	"github.com/nerv-base/Oddward/internal/cnlogin/cnproto"
	"github.com/nerv-base/Oddward/internal/cnlogin/weboverlay"
)

const (
	maxKVEntries       = 128
	maxKVValueBytes    = 4096
	maxActIDEntries    = 256
	maxClipboardBytes  = 64 << 10
	bridgeCallMethodID = "WmBridge.Call"
)

var errBridgeDenied = errors.New("weboverlay/native: method denied")

type bridgeReturn struct {
	Mode       string `json:"mode"`
	Data       string `json:"data,omitempty"`
	CallbackID uint32 `json:"callbackId,omitempty"`
}

func syncBridgeReturn(data string) string {
	b, _ := json.Marshal(bridgeReturn{Mode: "sync", Data: data})
	return string(b)
}

func asyncBridgeReturn(callbackID uint32) string {
	b, _ := json.Marshal(bridgeReturn{Mode: "async", CallbackID: callbackID})
	return string(b)
}

func bridgeOK(result any) string {
	m := map[string]any{"code": 0, "message": "Success"}
	if result != nil {
		m["result"] = result
	}
	b, _ := json.Marshal(m)
	return syncBridgeReturn(string(b))
}

func bridgeErr(msg string) string {
	b, _ := json.Marshal(map[string]any{"code": -1, "message": msg})
	return syncBridgeReturn(string(b))
}

// bridgeService handles window.mygo.call("WmBridge.Call", handlerName, payload)
// on a background goroutine and marshals controller interactions onto the main
// UI thread safely.
type bridgeService struct {
	mu      sync.Mutex
	ctrl    *controller
	kv      map[string]string
	actIDs  map[string]bool
	nextSeq atomic.Uint32
}

func newBridgeService() *bridgeService {
	return &bridgeService{
		kv:     make(map[string]string),
		actIDs: make(map[string]bool),
	}
}

func (b *bridgeService) setController(c *controller) {
	b.mu.Lock()
	b.ctrl = c
	b.mu.Unlock()
}

func (b *bridgeService) resetSessionData() {
	b.mu.Lock()
	clear(b.kv)
	clear(b.actIDs)
	b.mu.Unlock()
}

type pageSnapshot struct {
	pageURL    string
	initialURL string
	identifier string
	ctxData    weboverlay.ContextData
	session    *mygo.Session
	valid      bool
}

func (b *bridgeService) onMain(ctx context.Context, fn func(c *controller)) bool {
	b.mu.Lock()
	ctrl := b.ctrl
	b.mu.Unlock()
	if ctrl == nil {
		return false
	}
	done := make(chan struct{})
	mygo.RunOnMain(func() {
		defer close(done)
		if !ctrl.stopped {
			fn(ctrl)
		}
	})
	select {
	case <-done:
		return true
	case <-ctx.Done():
		return false
	}
}

// postMain schedules fn asynchronously on the UI thread without blocking the
// caller. Close commands MUST use postMain so WmBridge.Call finishes returning
// to WebView2 before ICoreWebView2Controller::Close tears down the page.
func (b *bridgeService) postMain(fn func(c *controller)) {
	b.mu.Lock()
	ctrl := b.ctrl
	b.mu.Unlock()
	if ctrl == nil {
		return
	}
	go mygo.RunOnMain(func() {
		if !ctrl.stopped {
			fn(ctrl)
		}
	})
}

func (b *bridgeService) snapshot(ctx context.Context) pageSnapshot {
	var snap pageSnapshot
	b.onMain(ctx, func(c *controller) {
		if c.win == nil || c.win.Page() == nil {
			return
		}
		ctxCopy := c.ctxData
		if len(c.ctxData.UserInfoJSON) > 0 {
			ctxCopy.UserInfoJSON = append([]byte(nil), c.ctxData.UserInfoJSON...)
		}
		if len(c.ctxData.SetupJSON) > 0 {
			ctxCopy.SetupJSON = append([]byte(nil), c.ctxData.SetupJSON...)
		}
		snap = pageSnapshot{
			pageURL:    c.win.Page().URL(),
			initialURL: c.activeURL,
			identifier: c.activeID,
			ctxData:    ctxCopy,
			session:    c.webSession,
			valid:      true,
		}
	})
	return snap
}

// Call is the single Go method exposed to WebView2 pages via mygo.BindAs("WmBridge", ...).
func (b *bridgeService) Call(ctx context.Context, handlerName, payload string) (string, error) {
	if len(handlerName) > cnproto.MaxWebHandlerNameBytes || len(payload) > cnproto.MaxWebJSONPayloadBytes {
		return bridgeErr("payload too large"), nil
	}
	switch handlerName {
	case "__oddward":
		return b.handleInternal(ctx, payload), nil
	case "nativeToJsResp":
		return b.handleNativeToJSResp(ctx, payload), nil
	case "invokeWmNative":
		return b.handleInvokeWmNative(ctx, payload), nil
	case "callWmNative":
		return b.handleWmNative(ctx, payload), nil
	default:
		return bridgeOK(nil), nil
	}
}

func (b *bridgeService) handleInvokeWmNative(ctx context.Context, payload string) string {
	var req struct {
		Method string `json:"method"`
		Params string `json:"params"`
	}
	if json.Unmarshal([]byte(payload), &req) != nil {
		return bridgeErr("invalid request")
	}
	switch req.Method {
	case "CloseWindow":
		b.postMain(func(c *controller) { c.closeActiveOverlay() })
	case "Refresh":
		b.onMain(ctx, func(c *controller) { c.reloadActivePage() })
	case "popupWebPage":
		var params map[string]any
		if json.Unmarshal([]byte(req.Params), &params) == nil {
			if rawURL := extractNestedString(params, "url"); rawURL != "" {
				if valid, err := cnproto.ValidateWebURL(rawURL); err == nil {
					b.onMain(ctx, func(c *controller) {
						_ = c.emit(weboverlay.Event{Kind: "open_external", URL: []byte(valid)})
					})
				}
			}
		}
	}
	return bridgeOK(nil)
}

func (b *bridgeService) handleInternal(ctx context.Context, payload string) string {
	var req struct {
		Op   string `json:"op"`
		Text string `json:"text"`
	}
	if json.Unmarshal([]byte(payload), &req) != nil {
		return bridgeErr("invalid request")
	}
	switch req.Op {
	case "close":
		b.postMain(func(c *controller) { c.closeActiveOverlay() })
	case "back":
		b.onMain(ctx, func(c *controller) {
			if c.win != nil && c.win.Page() != nil {
				c.win.Page().GoBack()
			}
		})
	case "forward":
		b.onMain(ctx, func(c *controller) {
			if c.win != nil && c.win.Page() != nil {
				c.win.Page().GoForward()
			}
		})
	case "reload":
		b.onMain(ctx, func(c *controller) {
			if c.win != nil && c.win.Page() != nil {
				c.win.Page().Reload()
			}
		})
	case "browser":
		b.onMain(ctx, func(c *controller) {
			if c.win == nil || c.win.Page() == nil {
				return
			}
			cur := c.win.Page().URL()
			if valid, err := cnproto.ValidateWebURL(cur); err == nil {
				_ = c.emit(weboverlay.Event{Kind: "open_external", URL: []byte(valid)})
			}
		})
	case "copy":
		if len(req.Text) <= maxClipboardBytes {
			mygo.Clipboard.WriteText(req.Text)
		}
	}
	return bridgeOK(nil)
}

func (b *bridgeService) handleNativeToJSResp(ctx context.Context, payload string) string {
	snap := b.snapshot(ctx)
	defer snap.ctxData.Zero()
	if !snap.valid || !weboverlay.IsOriginTrusted(snap.pageURL, snap.initialURL) {
		return bridgeErr("untrusted origin")
	}
	var req struct {
		SeqID       uint32 `json:"seqId"`
		ContextID   uint32 `json:"contextId"`
		HandlerName string `json:"handlerName"`
		Data        string `json:"data"`
	}
	if json.Unmarshal([]byte(payload), &req) != nil {
		return bridgeErr("invalid payload")
	}
	seqID := req.SeqID
	if seqID == 0 {
		seqID = req.ContextID
	}
	handler := req.HandlerName
	if handler == "" {
		handler = "nativeToJs"
	}
	if len(handler) > cnproto.MaxWebHandlerNameBytes {
		handler = handler[:cnproto.MaxWebHandlerNameBytes]
	}
	data := []byte(req.Data)
	if len(data) > cnproto.MaxWebJSONPayloadBytes {
		return bridgeErr("payload too large")
	}
	b.onMain(ctx, func(c *controller) {
		_ = c.emit(weboverlay.Event{
			Kind:        "native_to_js_resp",
			ID:          seqID,
			Identifier:  snap.identifier,
			HandlerName: handler,
			Data:        data,
		})
	})
	return bridgeOK(nil)
}

func extractNestedString(top map[string]any, key string) string {
	if v, ok := top[key].(string); ok && v != "" {
		return v
	}
	if sub, ok := top["data"].(map[string]any); ok {
		if v, ok := sub[key].(string); ok && v != "" {
			return v
		}
	}
	return ""
}

func (b *bridgeService) handleWmNative(ctx context.Context, payload string) string {
	var top map[string]any
	if json.Unmarshal([]byte(payload), &top) != nil {
		return bridgeErr("invalid json")
	}
	funcname, _ := top["funcname"].(string)
	if funcname == "" {
		funcname, _ = top["funcName"].(string)
	}
	switch funcname {
	case "close":
		b.postMain(func(c *controller) { c.closeActiveOverlay() })
		return bridgeOK(nil)

	case "safariOpen", "OuterOpen":
		rawURL := extractNestedString(top, "url")
		valid, err := cnproto.ValidateWebURL(rawURL)
		if err != nil {
			return bridgeErr("invalid url")
		}
		b.onMain(ctx, func(c *controller) {
			_ = c.emit(weboverlay.Event{Kind: "open_external", URL: []byte(valid)})
		})
		return bridgeOK(nil)

	case "openNativeWebview", "openPCNativeWebview":
		rawURL := extractNestedString(top, "url")
		valid, err := cnproto.ValidateWebURL(rawURL)
		if err != nil {
			return bridgeErr("invalid url")
		}
		inGame := true
		if sub, ok := top["data"].(map[string]any); ok {
			if v, ok := sub["inGame"].(bool); ok {
				inGame = v
			}
		}
		if v, ok := top["inGame"].(bool); ok {
			inGame = v
		}
		b.onMain(ctx, func(c *controller) {
			if !inGame {
				_ = c.emit(weboverlay.Event{Kind: "open_external", URL: []byte(valid)})
				return
			}
			_ = c.emit(weboverlay.Event{Kind: "open_webview", URL: []byte(valid), Identifier: c.activeID})
		})
		return bridgeOK(nil)

	case "getDeviceInfo", "getUserMes":
		snap := b.snapshot(ctx)
		defer snap.ctxData.Zero()
		if !snap.valid || !weboverlay.IsOriginTrusted(snap.pageURL, snap.initialURL) {
			return bridgeErr("untrusted origin")
		}
		return syncBridgeReturn(string(weboverlay.BuildDeviceInfoJSON(snap.ctxData)))

	case "custom":
		customType := extractNestedString(top, "type")
		if customType == "webviewClose" {
			b.postMain(func(c *controller) { c.closeActiveOverlay() })
			return bridgeOK(nil)
		}
		if customType == "getLoginData" {
			snap := b.snapshot(ctx)
			defer snap.ctxData.Zero()
			if !snap.valid || !weboverlay.IsOriginTrusted(snap.pageURL, snap.initialURL) {
				return bridgeErr("untrusted origin")
			}
			return syncBridgeReturn(string(weboverlay.BuildLoginDataJSON(snap.ctxData)))
		}
		if customType == "webviewResize" {
			pageType := extractNestedString(top, "pagetype")
			b.onMain(ctx, func(c *controller) { c.applyResizePreset(pageType) })
			return bridgeOK(nil)
		}
		snap := b.snapshot(ctx)
		defer snap.ctxData.Zero()
		if !snap.valid || !weboverlay.IsOriginTrusted(snap.pageURL, snap.initialURL) {
			return bridgeErr("untrusted origin")
		}
		if len(customType) > cnproto.MaxWebHandlerNameBytes {
			customType = customType[:cnproto.MaxWebHandlerNameBytes]
		}
		if customType == "" {
			customType = "custom"
		}
		cbID := b.nextSeq.Add(1)
		if cbID == 0 {
			cbID = b.nextSeq.Add(1)
		}
		rawBytes := []byte(payload)
		if sub, ok := top["data"]; ok && sub != nil {
			if marshaled, err := json.Marshal(sub); err == nil && len(marshaled) <= cnproto.MaxWebJSONPayloadBytes {
				rawBytes = marshaled
			}
		}
		b.onMain(ctx, func(c *controller) {
			_ = c.emit(weboverlay.Event{
				Kind:        "js_call_game",
				ID:          cbID,
				Identifier:  snap.identifier,
				HandlerName: customType,
				Data:        rawBytes,
			})
		})
		return asyncBridgeReturn(cbID)

	case "nativeToJsResp":
		return b.handleNativeToJSResp(ctx, payload)

	case "database":
		snap := b.snapshot(ctx)
		defer snap.ctxData.Zero()
		if !snap.valid || !weboverlay.IsOriginTrusted(snap.pageURL, snap.initialURL) {
			return bridgeErr("untrusted origin")
		}
		return b.handleDatabase(top)

	case "changeDatabaseActIdStatus":
		snap := b.snapshot(ctx)
		defer snap.ctxData.Zero()
		if !snap.valid || !weboverlay.IsOriginTrusted(snap.pageURL, snap.initialURL) {
			return bridgeErr("untrusted origin")
		}
		return b.handleActIDStatus(top)

	case "clearCookie":
		snap := b.snapshot(ctx)
		defer snap.ctxData.Zero()
		if snap.valid && snap.session != nil {
			_ = snap.session.ClearData(mygo.SiteDataCookies)
		}
		return bridgeOK(nil)

	case "clearCache":
		snap := b.snapshot(ctx)
		defer snap.ctxData.Zero()
		if snap.valid && snap.session != nil {
			_ = snap.session.ClearData(mygo.SiteDataCaches)
		}
		return bridgeOK(nil)

	case "renderPageComplete":
		b.onMain(ctx, func(c *controller) { c.markContentLoaded() })
		return bridgeOK(nil)

	case "renderPageTimeout", "log", "notifyNextShow":
		return bridgeOK(nil)

	default:
		return bridgeOK(nil)
	}
}

func (b *bridgeService) handleDatabase(top map[string]any) string {
	op := strings.ToLower(extractNestedString(top, "type"))
	if op == "" {
		op = strings.ToLower(extractNestedString(top, "action"))
	}
	key := extractNestedString(top, "key")
	val := extractNestedString(top, "value")
	if key == "" || len(key) > 128 {
		return bridgeErr("invalid key")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	switch op {
	case "insert", "update", "set":
		if len(val) > maxKVValueBytes {
			return bridgeErr("value too large")
		}
		if _, exists := b.kv[key]; !exists && len(b.kv) >= maxKVEntries {
			return bridgeErr("store full")
		}
		b.kv[key] = val
		return bridgeOK(map[string]any{"key": key, "value": val})
	case "delete", "remove":
		delete(b.kv, key)
		return bridgeOK(map[string]any{"key": key})
	case "select", "get", "query":
		v, ok := b.kv[key]
		return bridgeOK(map[string]any{"key": key, "value": v, "exists": ok})
	default:
		return bridgeOK(nil)
	}
}

func (b *bridgeService) handleActIDStatus(top map[string]any) string {
	op := strings.ToLower(extractNestedString(top, "type"))
	if op == "" {
		op = strings.ToLower(extractNestedString(top, "action"))
	}
	actID := extractNestedString(top, "actId")
	if actID == "" {
		actID = extractNestedString(top, "id")
	}
	if actID == "" || len(actID) > 128 {
		return bridgeErr("invalid actId")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	switch op {
	case "add", "insert":
		if !b.actIDs[actID] && len(b.actIDs) >= maxActIDEntries {
			return bridgeErr("store full")
		}
		b.actIDs[actID] = true
		return bridgeOK(map[string]any{"actId": actID, "status": true})
	case "remove", "delete":
		delete(b.actIDs, actID)
		return bridgeOK(map[string]any{"actId": actID, "status": false})
	case "query", "get", "select":
		return bridgeOK(map[string]any{"actId": actID, "status": b.actIDs[actID]})
	default:
		return bridgeOK(map[string]any{"actId": actID, "status": b.actIDs[actID]})
	}
}

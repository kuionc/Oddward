// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package session

import (
	"context"
	"strconv"
	"time"

	"github.com/nerv-base/Oddward/internal/cnlogin/cnproto"
	"github.com/nerv-base/Oddward/internal/cnlogin/weboverlay"
)

// WebUI is the isolated in-game web activity WebView2 overlay helper.
// *weboverlay.Session implements it.
type WebUI interface {
	UpdateContext(ctx context.Context, data weboverlay.ContextData) error
	Open(ctx context.Context, cmd weboverlay.OpenCommand) error
	Control(ctx context.Context, cmd weboverlay.ControlCommand) error
	JSResponse(ctx context.Context, cmd weboverlay.JSResponseCommand) error
	Events() <-chan weboverlay.Event
	Close() error
}

type webAuthContext struct {
	uid          string
	token        string
	channelUID   string
	channelToken string
	deviceID     string
	sessionID    string
}

func (a *webAuthContext) zero() {
	a.uid = ""
	a.token = ""
	a.channelUID = ""
	a.channelToken = ""
	a.deviceID = ""
	a.sessionID = ""
}

func cloneOpenURLRequest(req cnproto.OpenURLRequest) cnproto.OpenURLRequest {
	var extraCopy, typeCopy []byte
	if len(req.ExtraJSON) > 0 {
		extraCopy = append([]byte(nil), req.ExtraJSON...)
	}
	if len(req.TypeJSON) > 0 {
		typeCopy = append([]byte(nil), req.TypeJSON...)
	}
	return cnproto.OpenURLRequest{
		URL:                 append([]byte(nil), req.URL...),
		ExtraJSON:           extraCopy,
		TypeJSON:            typeCopy,
		Identifier:          req.Identifier,
		WebView:             req.WebView,
		ShowTopBar:          req.ShowTopBar,
		OpenInSystemBrowser: req.OpenInSystemBrowser,
	}
}

func (s *Session) webContextData() weboverlay.ContextData {
	var pid uint32
	var created string
	if s.deps.game != nil {
		if id := s.deps.game.Identity(); id.PID != 0 && id.CreationTime != 0 {
			pid = id.PID
			created = strconv.FormatUint(id.CreationTime, 10)
		}
	}
	var userCopy, setupCopy []byte
	if len(s.st.userInfoJSON) > 0 {
		userCopy = append([]byte(nil), s.st.userInfoJSON...)
	}
	if len(s.st.setupJSON) > 0 {
		setupCopy = append([]byte(nil), s.st.setupJSON...)
	}
	var channelID string
	if s.st.cfg.ChannelID > 0 {
		channelID = strconv.Itoa(s.st.cfg.ChannelID)
	}
	appVer := s.st.cfg.AppVersion
	if appVer == "" {
		appVer = s.deps.appVersion
	}
	return weboverlay.ContextData{
		GameProcessID:    pid,
		GameCreationTime: created,
		UID:              s.st.webAuth.uid,
		Token:            s.st.webAuth.token,
		ChannelUID:       s.st.webAuth.channelUID,
		ChannelToken:     s.st.webAuth.channelToken,
		DeviceID:         s.st.webAuth.deviceID,
		SessionID:        s.st.webAuth.sessionID,
		ChannelID:        channelID,
		ChannelAppID:     s.st.cfg.ChannelAppID,
		PackageName:      s.st.cfg.PackageName,
		AppVersion:       appVer,
		OSVersion:        s.deps.osVersion,
		UserInfoJSON:     userCopy,
		SetupJSON:        setupCopy,
	}
}

func (s *Session) syncWebContext() {
	if s.webUI == nil {
		return
	}
	writeCtx, cancel := context.WithTimeout(s.ctx, 3*time.Second)
	defer cancel()
	data := s.webContextData()
	defer data.Zero()
	if err := s.webUI.UpdateContext(writeCtx, data); err != nil {
		s.closeWebUI()
	}
}

func (s *Session) updateGamesUserInfo(payload []byte) {
	clear(s.st.userInfoJSON)
	s.st.userInfoJSON = payload
	s.syncWebContext()
}

func (s *Session) updateActivitySetup(payload []byte) {
	clear(s.st.setupJSON)
	s.st.setupJSON = payload
	s.syncWebContext()
}

func (s *Session) clearPendingWeb() {
	if s.pendingWebOpen != nil {
		s.pendingWebOpen.Zero()
		s.pendingWebOpen = nil
	}
}

func (s *Session) rememberPendingWeb(req cnproto.OpenURLRequest) {
	s.clearPendingWeb()
	copied := cloneOpenURLRequest(req)
	s.pendingWebOpen = &copied
}

func (s *Session) openExternalFallback(req cnproto.OpenURLRequest) {
	defer req.Zero()
	validURL, err := cnproto.ValidateWebURL(string(req.URL))
	if err != nil {
		return
	}
	if openURL := s.deps.openURL; openURL != nil {
		go openURL(validURL)
	}
	if req.WebView {
		id := req.Identifier
		ctx := s.ctx
		go func() {
			if err := s.deps.host.SendWebViewOpened(ctx, id); err == nil {
				_ = s.deps.host.SendWebViewClosed(ctx, id)
			} else {
				_ = s.deps.host.SendWebViewClosed(ctx, id)
			}
		}()
	}
}

func (s *Session) openWebURL(req cnproto.OpenURLRequest) {
	if _, err := cnproto.ValidateWebURL(string(req.URL)); err != nil {
		req.Zero()
		return
	}
	if req.OpenInSystemBrowser || s.deps.webUI == nil || s.webUnavailable {
		s.openExternalFallback(req)
		return
	}
	if s.webUI == nil {
		initial := s.webContextData()
		// weboverlay.Start binds the helper process's lifetime to ctx (just like
		// loginui.Start), so pass s.ctx rather than a short-lived start timeout
		// context that would immediately cancel and kill the helper upon return.
		ui, err := s.deps.webUI(s.ctx, initial)
		initial.Zero()
		if err != nil {
			s.openExternalFallback(req)
			return
		}
		s.webUI = ui
		s.webUIEvents = ui.Events()
	}

	s.rememberPendingWeb(req)
	s.activeWebID = req.Identifier
	s.activeWebIsView = req.WebView

	cmd := weboverlay.OpenCommand{
		URL:        append([]byte(nil), req.URL...),
		ExtraJSON:  append([]byte(nil), req.ExtraJSON...),
		TypeJSON:   append([]byte(nil), req.TypeJSON...),
		Identifier: req.Identifier,
		WebView:    req.WebView,
		ShowTopBar: req.ShowTopBar,
	}
	writeCtx, cancel := context.WithTimeout(s.ctx, 3*time.Second)
	err := s.webUI.Open(writeCtx, cmd)
	cancel()
	cmd.Zero()
	if err != nil {
		s.closeWebUI()
		s.clearPendingWeb()
		s.activeWebID = ""
		s.activeWebIsView = false
		s.openExternalFallback(req)
		return
	}
	req.Zero()
}

func (s *Session) handleWebViewControl(ctrl cnproto.WebViewControl) {
	defer ctrl.Zero()
	if s.webUI == nil {
		if ctrl.Action == cnproto.WebActionClose && s.activeWebIsView && s.activeWebID != "" {
			id := s.activeWebID
			s.activeWebID = ""
			s.activeWebIsView = false
			ctx := s.ctx
			go func() { _ = s.deps.host.SendWebViewClosed(ctx, id) }()
		}
		return
	}
	cmd := weboverlay.ControlCommand{
		Identifier: ctrl.Identifier,
		Action:     ctrl.Action,
		Method:     ctrl.Method,
		Params:     append([]byte(nil), ctrl.Params...),
		SeqID:      ctrl.SeqID,
	}
	writeCtx, cancel := context.WithTimeout(s.ctx, 3*time.Second)
	err := s.webUI.Control(writeCtx, cmd)
	cancel()
	cmd.Zero()
	if err != nil {
		s.handleWebUIExit()
	}
}

func (s *Session) handleJSResponse(resp cnproto.JSResponse) {
	defer resp.Zero()
	if s.webUI == nil {
		return
	}
	cmd := weboverlay.JSResponseCommand{
		CallbackID:  resp.CallbackID,
		Identifier:  resp.Identifier,
		HandlerName: resp.HandlerName,
		Data:        append([]byte(nil), resp.Data...),
	}
	writeCtx, cancel := context.WithTimeout(s.ctx, 3*time.Second)
	err := s.webUI.JSResponse(writeCtx, cmd)
	cancel()
	cmd.Zero()
	if err != nil {
		s.handleWebUIExit()
	}
}

func (s *Session) handleWebUI(ev weboverlay.Event) {
	defer ev.Zero()
	switch ev.Kind {
	case "ready":
		return
	case "unavailable":
		s.webUnavailable = true
		pending := s.pendingWebOpen
		s.pendingWebOpen = nil
		s.activeWebID = ""
		s.activeWebIsView = false
		s.closeWebUI()
		if pending != nil {
			s.openExternalFallback(*pending)
		}
	case "opened":
		s.clearPendingWeb()
		if s.activeWebIsView {
			id := ev.Identifier
			ctx := s.ctx
			go func() { _ = s.deps.host.SendWebViewOpened(ctx, id) }()
		}
	case "closed":
		s.clearPendingWeb()
		shouldNotify := s.activeWebIsView || ev.Identifier != ""
		if ev.Identifier == s.activeWebID {
			s.activeWebID = ""
			s.activeWebIsView = false
		}
		if shouldNotify {
			id := ev.Identifier
			ctx := s.ctx
			go func() { _ = s.deps.host.SendWebViewClosed(ctx, id) }()
		}
	case "js_call_game":
		data := append([]byte(nil), ev.Data...)
		cbID, ident, handler := ev.ID, ev.Identifier, ev.HandlerName
		ctx := s.ctx
		go func() {
			defer clear(data)
			_ = s.deps.host.SendJSCallGame(ctx, cbID, ident, handler, data)
		}()
	case "native_to_js_resp":
		data := append([]byte(nil), ev.Data...)
		seqID, ident, handler := ev.ID, ev.Identifier, ev.HandlerName
		ctx := s.ctx
		go func() {
			defer clear(data)
			_ = s.deps.host.SendNativeToJSResp(ctx, seqID, ident, handler, data)
		}()
	case "open_external":
		validURL, err := cnproto.ValidateWebURL(string(ev.URL))
		if err != nil {
			return
		}
		if openURL := s.deps.openURL; openURL != nil {
			go openURL(validURL)
		}
	case "open_webview":
		validURL, err := cnproto.ValidateWebURL(string(ev.URL))
		if err != nil || s.webUI == nil {
			return
		}
		id := ev.Identifier
		if id == "" {
			id = s.activeWebID
		}
		cmd := weboverlay.OpenCommand{
			URL:        []byte(validURL),
			Identifier: id,
			WebView:    s.activeWebIsView,
		}
		writeCtx, cancel := context.WithTimeout(s.ctx, 3*time.Second)
		err = s.webUI.Open(writeCtx, cmd)
		cancel()
		cmd.Zero()
		if err != nil {
			s.handleWebUIExit()
		}
	}
}

func (s *Session) handleWebUIExit() {
	if s.webUI != nil {
		_ = s.webUI.Close()
		s.webUI = nil
		s.webUIEvents = nil
	}
	if pending := s.pendingWebOpen; pending != nil {
		s.pendingWebOpen = nil
		s.activeWebID = ""
		s.activeWebIsView = false
		s.openExternalFallback(*pending)
		return
	}
	if s.activeWebIsView && s.activeWebID != "" {
		id := s.activeWebID
		s.activeWebID = ""
		s.activeWebIsView = false
		ctx := s.ctx
		go func() { _ = s.deps.host.SendWebViewClosed(ctx, id) }()
		return
	}
	s.activeWebID = ""
	s.activeWebIsView = false
}

func (s *Session) closeWebUI() {
	if s.webUI == nil {
		return
	}
	ui := s.webUI
	s.webUI = nil
	s.webUIEvents = nil
	_ = ui.Close()
}

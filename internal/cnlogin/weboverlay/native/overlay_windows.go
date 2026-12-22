// SPDX-License-Identifier: GPL-3.0-or-later
//go:build windows

package native

import (
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"golang.org/x/sys/windows"

	"github.com/nerv-base/Oddward/internal/branding"
	"github.com/nerv-base/Oddward/internal/cnlogin/cnproto"
	"github.com/nerv-base/Oddward/internal/cnlogin/weboverlay"
	"github.com/nerv-base/Oddward/internal/overlaywin"
	"github.com/nerv-base/Oddward/internal/uitext"
)

var errWindowCreate = errors.New("weboverlay/native: failed to create webview window")

type nativeToJSPayload struct {
	SeqID  uint32 `json:"seqId"`
	Method string `json:"method"`
	Params string `json:"params"`
}

type jsRespPayload struct {
	CallbackID uint32 `json:"callbackId"`
	Data       string `json:"data"`
}

var (
	evNativeToJS = mygo.NewEvent[nativeToJSPayload]("wm:nativeToJs")
	evJSResponse = mygo.NewEvent[jsRespPayload]("wm:jsResp")
)

type pendingClose struct {
	win   *mygo.Window
	timer *time.Timer
}

// controller manages the MyGo Edge WebView2 overlay window lifecycle, optional
// native MyGo chrome container (GameCoverWnd / 35 px titlebar / loading /
// error screen), WinEvent tracking, broker binding handshake, and game process
// observation. Every state mutation runs on the MyGo main (UI) thread.
type controller struct {
	emit       func(weboverlay.Event) bool
	onStop     func(int)
	bridge     *bridgeService
	webSession *mygo.Session

	// When useChrome is true, container is the root MyGo Native UI window
	// embedded into gameWindow (full client rect with dimmed backdrop and 35 px
	// titlebar), and win (the WebView2 window) is a same-process WS_CHILD of
	// container positioned directly below the titlebar.
	// When useChrome is false (pure frameless full-client transparent overlay),
	// container is nil and win itself is embedded into gameWindow.
	chrome    *chromeShell
	container *mygo.Window
	win       *mygo.Window
	hwnd      uintptr // root HWND embedded into gameWindow
	webHWND   uintptr // WebView2 HWND
	useChrome bool

	// Verified game process identity retained for the session lifetime.
	initialized      bool
	gameProcess      windows.Handle
	gamePID          uint32
	gameCreationTime string
	gameCreation     uint64
	exitStopEvent    windows.Handle
	exitWaitDone     chan struct{}

	// Latest in-memory session / role / activity SDK context.
	ctxData weboverlay.ContextData

	// Active web activity overlay state.
	active        bool
	activeID      string
	activeURL     string
	activeLayout  weboverlay.Layout
	openedEmitted bool
	hiddenByGame  bool
	contentReady  bool
	hasError      bool
	loadingTimer  *time.Timer
	revealTimer   *time.Timer
	spinStop      chan struct{}

	watcher     *overlaywin.Watcher
	tickStop    chan struct{}
	tickRunning bool

	// Per-target broker binding state.
	preferEmbedding     bool
	gameWindow          uintptr
	destroyedParent     uintptr
	ownerAttemptedFor   uintptr
	ownerRequested      bool
	bindingAcknowledged bool
	bindingRequest      *weboverlay.Event
	nextRequestID       uint64
	lastBounds          overlaywin.Rect
	lastWebRect         overlaywin.Rect
	lastChild           bool
	hasPlaced           bool

	// Reentry and close guards.
	refreshing     bool
	refreshAgain   bool
	refreshQueued  bool
	replacingView  bool
	closeRequested bool
	recreating     bool
	recreateTimer  *time.Timer
	closingWins    []pendingClose

	stopped  bool
	exitCode int
	stopOnce sync.Once
}

func newController(emit func(weboverlay.Event) bool, onStop func(int), bridge *bridgeService) *controller {
	c := &controller{
		emit:            emit,
		onStop:          onStop,
		bridge:          bridge,
		webSession:      mygo.NewEphemeralSession(),
		preferEmbedding: true,
	}
	c.chrome = newChromeShell(chromeActions{
		OnBack: func() {
			if c.win != nil && c.win.Page() != nil {
				c.win.Page().GoBack()
			}
		},
		OnForward: func() {
			if c.win != nil && c.win.Page() != nil {
				c.win.Page().GoForward()
			}
		},
		OnReload: func() {
			c.reloadActivePage()
		},
		OnBrowser: func() {
			if c.win != nil && c.win.Page() != nil {
				if valid, err := cnproto.ValidateWebURL(c.win.Page().URL()); err == nil {
					_ = c.emit(weboverlay.Event{Kind: "open_external", URL: []byte(valid)})
				}
			}
		},
		OnClose: func() {
			c.closeActiveOverlay()
		},
	})
	c.chrome.OnInvalidate = func() {
		if c.container != nil {
			c.container.Invalidate()
		}
	}
	return c
}

// UpdateContext applies verified game identity (immutable after first call) and
// refreshes in-memory session / role / setup JSON for trusted bridge queries.
func (c *controller) UpdateContext(data weboverlay.ContextData) {
	if c.stopped {
		data.Zero()
		return
	}
	if !c.initialized {
		c.initialized = true
		c.gamePID = data.GameProcessID
		c.gameCreationTime = data.GameCreationTime
		if c.gamePID != 0 {
			created, err := overlaywin.ParseCreationTime(c.gameCreationTime)
			if err != nil {
				data.Zero()
				c.Stop(1)
				return
			}
			h, err := overlaywin.OpenVerified(overlaywin.Identity{PID: c.gamePID, CreationTime: created})
			if err != nil {
				data.Zero()
				c.Stop(1)
				return
			}
			c.gameProcess = h
			c.gameCreation = created
			c.startProcessWaiter()
			if err := c.startWatcher(); err != nil {
				data.Zero()
				c.Stop(1)
				return
			}
		}
	} else if data.GameProcessID != c.gamePID || data.GameCreationTime != c.gameCreationTime {
		data.Zero()
		c.Stop(1)
		return
	}

	if c.ctxData.UID != "" && c.ctxData.UID != data.UID {
		if c.webSession != nil {
			_ = c.webSession.ClearData(mygo.SiteDataAll)
		}
		if c.bridge != nil {
			c.bridge.resetSessionData()
		}
		if data.UID == "" && c.active {
			c.closeActiveOverlay()
		}
	}

	c.ctxData.Zero()
	c.ctxData = data
}

// Open opens or replaces the active in-game web activity overlay.
func (c *controller) Open(cmd weboverlay.OpenCommand) {
	defer cmd.Zero()
	if c.stopped {
		return
	}
	if c.active {
		c.closeActiveOverlay()
	}
	c.drainPendingCloses()

	req := cnproto.OpenURLRequest{
		URL:        cmd.URL,
		ExtraJSON:  cmd.ExtraJSON,
		TypeJSON:   cmd.TypeJSON,
		Identifier: cmd.Identifier,
		WebView:    cmd.WebView,
		ShowTopBar: cmd.ShowTopBar,
	}
	layout := weboverlay.ParseLayout(req)
	// When a frameless page explicitly requests showCloseButton=1, host a
	// minimal barStyle=2 titlebar so the close button is never occluded by
	// the child WebView2 surface.
	if layout.ShowCloseBtn && !layout.ShowTopBar {
		layout.ShowTopBar = true
		layout.Frameless = false
		layout.Transparent = false
	}

	finalURL := weboverlay.AugmentActivityURL(string(cmd.URL), cmd.ExtraJSON, cmd.TypeJSON, c.ctxData)
	if _, err := cnproto.ValidateWebURL(finalURL); err != nil {
		finalURL = string(cmd.URL)
	}

	c.active = true
	c.activeID = cmd.Identifier
	c.activeURL = finalURL
	c.activeLayout = layout
	c.useChrome = layout.NeedsChromeContainer()
	c.openedEmitted = false
	c.hiddenByGame = false
	c.contentReady = !c.useChrome
	c.hasError = false
	c.hasPlaced = false
	c.lastBounds = overlaywin.Rect{}
	c.lastWebRect = overlaywin.Rect{}

	if c.useChrome {
		c.chrome.SetState(chromeState{
			Layout: layout,
		})
		c.armLoadingTimers()
	}

	if c.gamePID == 0 {
		if err := c.createStandaloneWindow(); err != nil {
			c.closeActiveOverlay()
			return
		}
		c.showActiveWindows()
		c.emitOpenedOnce()
		return
	}

	c.refreshSafely()
	if !c.stopped {
		c.startFallbackTicker()
	}
}

func (c *controller) armLoadingTimers() {
	c.stopLoadingTimers()
	if !c.useChrome || c.contentReady {
		return
	}
	c.loadingTimer = time.AfterFunc(chromeLoadingDelayMS*time.Millisecond, func() {
		mygo.RunOnMain(func() {
			if c.stopped || !c.active || !c.useChrome || c.contentReady || c.hasError {
				return
			}
			c.chrome.Update(func(st *chromeState) {
				st.ShowLoading = true
			})
			c.startSpinTicker()
		})
	})
	c.revealTimer = time.AfterFunc(chromeRevealFallbackMS*time.Millisecond, func() {
		mygo.RunOnMain(func() {
			if c.stopped || !c.active || !c.useChrome || c.contentReady || c.hasError {
				return
			}
			c.markContentLoaded()
		})
	})
}

func (c *controller) startSpinTicker() {
	if c.spinStop != nil || c.stopped || !overlaywin.AnimationsEnabled() {
		return
	}
	stopCh := make(chan struct{})
	c.spinStop = stopCh
	go func() {
		t := time.NewTicker(100 * time.Millisecond)
		defer t.Stop()
		for {
			select {
			case <-stopCh:
				return
			case <-t.C:
				mygo.RunOnMain(func() {
					if c.stopped || !c.active || c.contentReady || c.hasError {
						return
					}
					c.chrome.Update(func(st *chromeState) {
						st.SpinStep = (st.SpinStep + 1) % 12
					})
				})
			}
		}
	}()
}

func (c *controller) stopLoadingTimers() {
	if c.loadingTimer != nil {
		c.loadingTimer.Stop()
		c.loadingTimer = nil
	}
	if c.revealTimer != nil {
		c.revealTimer.Stop()
		c.revealTimer = nil
	}
	if c.spinStop != nil {
		close(c.spinStop)
		c.spinStop = nil
	}
}

func (c *controller) markContentLoaded() {
	if c.stopped || !c.active {
		return
	}
	c.stopLoadingTimers()
	c.contentReady = true
	if c.useChrome {
		c.chrome.Update(func(st *chromeState) {
			st.ShowLoading = false
		})
		if !c.hasError && !c.hiddenByGame && c.container != nil && c.container.IsVisible() && c.win != nil && !c.win.IsVisible() {
			c.win.Show()
			if c.webHWND != 0 && !c.lastWebRect.Empty() {
				_ = overlaywin.SetPosTop(c.webHWND, c.lastWebRect, 0)
			}
		}
	}
}

func (c *controller) reloadActivePage() {
	if c.stopped || !c.active || c.win == nil || c.win.Page() == nil {
		return
	}
	if c.useChrome && c.hasError {
		c.hasError = false
		c.contentReady = false
		c.chrome.Update(func(st *chromeState) {
			st.HasError = false
			st.ShowLoading = false
		})
		c.armLoadingTimers()
	}
	c.win.Page().Reload()
}

func (c *controller) applyResizePreset(pageType string) {
	if c.stopped || !c.active {
		return
	}
	switch pageType {
	case "roomMini":
		c.activeLayout.HasCustomRect = false
		c.activeLayout.Percent = 0.45
		c.activeLayout.Ratio = 1.778
	case "roomNormal":
		c.activeLayout.HasCustomRect = false
		c.activeLayout.Percent = 0.72
		c.activeLayout.Ratio = 1.778
	case "roomMax":
		c.activeLayout.HasCustomRect = false
		c.activeLayout.Percent = 0.92
		c.activeLayout.Ratio = 0
	default:
		return
	}
	c.hasPlaced = false
	c.refreshSafely()
}

// Control applies an op 0x78 game -> webview control command.
func (c *controller) Control(cmd weboverlay.ControlCommand) {
	defer cmd.Zero()
	if c.stopped || !c.active {
		return
	}
	if cmd.Identifier != "" && cmd.Identifier != "all" && cmd.Identifier != c.activeID {
		return
	}
	switch cmd.Action {
	case cnproto.WebActionClose:
		c.closeActiveOverlay()
	case cnproto.WebActionShow:
		c.hiddenByGame = false
		if c.gamePID == 0 {
			c.showActiveWindows()
			return
		}
		c.refreshSafely()
	case cnproto.WebActionHide:
		c.hiddenByGame = true
		c.hideWindow()
	case cnproto.WebActionUpdateFrame:
		var frame struct {
			Left   int32 `json:"left"`
			Top    int32 `json:"top"`
			Width  int32 `json:"width"`
			Height int32 `json:"height"`
		}
		if json.Unmarshal(cmd.Params, &frame) == nil && frame.Width > 0 && frame.Height > 0 {
			c.activeLayout.HasCustomRect = true
			c.activeLayout.CustomX = frame.Left
			c.activeLayout.CustomY = frame.Top
			c.activeLayout.CustomW = frame.Width
			c.activeLayout.CustomH = frame.Height
			c.hasPlaced = false
			c.refreshSafely()
		}
	case cnproto.WebActionNativeToJS:
		if c.win != nil {
			_ = evNativeToJS.Emit(c.win, nativeToJSPayload{
				SeqID:  cmd.SeqID,
				Method: cmd.Method,
				Params: string(cmd.Params),
			})
		}
	case cnproto.WebActionBack:
		if c.win != nil && c.win.Page() != nil {
			c.win.Page().GoBack()
		}
	case cnproto.WebActionForward:
		if c.win != nil && c.win.Page() != nil {
			c.win.Page().GoForward()
		}
	case cnproto.WebActionReload:
		c.reloadActivePage()
	case cnproto.WebActionBrowser:
		if c.win != nil && c.win.Page() != nil {
			if valid, err := cnproto.ValidateWebURL(c.win.Page().URL()); err == nil {
				_ = c.emit(weboverlay.Event{Kind: "open_external", URL: []byte(valid)})
			}
		}
	}
}

// JSResponse delivers an op 0x8E reply from the game to the pending JS callback.
func (c *controller) JSResponse(cmd weboverlay.JSResponseCommand) {
	defer cmd.Zero()
	if c.stopped || !c.active || c.win == nil {
		return
	}
	if cmd.Identifier != "" && cmd.Identifier != c.activeID {
		return
	}
	_ = evJSResponse.Emit(c.win, jsRespPayload{
		CallbackID: cmd.CallbackID,
		Data:       string(cmd.Data),
	})
}

// WindowBound handles the broker binding acknowledgement on the UI thread.
func (c *controller) WindowBound(completed weboverlay.Event) {
	if c.stopped || c.bindingRequest == nil {
		return
	}
	if c.bindingRequest.Kind != completed.Kind ||
		c.bindingRequest.Window != completed.Window ||
		c.bindingRequest.GameWindow != completed.GameWindow ||
		c.bindingRequest.RequestID != completed.RequestID {
		return
	}
	c.bindingAcknowledged = true
	c.refreshSafely()
}

func (c *controller) emitOpenedOnce() {
	if c.openedEmitted || !c.active {
		return
	}
	c.openedEmitted = true
	_ = c.emit(weboverlay.Event{Kind: "opened", Identifier: c.activeID})
}

func (c *controller) closeWindowsLocked(syncClose bool) {
	c.replacingView = true
	w := c.win
	cw := c.container
	webHWND := c.webHWND
	rootHWND := c.hwnd
	c.win = nil
	c.container = nil
	c.webHWND = 0
	c.hwnd = 0

	// 1. Hide, collapse to 0x0, and detach WebView2 before closing the
	//    container so the game window never shows a dark/stale child surface
	//    while WebView2 runs ICoreWebView2Controller::Close.
	if webHWND != 0 {
		overlaywin.DetachChild(webHWND)
	} else if w != nil {
		w.Hide()
	}
	if cw != nil {
		if rootHWND != 0 {
			overlaywin.DetachChild(rootHWND)
		} else {
			cw.Hide()
		}
		// Container is pure MyGo Native UI (no WebView2): closes in <1ms so
		// zero WS_CHILD windows remain attached to the game HWND.
		cw.Close()
	}
	overlaywin.FlushDWM()
	c.replacingView = false

	if w == nil {
		return
	}
	if syncClose {
		w.Close()
		return
	}
	// Defer WebView2 destruction slightly while the HWND is already hidden,
	// 0x0, and detached so op 0x91 ("closed"), focus return, and any in-flight
	// JS bridge response complete immediately with zero visual stall.
	timer := time.AfterFunc(20*time.Millisecond, func() {
		mygo.RunOnMain(func() {
			if c.stopped {
				return
			}
			c.closePendingWindow(w)
		})
	})
	c.closingWins = append(c.closingWins, pendingClose{win: w, timer: timer})
}

func (c *controller) closePendingWindow(target *mygo.Window) {
	idx := -1
	for i, pc := range c.closingWins {
		if pc.win == target {
			idx = i
			break
		}
	}
	if idx < 0 {
		return
	}
	pc := c.closingWins[idx]
	c.closingWins = append(c.closingWins[:idx], c.closingWins[idx+1:]...)
	if pc.timer != nil {
		pc.timer.Stop()
	}
	pc.win.Close()
}

func (c *controller) drainPendingCloses() {
	if len(c.closingWins) == 0 {
		return
	}
	pending := c.closingWins
	c.closingWins = nil
	for _, pc := range pending {
		if pc.timer != nil {
			pc.timer.Stop()
		}
		pc.win.Close()
	}
}

// closeActiveOverlay tears down only the active overlay window(s) and emits
// "closed" (op 0x91), keeping the --cnweb-ui helper process warm for the next
// in-game activity open request.
func (c *controller) closeActiveOverlay() {
	if !c.active && c.win == nil && c.container == nil {
		return
	}
	c.stopLoadingTimers()
	closedID := c.activeID
	wasActive := c.active
	c.active = false
	c.activeID = ""
	c.activeURL = ""
	c.openedEmitted = false
	c.hiddenByGame = false
	c.contentReady = false
	c.hasError = false
	c.hasPlaced = false
	c.ownerAttemptedFor = 0
	c.ownerRequested = false
	c.bindingRequest = nil
	c.bindingAcknowledged = false

	hadWindows := c.win != nil || c.container != nil
	if hadWindows {
		c.closeWindowsLocked(false)
	}
	if wasActive {
		_ = c.emit(weboverlay.Event{Kind: "closed", Identifier: closedID})
	}
	if hadWindows {
		c.restoreGameFocus()
		overlaywin.RedrawParent(c.gameWindow)
	}
}

func (c *controller) startProcessWaiter() {
	ev, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return
	}
	c.exitStopEvent = ev
	c.exitWaitDone = make(chan struct{})
	proc := c.gameProcess
	go func() {
		defer close(c.exitWaitDone)
		handles := []windows.Handle{proc, ev}
		res, err := windows.WaitForMultipleObjects(handles, false, windows.INFINITE)
		if err != nil || res == windows.WAIT_OBJECT_0 {
			go mygo.RunOnMain(func() {
				if err != nil {
					c.Stop(1)
					return
				}
				c.Stop(0)
			})
		}
	}()
}

func (c *controller) startWatcher() error {
	w, err := overlaywin.NewWatcher(overlaywin.Identity{PID: c.gamePID, CreationTime: c.gameCreation})
	if err != nil {
		return err
	}
	w.SetOnEvent(c.scheduleRefresh)
	if err := w.Install(); err != nil {
		return err
	}
	c.watcher = w
	return nil
}

func (c *controller) startFallbackTicker() {
	if c.tickRunning || c.stopped {
		return
	}
	c.tickRunning = true
	c.tickStop = make(chan struct{})
	stopCh := c.tickStop
	go func() {
		t := time.NewTicker(150 * time.Millisecond)
		defer t.Stop()
		for {
			select {
			case <-stopCh:
				return
			case <-t.C:
				mygo.RunOnMain(c.refreshSafely)
			}
		}
	}()
}

func (c *controller) scheduleRefresh() {
	if c.stopped || c.refreshQueued {
		return
	}
	c.refreshQueued = true
	go mygo.RunOnMain(func() {
		c.refreshQueued = false
		c.refreshSafely()
	})
}

func (c *controller) refreshSafely() {
	if c.stopped || c.recreating {
		return
	}
	if c.refreshing {
		c.refreshAgain = true
		return
	}
	c.refreshing = true
	c.refreshAgain = false
	c.refresh()
	c.refreshing = false
	if c.refreshAgain && !c.stopped && !c.refreshQueued {
		c.refreshAgain = false
		c.scheduleRefresh()
	}
}

func (c *controller) rootWindow() *mygo.Window {
	if c.useChrome {
		return c.container
	}
	return c.win
}

func (c *controller) computeWebChildRect(bounds overlaywin.Rect, dpi uint32) (cardX, cardY, cardW, cardH int32, webRect overlaywin.Rect) {
	rx, ry, rw, rh := weboverlay.ComputeRect(c.activeLayout, bounds.W, bounds.H)
	borderPx := dipToPx(1, dpi)
	titlePx := int32(0)
	if c.activeLayout.ShowTopBar {
		titlePx = dipToPx(chromeTitleBarDIP, dpi)
	}
	webRect = overlaywin.Rect{
		X: rx + borderPx,
		Y: ry + borderPx + titlePx,
		W: max(rw-2*borderPx, 1),
		H: max(rh-2*borderPx-titlePx, 1),
	}
	return rx, ry, rw, rh, webRect
}

func (c *controller) syncChromeLayout(bounds overlaywin.Rect) {
	if !c.useChrome || c.hwnd == 0 {
		return
	}
	dpi := overlaywin.WindowDPI(c.hwnd)
	rx, ry, rw, rh, webRect := c.computeWebChildRect(bounds, dpi)
	c.chrome.Update(func(st *chromeState) {
		st.Layout = c.activeLayout
		st.CardX = pxToDIP(rx, dpi)
		st.CardY = pxToDIP(ry, dpi)
		st.CardW = pxToDIP(rw, dpi)
		st.CardH = pxToDIP(rh, dpi)
	})
	if c.webHWND != 0 && (!c.hasPlaced || c.lastWebRect != webRect) {
		_ = overlaywin.SetPosTop(c.webHWND, webRect, overlaywin.SWPFrameChanged)
		c.lastWebRect = webRect
	}
}

func (c *controller) refresh() {
	if c.stopped || c.gameProcess == 0 {
		return
	}
	alive, err := overlaywin.ProcessAlive(c.gameProcess)
	if err != nil {
		c.Stop(1)
		return
	}
	if !alive {
		c.Stop(0)
		return
	}
	if !c.active {
		return
	}
	if c.ownerRequested && !c.bindingAcknowledged {
		c.hideWindow()
		return
	}
	if c.destroyedParent != 0 && !overlaywin.IsWindow(c.destroyedParent) {
		c.destroyedParent = 0
	}
	if !overlaywin.CandidateOf(c.gameWindow, c.gamePID) || c.gameWindow == c.destroyedParent {
		next := overlaywin.FindMainWindow(c.gamePID)
		if next == c.destroyedParent {
			next = 0
		}
		c.gameWindow = next
	}
	if c.gameWindow == 0 || overlaywin.Minimized(c.gameWindow) {
		c.hideWindow()
		return
	}
	bounds, err := overlaywin.ClientRectOf(c.gameWindow)
	if err != nil || bounds.Empty() {
		c.hideWindow()
		return
	}
	if c.rootWindow() == nil {
		if err := c.createOverlayWindow(c.gameWindow, bounds); err != nil {
			if !overlaywin.CandidateOf(c.gameWindow, c.gamePID) {
				c.gameWindow = 0
				return
			}
			c.closeActiveOverlay()
			return
		}
	}
	if !overlaywin.IsWindow(c.hwnd) {
		c.hideWindow()
		return
	}
	if overlaywin.HasChildStyle(c.hwnd) {
		parent := overlaywin.Parent(c.hwnd)
		if parent == 0 {
			c.destroyedParent = c.gameWindow
			c.gameWindow = 0
			c.hideWindow()
			return
		}
		if parent != c.gameWindow {
			c.hideWindow()
			c.recreateView()
			return
		}
	}
	if c.ownerAttemptedFor != c.gameWindow {
		c.hideWindow()
		c.ownerAttemptedFor = c.gameWindow
		c.ownerRequested = false
		c.bindingRequest = nil
		c.bindingAcknowledged = false
		c.hasPlaced = false
	}
	if c.preferEmbedding && !c.ownerRequested {
		c.requestBinding("embed_overlay")
		return
	}
	isChild := overlaywin.ChildOf(c.hwnd, c.gameWindow)
	isOwned := overlaywin.Owner(c.hwnd) == c.gameWindow
	if !isChild && !isOwned {
		c.hideWindow()
		if !c.ownerRequested {
			c.requestBinding("bind_overlay")
		}
		return
	}
	var targetRect overlaywin.Rect
	if c.useChrome {
		if isChild {
			targetRect = overlaywin.Rect{X: 0, Y: 0, W: bounds.W, H: bounds.H}
		} else {
			targetRect = bounds
		}
	} else {
		rx, ry, rw, rh := weboverlay.ComputeRect(c.activeLayout, bounds.W, bounds.H)
		if rw <= 0 || rh <= 0 {
			c.hideWindow()
			return
		}
		if isChild {
			targetRect = overlaywin.Rect{X: rx, Y: ry, W: rw, H: rh}
		} else {
			targetRect = overlaywin.Rect{X: bounds.X + rx, Y: bounds.Y + ry, W: rw, H: rh}
		}
	}
	if !c.hasPlaced || c.lastBounds != targetRect || c.lastChild != isChild {
		flags := uintptr(0)
		if isChild && (!c.hasPlaced || !c.lastChild) {
			flags = overlaywin.SWPFrameChanged
		}
		if err := overlaywin.SetPos(c.hwnd, targetRect, flags); err != nil {
			if !overlaywin.IsWindow(c.hwnd) || !overlaywin.CandidateOf(c.gameWindow, c.gamePID) {
				c.hideWindow()
				return
			}
			c.closeActiveOverlay()
			return
		}
		if c.useChrome {
			c.syncChromeLayout(bounds)
		}
		c.lastBounds = targetRect
		c.lastChild = isChild
		c.hasPlaced = true
	} else if c.useChrome {
		c.syncChromeLayout(bounds)
	}
	if !c.stopped && !c.hiddenByGame {
		c.showActiveWindows()
		c.emitOpenedOnce()
	}
}

func (c *controller) showActiveWindows() {
	if c.useChrome {
		if c.container != nil && !c.container.IsVisible() {
			c.container.Show()
		}
		if c.win != nil && c.contentReady && !c.hasError && !c.win.IsVisible() {
			c.win.Show()
			if c.webHWND != 0 && !c.lastWebRect.Empty() {
				_ = overlaywin.SetPosTop(c.webHWND, c.lastWebRect, 0)
			}
		}
		return
	}
	if c.win != nil && !c.win.IsVisible() {
		c.win.Show()
	}
}

func (c *controller) requestBinding(kind string) {
	c.hideWindow()
	c.ownerRequested = true
	c.bindingAcknowledged = false
	c.nextRequestID++
	ev := weboverlay.Event{
		Kind:       kind,
		Window:     strconv.FormatUint(uint64(c.hwnd), 10),
		GameWindow: strconv.FormatUint(uint64(c.gameWindow), 10),
		RequestID:  strconv.FormatUint(c.nextRequestID, 10),
	}
	c.bindingRequest = &ev
	if !c.emit(ev) {
		c.Stop(1)
	}
}

func (c *controller) windowBackground() string {
	// MyGo sets WebView2 DefaultBackgroundColor to transparent only when
	// Transparent=true and BackgroundColor is empty.
	if c.activeLayout.Transparent {
		return ""
	}
	if c.activeLayout.WebBgColor != "" {
		if r, g, b, _, ok := weboverlay.ParseHexColor(c.activeLayout.WebBgColor); ok {
			return "#" + hexByte(r) + hexByte(g) + hexByte(b)
		}
	}
	return "#12141A"
}

func hexByte(v uint8) string {
	const digits = "0123456789ABCDEF"
	return string([]byte{digits[v>>4], digits[v&0x0F]})
}

func (c *controller) pageOptions() mygo.PageOptions {
	return mygo.PageOptions{
		PreloadScript:   buildPreloadScript(preloadConfig{AllowEsc: c.activeLayout.AllowEsc}),
		TrustedOrigins:  []string{"*"},
		DevTools:        mygo.DevToolsDisabled,
		UserAgentSuffix: weboverlay.UserAgentSuffix(c.ctxData),
		Session:         c.webSession,
	}
}

func (c *controller) createStandaloneWindow() error {
	bounds := overlaywin.Rect{X: 120, Y: 80, W: 1120, H: 680}
	if c.useChrome {
		cw := mygo.NewWindow(mygo.WindowOptions{
			Title:             uitext.Localize("Oddward 活动页面"),
			Width:             int(bounds.W),
			Height:            int(bounds.H),
			Frameless:         true,
			Transparent:       true,
			DisableResize:     true,
			DisableMaximize:   true,
			DisableMinimize:   true,
			DisableFullScreen: true,
			DisableShadow:     true,
			SkipTaskbar:       true,
			Hidden:            true,
			Content:           ui.View(c.chrome.View),
		})
		if cw == nil || cw.NativeHandle() == 0 {
			return errWindowCreate
		}
		dpi := overlaywin.WindowDPI(cw.NativeHandle())
		_, _, _, _, webRect := c.computeWebChildRect(bounds, dpi)
		w := mygo.NewWindow(mygo.WindowOptions{
			Title:             uitext.Localize("Oddward 活动内容"),
			URL:               c.activeURL,
			Width:             int(webRect.W),
			Height:            int(webRect.H),
			Frameless:         true,
			Transparent:       c.activeLayout.Transparent,
			BackgroundColor:   c.windowBackground(),
			DisableResize:     true,
			DisableMaximize:   true,
			DisableMinimize:   true,
			DisableFullScreen: true,
			DisableShadow:     true,
			SkipTaskbar:       true,
			Hidden:            true,
			Page:              c.pageOptions(),
		})
		if w == nil || w.NativeHandle() == 0 {
			cw.Close()
			return errWindowCreate
		}
		if err := overlaywin.SetChild(w.NativeHandle(), cw.NativeHandle(), webRect); err != nil {
			w.Close()
			cw.Close()
			return err
		}
		c.attachWindows(cw, w)
		c.syncChromeLayout(bounds)
		return nil
	}

	w := mygo.NewWindow(mygo.WindowOptions{
		Title:             uitext.Localize("Oddward 活动页面"),
		URL:               c.activeURL,
		Width:             int(bounds.W),
		Height:            int(bounds.H),
		Frameless:         true,
		Transparent:       c.activeLayout.Transparent,
		BackgroundColor:   c.windowBackground(),
		DisableResize:     true,
		DisableMaximize:   true,
		DisableMinimize:   true,
		DisableFullScreen: true,
		DisableShadow:     true,
		SkipTaskbar:       true,
		Hidden:            true,
		Page:              c.pageOptions(),
	})
	if w == nil || w.NativeHandle() == 0 {
		return errWindowCreate
	}
	c.attachWindows(nil, w)
	return nil
}

func (c *controller) createOverlayWindow(targetHWND uintptr, bounds overlaywin.Rect) error {
	var cw, w *mygo.Window
	err := overlaywin.WithThreadDPI(targetHWND, func() error {
		if c.useChrome {
			cw = mygo.NewWindow(mygo.WindowOptions{
				Title:             uitext.Localize("Oddward 活动页面"),
				Width:             int(bounds.W),
				Height:            int(bounds.H),
				X:                 int(bounds.X),
				Y:                 int(bounds.Y),
				Frameless:         true,
				Transparent:       true,
				SkipTaskbar:       true,
				AlwaysOnTop:       false,
				DisableResize:     true,
				DisableMaximize:   true,
				DisableMinimize:   true,
				DisableFullScreen: true,
				DisableShadow:     true,
				Hidden:            true,
				Content:           ui.View(c.chrome.View),
			})
			if cw == nil || cw.NativeHandle() == 0 {
				return errWindowCreate
			}
			dpi := overlaywin.WindowDPI(cw.NativeHandle())
			_, _, _, _, webRect := c.computeWebChildRect(bounds, dpi)
			w = mygo.NewWindow(mygo.WindowOptions{
				Title:             uitext.Localize("Oddward 活动内容"),
				URL:               c.activeURL,
				Width:             int(webRect.W),
				Height:            int(webRect.H),
				X:                 int(bounds.X + webRect.X),
				Y:                 int(bounds.Y + webRect.Y),
				Frameless:         true,
				Transparent:       c.activeLayout.Transparent,
				BackgroundColor:   c.windowBackground(),
				SkipTaskbar:       true,
				AlwaysOnTop:       false,
				DisableResize:     true,
				DisableMaximize:   true,
				DisableMinimize:   true,
				DisableFullScreen: true,
				DisableShadow:     true,
				Hidden:            true,
				Page:              c.pageOptions(),
			})
			if w == nil || w.NativeHandle() == 0 {
				cw.Close()
				cw = nil
				return errWindowCreate
			}
			if err := overlaywin.SetChild(w.NativeHandle(), cw.NativeHandle(), webRect); err != nil {
				w.Close()
				cw.Close()
				w, cw = nil, nil
				return err
			}
			_ = overlaywin.SetPosTop(w.NativeHandle(), webRect, overlaywin.SWPFrameChanged)
			return nil
		}

		rx, ry, rw, rh := weboverlay.ComputeRect(c.activeLayout, bounds.W, bounds.H)
		w = mygo.NewWindow(mygo.WindowOptions{
			Title:             uitext.Localize("Oddward 活动页面"),
			URL:               c.activeURL,
			Width:             int(rw),
			Height:            int(rh),
			X:                 int(bounds.X + rx),
			Y:                 int(bounds.Y + ry),
			Frameless:         true,
			Transparent:       c.activeLayout.Transparent,
			BackgroundColor:   c.windowBackground(),
			SkipTaskbar:       true,
			AlwaysOnTop:       false,
			DisableResize:     true,
			DisableMaximize:   true,
			DisableMinimize:   true,
			DisableFullScreen: true,
			DisableShadow:     true,
			Hidden:            true,
			Page:              c.pageOptions(),
		})
		if w == nil || w.NativeHandle() == 0 {
			return errWindowCreate
		}
		return nil
	})
	if err != nil {
		return err
	}
	c.attachWindows(cw, w)
	if c.useChrome {
		c.syncChromeLayout(bounds)
	}
	return nil
}

func (c *controller) attachWindows(cw, w *mygo.Window) {
	c.container = cw
	c.win = w
	c.webHWND = w.NativeHandle()
	if cw != nil {
		c.hwnd = cw.NativeHandle()
		_ = cw.SetIcon(branding.IconPNG)
	} else {
		c.hwnd = c.webHWND
		_ = w.SetIcon(branding.IconPNG)
	}
	c.closeRequested = false
	c.hasPlaced = false
	c.ownerAttemptedFor = 0
	c.ownerRequested = false
	c.bindingRequest = nil
	c.bindingAcknowledged = false

	updateNav := func() {
		if !c.useChrome || c.win != w || w.Page() == nil {
			return
		}
		canBack := w.Page().CanGoBack()
		canFwd := w.Page().CanGoForward()
		c.chrome.Update(func(st *chromeState) {
			st.CanGoBack = canBack
			st.CanGoForward = canFwd
		})
	}

	if page := w.Page(); page != nil {
		page.OnWillNavigate(func(e *mygo.NavigateEvent) {
			if weboverlay.IsCloseURL(e.URL) {
				e.PreventDefault()
				c.closeActiveOverlay()
				return
			}
			if _, err := cnproto.ValidateWebURL(e.URL); err != nil {
				e.PreventDefault()
			}
		})
		page.OnDidNavigate(func(_ string) {
			updateNav()
		})
		page.OnDOMReady(func() {
			if c.win != w {
				return
			}
			c.markContentLoaded()
			updateNav()
		})
		page.OnDidFinishLoad(func() {
			if c.win != w {
				return
			}
			c.markContentLoaded()
			updateNav()
		})
		page.OnDidFailLoad(func(err *mygo.LoadError) {
			if c.win != w || err == nil {
				return
			}
			// Ignore benign navigation cancellations/redirects (WebView2 code 14 / ERR_ABORTED -3).
			if err.Code == 14 || err.Code == -3 {
				return
			}
			if c.useChrome {
				c.stopLoadingTimers()
				c.hasError = true
				c.chrome.Update(func(st *chromeState) {
					st.ShowLoading = false
					st.HasError = true
				})
				if c.win != nil && c.win.IsVisible() {
					c.win.Hide()
				}
			}
		})
		page.OnPageTitleUpdated(func(e *mygo.TitleEvent) {
			if !c.useChrome || c.win != w || e == nil {
				return
			}
			title := strings.TrimSpace(e.Title)
			// Avoid flashing raw request URLs (which may contain query tokens) as
			// the title before the HTML document parses its <title>.
			if strings.HasPrefix(title, "http://") || strings.HasPrefix(title, "https://") {
				return
			}
			if runes := []rune(title); len(runes) > 80 {
				title = string(runes[:80])
			}
			c.chrome.Update(func(st *chromeState) {
				st.PageTitle = title
			})
		})
		page.OnContextMenu(func(e *mygo.ContextMenuEvent) {
			// Allow standard edit menu inside input/textarea fields (e.g. survey
			// answers and customer support chat), hide browser chrome menu elsewhere.
			if !e.Editable {
				e.PreventDefault()
			}
		})
		page.SetWindowOpenHandler(func(req mygo.WindowOpenRequest) *mygo.WindowOptions {
			if req.UserInitiated {
				if valid, err := cnproto.ValidateWebURL(req.URL); err == nil {
					_ = c.emit(weboverlay.Event{Kind: "open_external", URL: []byte(valid)})
				}
			}
			return nil
		})
		page.SetPermissionHandler(func(mygo.PermissionRequest) bool {
			return false
		})
		page.OnWillDownload(func(e *mygo.DownloadEvent) {
			e.PreventDefault()
		})
	}

	root := c.rootWindow()
	root.OnClose(func(_ *mygo.CloseEvent) {
		c.closeRequested = true
	})
	root.OnClosed(func() {
		c.onRootClosed(root)
	})
}

func (c *controller) onRootClosed(root *mygo.Window) {
	if c.stopped || c.replacingView || c.rootWindow() != root {
		return
	}
	c.stopLoadingTimers()
	if c.useChrome {
		if c.win != nil {
			c.replacingView = true
			w := c.win
			webHWND := c.webHWND
			c.win = nil
			c.webHWND = 0
			if webHWND != 0 {
				overlaywin.DetachChild(webHWND)
			}
			w.Close()
			c.replacingView = false
		}
		c.container = nil
	} else {
		c.win = nil
		c.webHWND = 0
	}
	c.hwnd = 0
	c.hasPlaced = false
	if c.closeRequested {
		c.restoreGameFocus()
		if c.active {
			id := c.activeID
			c.active = false
			c.activeID = ""
			c.activeURL = ""
			c.openedEmitted = false
			_ = c.emit(weboverlay.Event{Kind: "closed", Identifier: id})
		}
		return
	}
	dead := c.gameWindow
	if dead == 0 {
		dead = c.ownerAttemptedFor
	}
	c.destroyedParent = dead
	c.gameWindow = 0
	c.ownerAttemptedFor = 0
	c.queueRecreation(50 * time.Millisecond)
}

func (c *controller) recreateView() {
	if c.stopped || c.replacingView || c.rootWindow() == nil {
		return
	}
	c.closeWindowsLocked(true)
	c.hasPlaced = false
	c.ownerAttemptedFor = 0
	c.ownerRequested = false
	c.bindingRequest = nil
	c.bindingAcknowledged = false
	c.queueRecreation(0)
}

func (c *controller) queueRecreation(delay time.Duration) {
	if c.stopped || c.recreating || !c.active {
		return
	}
	if c.gameProcess == 0 {
		return
	}
	alive, err := overlaywin.ProcessAlive(c.gameProcess)
	if err != nil {
		c.Stop(1)
		return
	}
	if !alive {
		c.Stop(0)
		return
	}
	c.recreating = true
	run := func() {
		mygo.RunOnMain(func() {
			c.recreating = false
			if c.stopped || !c.active {
				return
			}
			alive, err := overlaywin.ProcessAlive(c.gameProcess)
			if err != nil {
				c.Stop(1)
				return
			}
			if !alive {
				c.Stop(0)
				return
			}
			c.refreshSafely()
		})
	}
	if delay > 0 {
		if c.recreateTimer != nil {
			c.recreateTimer.Stop()
		}
		c.recreateTimer = time.AfterFunc(delay, run)
	} else {
		go run()
	}
}

func (c *controller) hideWindow() {
	if c.win != nil && c.win.IsVisible() {
		c.win.Hide()
	}
	if c.container != nil && c.container.IsVisible() {
		c.container.Hide()
	}
}

func (c *controller) restoreGameFocus() {
	if c.gameWindow == 0 {
		return
	}
	if overlaywin.IsWindow(c.gameWindow) && overlaywin.Visible(c.gameWindow) && !overlaywin.Minimized(c.gameWindow) {
		overlaywin.SetForeground(c.gameWindow)
	}
}

// Stop releases every native window, WinEvent hook, timer and process handle
// idempotently on the UI thread, then signals helper exit with code.
func (c *controller) Stop(code int) {
	c.stopOnce.Do(func() {
		c.stopped = true
		c.exitCode = code
		c.stopLoadingTimers()
		if c.recreateTimer != nil {
			c.recreateTimer.Stop()
			c.recreateTimer = nil
		}
		if c.tickStop != nil {
			close(c.tickStop)
			c.tickRunning = false
		}
		if c.watcher != nil {
			c.watcher.Uninstall()
			c.watcher = nil
		}
		if c.win != nil || c.container != nil {
			c.closeWindowsLocked(true)
			c.restoreGameFocus()
			overlaywin.RedrawParent(c.gameWindow)
		}
		c.drainPendingCloses()
		if c.exitStopEvent != 0 {
			_ = windows.SetEvent(c.exitStopEvent)
			if c.exitWaitDone != nil {
				<-c.exitWaitDone
			}
			_ = windows.CloseHandle(c.exitStopEvent)
			c.exitStopEvent = 0
		}
		if c.gameProcess != 0 {
			_ = overlaywin.CloseIdentity(c.gameProcess)
			c.gameProcess = 0
		}
		c.ctxData.Zero()
		if c.bridge != nil {
			c.bridge.resetSessionData()
		}
		c.onStop(code)
	})
}

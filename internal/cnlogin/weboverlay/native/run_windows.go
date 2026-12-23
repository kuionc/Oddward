// SPDX-License-Identifier: GPL-3.0-or-later
//go:build windows

// Package native implements Oddward's isolated Edge WebView2 in-game web
// activity overlay helper process (--cnweb-ui). It speaks the bounded JSON
// frame protocol defined in internal/cnlogin/weboverlay over stdin/stdout,
// uses MyGo's built-in Windows WebView2 controller with an ephemeral session,
// and never accesses Oddward's databases or credential stores.
package native

import (
	"context"
	"errors"
	"io"
	"os"
	"sync"
	"sync/atomic"

	"github.com/egoist/mygo"
	"golang.org/x/sys/windows"

	"github.com/nerv-base/Oddward/internal/cnlogin/weboverlay"
	"github.com/nerv-base/Oddward/internal/uitext"
)

// Run checks whether args invoke the isolated web activity overlay helper role
// (`--cnweb-ui`). When handled is true, the caller must exit immediately with
// exitCode without opening databases, account stores or the main launcher UI.
func Run(args []string) (handled bool, exitCode int) {
	if len(args) == 0 || args[0] != weboverlay.Mode {
		return false, 0
	}
	if len(args) != 1 {
		return true, 1
	}
	if !isPipe(os.Stdin) || !isPipe(os.Stdout) {
		return true, 1
	}
	return true, RunStreams(os.Stdin, os.Stdout)
}

func isPipe(f *os.File) bool {
	if f == nil {
		return false
	}
	ft, err := windows.GetFileType(windows.Handle(f.Fd()))
	return err == nil && ft == windows.FILE_TYPE_PIPE
}

// RunStreams runs the isolated WebView2 overlay helper over in and out on the
// main OS thread until closed, EOF, game exit, or protocol rejection.
func RunStreams(in io.Reader, out io.Writer) int {
	if !mygo.WebViewAvailable() {
		_ = weboverlay.WriteFrame(out, weboverlay.Envelope{
			Version: 1,
			Type:    "event",
			Event:   &weboverlay.Event{Kind: "ready"},
		})
		_ = weboverlay.WriteFrame(out, weboverlay.Envelope{
			Version: 1,
			Type:    "event",
			Event:   &weboverlay.Event{Kind: "unavailable", Reason: "webview2_runtime_missing"},
		})
		return 0
	}

	var (
		writeMu sync.Mutex
		closed  atomic.Bool
		code    atomic.Int32
	)
	outbound := make(chan weboverlay.Envelope, 64)
	writerDone := make(chan struct{})

	var ctrl *controller
	finish := func(c int) {
		if closed.Swap(true) {
			return
		}
		code.Store(int32(c))
		writeMu.Lock()
		close(outbound)
		writeMu.Unlock()
		mygo.App.Quit()
	}

	emit := func(ev weboverlay.Event) bool {
		if closed.Load() {
			ev.Zero()
			return false
		}
		env := weboverlay.Envelope{Version: 1, Type: "event", Event: &ev}
		writeMu.Lock()
		defer writeMu.Unlock()
		if closed.Load() {
			ev.Zero()
			return false
		}
		select {
		case outbound <- env:
			return true
		default:
			ev.Zero()
			return false
		}
	}

	go func() {
		defer close(writerDone)
		for env := range outbound {
			err := weboverlay.WriteFrame(out, env)
			env.Zero()
			if err != nil {
				go mygo.RunOnMain(func() {
					if ctrl != nil {
						ctrl.Stop(1)
					} else {
						finish(1)
					}
				})
				return
			}
		}
	}()

	bridge := newBridgeService()
	mygo.Intercept(func(ctx context.Context, call mygo.CallInfo, next func(context.Context) (any, error)) (any, error) {
		if call.Method != bridgeCallMethodID {
			return nil, errBridgeDenied
		}
		return next(ctx)
	})
	mygo.BindAs("WmBridge", bridge)

	uitext.Register()
	mygo.App.OnWindowAllClosed(func() {})
	mygo.App.WhenReady(func() {
		ctrl = newController(emit, finish, bridge)
		bridge.setController(ctrl)
		if !emit(weboverlay.Event{Kind: "ready"}) {
			ctrl.Stop(1)
			return
		}
		go readLoop(in, ctrl)
	})

	if err := mygo.App.Run(); err != nil {
		if !closed.Swap(true) {
			code.Store(1)
			writeMu.Lock()
			close(outbound)
			writeMu.Unlock()
		}
	}
	<-writerDone
	return int(code.Load())
}

func readLoop(in io.Reader, ctrl *controller) {
	for {
		frame, err := weboverlay.ReadFrame(in)
		if err != nil {
			if errors.Is(err, io.EOF) {
				mygo.RunOnMain(func() { ctrl.Stop(0) })
				return
			}
			mygo.RunOnMain(func() { ctrl.Stop(1) })
			return
		}
		switch frame.Type {
		case "context":
			ctxData := *frame.Context
			mygo.RunOnMain(func() { ctrl.UpdateContext(ctxData) })
		case "open":
			cmd := *frame.Open
			mygo.RunOnMain(func() { ctrl.Open(cmd) })
		case "control":
			cmd := *frame.Control
			mygo.RunOnMain(func() { ctrl.Control(cmd) })
		case "js_response":
			cmd := *frame.JSResponse
			mygo.RunOnMain(func() { ctrl.JSResponse(cmd) })
		case "window_bound":
			ev := *frame.Event
			mygo.RunOnMain(func() { ctrl.WindowBound(ev) })
		case "close":
			mygo.RunOnMain(func() { ctrl.Stop(0) })
			return
		default:
			frame.Zero()
			mygo.RunOnMain(func() { ctrl.Stop(1) })
			return
		}
	}
}

// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

// Package native implements Oddward's pure Go + MyGo Native UI login window
// and welcome banner helper process. It speaks the exact bounded JSON frame
// protocol defined in internal/cnlogin/loginui over stdin/stdout and performs
// no network, account-store or credential I/O.
package native

import (
	"errors"
	"io"
	"os"
	"sync"
	"sync/atomic"

	"github.com/egoist/mygo"

	"github.com/nerv-base/Oddward/internal/cnlogin/loginui"
	"github.com/nerv-base/Oddward/internal/uitext"
)

// Run checks whether args invoke the isolated login UI helper role
// (`--cnlogin-ui`). When handled is true, the caller must exit immediately with
// exitCode without opening databases, account stores or the main launcher UI.
func Run(args []string) (handled bool, exitCode int) {
	if len(args) == 0 || args[0] != loginui.Mode {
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
	info, err := f.Stat()
	return err == nil && info.Mode()&os.ModeNamedPipe != 0
}

// RunStreams executes the helper event loop over in and out until closed, EOF,
// user cancel or protocol rejection. It must be called on the main OS thread
// (before any other mygo.App.Run call).
func RunStreams(in io.Reader, out io.Writer) int {
	var (
		writeMu sync.Mutex
		closed  atomic.Bool
		code    atomic.Int32
	)
	outbound := make(chan loginui.Envelope, 64)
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

	emit := func(ev loginui.Event) bool {
		if closed.Load() {
			return false
		}
		env := loginui.Envelope{Version: 1, Type: "event", Event: &ev}
		writeMu.Lock()
		defer writeMu.Unlock()
		if closed.Load() {
			return false
		}
		select {
		case outbound <- env:
			return true
		default:
			return false
		}
	}

	go func() {
		defer close(writerDone)
		for env := range outbound {
			if err := loginui.WriteFrame(out, env); err != nil {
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

	mygo.App.OnWindowAllClosed(func() {})
	uitext.Register()
	mygo.App.WhenReady(func() {
		ctrl = newController(emit, finish)
		if !emit(loginui.Event{Kind: "ready"}) {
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
		frame, err := loginui.ReadFrame(in)
		if err != nil {
			if errors.Is(err, io.EOF) {
				mygo.RunOnMain(func() { ctrl.Stop(0) })
				return
			}
			mygo.RunOnMain(func() { ctrl.Stop(1) })
			return
		}
		switch frame.Type {
		case "model":
			model := *frame.Model
			mygo.RunOnMain(func() { ctrl.Apply(model) })
		case "window_bound":
			// Linux does not bind helper windows into another process; ignore
			// acknowledgements rather than treating them as fatal.
		case "close":
			mygo.RunOnMain(func() { ctrl.Stop(0) })
			return
		default:
			mygo.RunOnMain(func() { ctrl.Stop(1) })
			return
		}
	}
}

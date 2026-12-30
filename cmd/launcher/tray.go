// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows || linux

package main

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"log"
	"math"
	"sync"

	"github.com/egoist/mygo"

	"github.com/nerv-base/Oddward/internal/launcher"
	"github.com/nerv-base/Oddward/internal/launcher/state"
)

// installTray keeps Oddward reachable while the window is hidden. The icon is
// drawn here instead of shipped as artwork: the launcher must not depend on
// campaign media, and a generated ring stays legible on light and dark trays.
func installTray(w *mygo.Window, s *launcher.Shell) {
	show := func() { s.WindowOperated(); showLauncher(w) }
	menu := func() *mygo.Menu {
		return mygo.NewMenu([]*mygo.MenuItem{
			{Label: launcher.Localize("启动游戏"), Click: func(*mygo.MenuItem, *mygo.Window) { launchFromTray(s, show) }},
			{Label: launcher.Localize("显示主界面"), Click: func(*mygo.MenuItem, *mygo.Window) { show() }},
			mygo.Separator(),
			{Label: launcher.Localize("退出 Oddward"), Click: func(*mygo.MenuItem, *mygo.Window) { quitFromTray(s) }},
		})
	}
	s.WindowVisible = func() bool { return w.IsVisible() && !w.IsMinimized() }
	s.ShowWindow = func() { showLauncher(w) }
	tray, err := mygo.NewTray(mygo.TrayOptions{ID: "oddward", Icon: trayIconPNG(), ToolTip: "Oddward", Menu: menu()})
	if err != nil {
		log.Printf("tray unavailable: %v", err)
		s.TrayAvailable = func() bool { return false }
		return
	}
	if s.TrayAvailable == nil {
		s.TrayAvailable = func() bool { return true }
	}
	mygo.App.OnLocaleChanged(func(string) { tray.SetMenu(menu()) })
	tray.OnClick(show)
}

// launchFromTray asks the shell to start the game through its dedicated
// launch-only action. Busy downloads, recovery, or any step that needs user
// input (confirmation, missing path, an open overlay, a busy game session)
// leave state untouched; show the launcher so the user can resolve it there
// without accidentally pausing or changing a download.
func launchFromTray(s *launcher.Shell, show func()) {
	before := s.Model
	s.Dispatch(state.Event{Kind: state.TrayLaunch})
	next := s.Model
	if next.Managed.Phase == before.Managed.Phase && next.Managed.Request == before.Managed.Request {
		show()
	}
}

func showLauncher(w *mygo.Window) {
	w.Show()
	w.Focus()
}

// quitFromTray goes through the same reducer as the in-window exit so an
// in-flight download is stopped the same way.
func quitFromTray(s *launcher.Shell) {
	s.Dispatch(state.Event{Kind: state.RequestQuit})
	if s.Model.Overlay == state.ConfirmQuit {
		s.Dispatch(state.Event{Kind: state.ConfirmExit})
	}
}

// trayIconPNG draws a 32 px ring in the launcher's default accent (cached once).
var trayIconPNG = sync.OnceValue(func() []byte {
	const size = 32
	img := image.NewRGBA(image.Rect(0, 0, size, size))
	accent := color.RGBA{R: 0xFF, G: 0xC8, B: 0x57, A: 0xFF}
	const center = size/2 - 0.5
	const outerSq, innerSq = 12.0 * 12.0, 8.0 * 8.0
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			// 3x3 supersampling keeps the ring smooth at tray sizes.
			var cover float64
			for sy := 0; sy < 3; sy++ {
				dy := float64(y) + (float64(sy)+0.5)/3 - center
				dy2 := dy * dy
				for sx := 0; sx < 3; sx++ {
					dx := float64(x) + (float64(sx)+0.5)/3 - center
					d2 := dx*dx + dy2
					if d2 >= innerSq && d2 <= outerSq {
						cover++
					}
				}
			}
			if cover == 0 {
				continue
			}
			c := accent
			c.A = uint8(math.Round(255 * cover / 9))
			img.SetRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := enc.Encode(&buf, img); err != nil {
		return nil
	}
	return buf.Bytes()
})

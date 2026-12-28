// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package system

import "testing"

func TestPreloadGamePolicy(t *testing.T) {
	b := new(GameDownloadBackend)
	if rate, pause := b.preloadGameRate(0, true); rate != 0 || pause {
		t.Fatal(rate, pause)
	}
	b.SetGamePreloadPolicy(2048, false)
	if rate, pause := b.preloadGameRate(0, true); rate != 2048 || pause {
		t.Fatal(rate, pause)
	}
	b.SetGamePreloadPolicy(0, false)
	if rate, pause := b.preloadGameRate(3072, true); rate != 3072 || pause {
		t.Fatal(rate, pause)
	}
	if rate, pause := b.preloadGameRate(0, true); rate != 0 || pause {
		t.Fatal(rate, pause)
	}
	b.SetGamePreloadPolicy(2048, true)
	if rate, pause := b.preloadGameRate(256, true); rate != 256 || !pause {
		t.Fatal(rate, pause)
	}
	if rate, pause := b.preloadGameRate(0, false); rate != 0 || pause {
		t.Fatal(rate, pause)
	}
}

// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !linux

package launcher

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/nerv-base/Oddward/internal/launcher/state"
)

func TestProtonSettingsAbsentOutsideLinux(t *testing.T) {
	m := normalFixture(state.ManagedReady)
	m.ReducedMotion = true
	s := NewShell(m)
	t.Cleanup(s.Dispose)
	tt := ui.NewTester(s.View, 1024, 631)
	if err := tt.Click("启动器设置"); err != nil {
		t.Fatal(err)
	}
	if _, ok := tt.AccessByRole(ui.RoleTab, "Proton"); ok {
		t.Fatal("Proton settings tab must not be rendered outside Linux")
	}
}

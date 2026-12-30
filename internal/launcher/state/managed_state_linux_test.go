//go:build linux

// SPDX-License-Identifier: GPL-3.0-or-later

package state

import (
	"path/filepath"
	"testing"
)

func managedRootTestAliases(base string) []struct {
	name, path string
	same       bool
} {
	return []struct {
		name, path string
		same       bool
	}{
		{"same-root", base, true},
		{"clean-alias", filepath.Join(base, "."), true},
		{"case-different", "/games/nte", false},
		{"different-root", "/games/other", false},
	}
}

func managedRootTestSample() string { return "/games/NTE" }

func TestLinuxCaseDistinctRootResetsLaunchState(t *testing.T) {
	m := normalFixture(ManagedReady)
	m.Managed.Root = "/Games/NTE"
	m.Managed.RiskAccepted = true
	m.Download.Current = "1.6.9"
	m.Download.Branch = GameEditionFHD
	m.Download.PendingBranch = GameEditionHD
	m.Download.Verified = true
	m.Overlay = LocateGame
	m, _ = Reduce(m, Event{Kind: ManagedSelectPath, Path: "/Games/nte"})
	m, fx := Reduce(m, Event{Kind: ManagedLocated, Token: m.Managed.Request, Path: "/Games/nte"})
	if m.Managed.RiskAccepted || m.Managed.Root != "/Games/nte" || !hasManagedEffect(fx, SaveManagedSettings) {
		t.Fatalf("adopted case-distinct root: %+v %+v", m.Managed, fx)
	}
	if m.Download.Current != "" || m.Download.Branch != "" || m.Download.PendingBranch != "" || m.Download.Verified {
		t.Fatalf("case-distinct root retained download state: %+v", m.Download)
	}
	next, fx := Reduce(m, Event{Kind: Primary})
	if next.Overlay != LaunchNotice || len(fx) != 0 {
		t.Fatalf("case-distinct root bypassed fresh consent: %+v %+v", next.Overlay, fx)
	}
}

// SPDX-License-Identifier: GPL-3.0-or-later

package state

import "testing"

func TestTrayLaunchDoesNotPauseRunningFormalUpdate(t *testing.T) {
	m := pollableDownloadModel()
	m.Managed.RiskAccepted = true
	m.Managed.Phase = ManagedReady
	m.Download.Kind, m.Download.Phase, m.Download.Stage = DownloadUpdate, DownloadRunning, StageNetwork
	if p := Present(m); p.Primary != "暂停下载" {
		t.Fatalf("fixture should be a formal update in progress: %+v", p)
	}
	before := m
	next, fx := Reduce(m, Event{Kind: TrayLaunch})
	if hasManagedEffect(fx, EffectDownloadPause) {
		t.Fatalf("tray launch paused the running update: %+v", fx)
	}
	if len(fx) != 0 || next.Download != before.Download || next.Managed != before.Managed {
		t.Fatalf("tray launch changed busy update state: download=%+v managed=%+v fx=%+v", next.Download, next.Managed, fx)
	}
	if p := Present(next); p.Primary != "暂停下载" {
		t.Fatalf("running update primary changed after tray launch: %+v", p)
	}
}

func TestTrayLaunchStartsWhenReady(t *testing.T) {
	m := normalFixture(ManagedReady)
	m.Managed.RiskAccepted = true
	next, fx := Reduce(m, Event{Kind: TrayLaunch})
	if next.Managed.Phase != ManagedPreparing || next.Managed.Request != m.Managed.Request+1 || !hasManagedEffect(fx, PrepareManagedLogin) {
		t.Fatalf("ready tray launch did not prepare the game: managed=%+v fx=%+v", next.Managed, fx)
	}
	if hasManagedEffect(fx, EffectDownloadPause) || hasManagedEffect(fx, EffectDownloadPlan) {
		t.Fatalf("tray launch dispatched a download action: %+v", fx)
	}
}

func TestTrayLaunchShowsNeedsUIWithoutMutatingState(t *testing.T) {
	for _, mutate := range []func(*Model){
		func(m *Model) { m.Managed.RiskAccepted = false },
		func(m *Model) { m.Managed.Root = "" },
		func(m *Model) { m.Overlay = LaunchNotice },
	} {
		m := normalFixture(ManagedReady)
		m.Managed.RiskAccepted = true
		mutate(&m)
		next, fx := Reduce(m, Event{Kind: TrayLaunch})
		if len(fx) != 0 || next != m {
			t.Fatalf("tray launch in needs-UI state mutated state: fx=%+v", fx)
		}
	}
}

func TestTrayLaunchBlocksRecoveryScanAndPlanOperations(t *testing.T) {
	for _, tc := range []struct {
		name  string
		apply func(*Model)
	}{
		{
			name: "recovery scan",
			apply: func(m *Model) {
				m.Download.Kind = DownloadNone
				m.Download.Phase = DownloadIdle
				m.Download.Stage = StageIdle
				m.Download.operation = downloadOperationRecover
			},
		},
		{
			name: "plan",
			apply: func(m *Model) {
				m.Download.Kind = DownloadNone
				m.Download.Phase = DownloadIdle
				m.Download.Stage = StagePlanning
				m.Download.operation = downloadOperationPlan
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := normalFixture(ManagedReady)
			m.Managed.RiskAccepted = true
			tc.apply(&m)
			before := m
			next, fx := Reduce(m, Event{Kind: TrayLaunch})
			if len(fx) != 0 || next != before {
				t.Fatalf("tray launch changed non-idle download operation state: fx=%+v download=%+v managed=%+v", fx, next.Download, next.Managed)
			}
		})
	}
}

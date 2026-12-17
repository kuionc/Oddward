// SPDX-License-Identifier: GPL-3.0-or-later

package state

import "testing"

func TestOfferTagUpdateOffersUpdateEvenWhenBaseVersionMatches(t *testing.T) {
	m := pollableDownloadModel()
	m.Managed.RiskAccepted = true
	m.Download.Current = "1.6.6"
	m.Download.Branch = GameEditionFHD
	m.Download.Preload = PreloadStateAvailable
	m.Download.PreloadVersion = "1.7.0"

	m, _ = Reduce(m, Event{Kind: DownloadOfferPollRequest})
	m, fx := Reduce(m, Event{
		Kind:           DownloadOfferPolled,
		Token:          m.Download.OfferRequest,
		Path:           m.Managed.Root,
		CurrentVersion: "1.6.6",
		Branch:         GameEditionFHD,
		Message:        "1.6.6",
		HasTagUpdate:   true,
	})
	if len(fx) != 0 {
		t.Fatalf("offer poll emitted unexpected effects: %+v", fx)
	}
	if !m.Download.OfferTagUpdate || !PresentDownload(m).OfferTagUpdate {
		t.Fatalf("OfferTagUpdate not projected: %+v", PresentDownload(m))
	}
	if p := Present(m); p.Primary != "更新游戏" || !p.Enabled {
		t.Fatalf("tag update offer did not take primary action: %+v", p)
	}
	if chip := PresentPreload(m); chip.Visible {
		t.Fatalf("preload chip should hide while tag update offer takes primary: %+v", chip)
	}

	// Clicking primary plans the update, and commit clears OfferTagUpdate.
	m, fx = Reduce(m, Event{Kind: Primary})
	requireDownloadEffect(t, m, fx, EffectDownloadPlan)
	m, fx = Reduce(m, Event{Kind: DownloadPlanned, Token: m.Download.Request, Message: "1.6.6", Total: 4 << 20, Needed: 16 << 20, Free: 64 << 20})
	requireDownloadEffect(t, m, fx, EffectDownloadRun)
	m, _ = Reduce(m, downloadEvent(m, DownloadStarted))
	m, fx = Reduce(m, downloadEvent(m, DownloadVerified))
	requireDownloadEffect(t, m, fx, EffectDownloadCommit)
	m, _ = Reduce(m, Event{Kind: DownloadCommitted, Token: m.Download.Request, Message: "1.6.6", Branch: GameEditionFHD})
	if m.Download.OfferTagUpdate {
		t.Fatalf("OfferTagUpdate survived commit: %+v", m.Download)
	}
	if p := Present(m); p.Primary != "启动游戏" {
		t.Fatalf("primary after tag commit = %+v, want 启动游戏", p)
	}
}

func TestInstallDialogBranchSelectionDefaultsAndReplansWhenRootChosen(t *testing.T) {
	m := InitialNormal()
	m.Managed.Phase = ManagedUnlocated
	m, _ = Reduce(m, Event{Kind: OpenInstallPath})
	if got := PresentDownload(m).InstallBranch; got != GameEditionFHD {
		t.Fatalf("default InstallBranch = %q, want %q", got, GameEditionFHD)
	}

	// Switching before choosing a folder updates InstallBranch without planning.
	m, fx := Reduce(m, Event{Kind: DownloadBranchSelect, Branch: GameEditionHD})
	if len(fx) != 0 || PresentDownload(m).InstallBranch != GameEditionHD {
		t.Fatalf("branch select before folder: branch=%q fx=%+v", PresentDownload(m).InstallBranch, fx)
	}

	// Invalid branches are ignored.
	bad, fx := Reduce(m, Event{Kind: DownloadBranchSelect, Branch: "PC_150"})
	if bad != m || len(fx) != 0 {
		t.Fatalf("invalid edition accepted: %+v %+v", bad.Download, fx)
	}

	// Once a folder is picked and planned, switching back to FHD immediately replans.
	m, fx = Reduce(m, Event{Kind: InstallLocateRequest, Enabled: true})
	requireDownloadEffect(t, m, fx, EffectInstallLocate)
	m, fx = Reduce(m, Event{Kind: InstallLocated, Token: m.Download.Request, Path: `D:\FreshGame`})
	requireDownloadEffect(t, m, fx, EffectDownloadPlan)
	m, fx = Reduce(m, Event{Kind: DownloadPlanned, Token: m.Download.Request, Message: "1.6.3", Total: 50 << 30, Needed: 60 << 30, Free: 200 << 30})
	if len(fx) != 0 || !m.Download.AwaitingConfirmation {
		t.Fatalf("fresh install should await confirmation: %+v %+v", m.Download, fx)
	}
	m, fx = Reduce(m, Event{Kind: DownloadBranchSelect, Branch: GameEditionFHD})
	requireDownloadEffect(t, m, fx, EffectDownloadPlan)
	if m.Download.InstallBranch != GameEditionFHD || m.Download.Kind != DownloadInstall {
		t.Fatalf("branch switch did not replan fresh install: %+v", m.Download)
	}
}

func TestSwitchBranchFromGameSettingsPlansUpdateAndUpdatesBranch(t *testing.T) {
	m := pollableDownloadModel()
	m.Managed.RiskAccepted = true
	m.Download.Current = "1.6.6"
	m.Download.Branch = GameEditionFHD
	m.Download.Preload = PreloadStateWaitingRelease
	m.Download.PreloadVersion = "1.7.0"
	m.Overlay = GameSettings

	p := PresentDownload(m)
	if !p.CanSwitchBranch || p.BranchLabel != "极致" || p.SwitchBranchTarget != GameEditionHD || p.SwitchBranchLabel != "高清" {
		t.Fatalf("unexpected edition presentation: %+v", p)
	}

	// Blocked while game is running.
	running := m
	running.Download.GameRunning = true
	if PresentDownload(running).CanSwitchBranch {
		t.Fatal("branch switch allowed while game running")
	}
	if n, fx := Reduce(running, Event{Kind: DownloadSwitchBranchRequest}); len(fx) != 0 || n.Download.PendingBranch != "" {
		t.Fatalf("branch switch started while game running: %+v %+v", n.Download, fx)
	}

	// Legacy PC_150 has no counterpart edition.
	legacy := m
	legacy.Download.Branch = "PC_150"
	if PresentDownload(legacy).CanSwitchBranch {
		t.Fatal("legacy branch unexpectedly offered edition switch")
	}

	// Trigger switch from GameSettings: closes overlay, bypasses preload reconcile, plans update.
	m, fx := Reduce(m, Event{Kind: DownloadSwitchBranchRequest})
	requireDownloadEffect(t, m, fx, EffectDownloadPlan)
	if m.Overlay != NoOverlay || m.Download.PendingBranch != GameEditionHD || m.Download.Kind != DownloadUpdate {
		t.Fatalf("branch switch transition: overlay=%v download=%+v", m.Overlay, m.Download)
	}

	// Cancelling clears PendingBranch and keeps original Branch.
	cancelled, _ := Reduce(m, Event{Kind: DownloadCancel})
	cancelled, _ = Reduce(cancelled, downloadEvent(cancelled, DownloadCancelled))
	if cancelled.Download.PendingBranch != "" || cancelled.Download.Branch != GameEditionFHD {
		t.Fatalf("cancel did not clear PendingBranch: %+v", cancelled.Download)
	}

	// Full commit updates Branch to PC_160_HD and clears PendingBranch.
	m, fx = Reduce(m, Event{Kind: DownloadPlanned, Token: m.Download.Request, Message: "1.6.3", Total: 8 << 30, Needed: 12 << 30, Free: 100 << 30})
	requireDownloadEffect(t, m, fx, EffectDownloadRun)
	m, _ = Reduce(m, downloadEvent(m, DownloadStarted))
	m, fx = Reduce(m, downloadEvent(m, DownloadVerified))
	requireDownloadEffect(t, m, fx, EffectDownloadCommit)
	m, _ = Reduce(m, Event{Kind: DownloadCommitted, Token: m.Download.Request, Message: "1.6.3", Branch: GameEditionHD})
	if m.Download.Branch != GameEditionHD || m.Download.PendingBranch != "" || m.Download.Current != "1.6.3" {
		t.Fatalf("commit did not update branch: %+v", m.Download)
	}
	if p := PresentDownload(m); p.BranchLabel != "高清" || p.SwitchBranchTarget != GameEditionFHD || p.SwitchBranchLabel != "极致" {
		t.Fatalf("post-switch presentation = %+v", p)
	}
}

func TestSwitchBranchPreparesUnadoptedBaselineFirst(t *testing.T) {
	m := downloadModel()
	m.Overlay = GameSettings
	m, _ = Reduce(m, Event{Kind: DownloadOfferPollRequest})
	m, _ = Reduce(m, Event{
		Kind:           DownloadOfferPolled,
		Token:          m.Download.OfferRequest,
		Path:           m.Managed.Root,
		CurrentVersion: "1.6.6",
		Branch:         GameEditionFHD,
		Message:        "1.6.6",
		NeedsAdoption:  true,
	})
	m, fx := Reduce(m, Event{Kind: DownloadSwitchBranchRequest})
	requireDownloadEffect(t, m, fx, EffectInstallAdopt)
	if m.Overlay != NoOverlay || m.Download.PendingBranch != GameEditionHD {
		t.Fatalf("adoption step lost PendingBranch or kept overlay: %v %+v", m.Overlay, m.Download)
	}
	m, fx = Reduce(m, Event{Kind: InstallAdopted, Token: m.Download.Request, Message: "1.6.6", Branch: GameEditionFHD})
	requireDownloadEffect(t, m, fx, EffectDownloadPlan)
	if m.Download.PendingBranch != GameEditionHD || m.Download.Kind != DownloadUpdate {
		t.Fatalf("post-adopt did not continue branch switch plan: %+v", m.Download)
	}
}

func TestTagOnlyUpdateLeavesFuturePreloadAlone(t *testing.T) {
	m := pollableDownloadModel()
	m.Managed.RiskAccepted = true
	m.Download.Preload = PreloadStateWaitingRelease
	m.Download.PreloadVersion = "1.7.0"
	m, _ = Reduce(m, Event{Kind: DownloadOfferPollRequest})
	m, _ = Reduce(m, Event{Kind: DownloadOfferPolled, Token: m.Download.OfferRequest, Path: m.Managed.Root, CurrentVersion: "1.6.6", Branch: GameEditionFHD, Message: "1.6.6", HasTagUpdate: true})
	m, fx := Reduce(m, Event{Kind: Primary})
	requireDownloadEffect(t, m, fx, EffectDownloadPlan)
	if m.Download.Kind != DownloadUpdate || m.Download.Preload != PreloadStateWaitingRelease {
		t.Fatalf("unexpected preload change: %+v", m.Download)
	}
}

func TestSwitchClearsOldEditionOffer(t *testing.T) {
	m := pollableDownloadModel()
	m.Managed.RiskAccepted = true
	m.Overlay = GameSettings
	m, _ = Reduce(m, Event{Kind: DownloadOfferPollRequest})
	m, _ = Reduce(m, Event{Kind: DownloadOfferPolled, Token: m.Download.OfferRequest, Path: m.Managed.Root, CurrentVersion: "1.6.6", Branch: GameEditionFHD, Message: "1.6.6", Enabled: true, Body: "1.7.0"})
	m, _ = Reduce(m, Event{Kind: DownloadSwitchBranchRequest})
	m, _ = Reduce(m, Event{Kind: DownloadPlanned, Token: m.Download.Request, Message: "1.6.3", Total: 10, Needed: 15, Free: 200})
	m, _ = Reduce(m, downloadEvent(m, DownloadStarted))
	m, _ = Reduce(m, downloadEvent(m, DownloadVerified))
	m, _ = Reduce(m, Event{Kind: DownloadCommitted, Token: m.Download.Request, Message: "1.6.3", Branch: GameEditionHD})
	if m.Download.Branch != GameEditionHD || Present(m).Primary != "启动游戏" || PresentPreload(m).Visible {
		t.Fatalf("old edition offer survived: %+v", PresentDownload(m))
	}
}

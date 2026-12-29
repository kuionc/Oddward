// SPDX-License-Identifier: GPL-3.0-or-later

package state

import (
	"testing"
)

func TestDefaultProtonSettingsFollowLLauncher(t *testing.T) {
	s := DefaultProtonSettings()
	if !s.UseWayland || !s.UseSDLInput || !s.UseFSync || !s.UseESync {
		t.Fatalf("defaults = %+v", s)
	}
	if s.UseGamescope || s.UseGameMode || s.UseMangoHud || s.UseDXVKAsync || s.UsePrimeOffload ||
		s.DLSSUpgrade || s.DLSSIndicator || s.UseVKReflex || s.UseCanonicalHole {
		t.Fatalf("optional defaults should be off: %+v", s)
	}
	if s.GamescopeMode != "fullscreen" || s.GamescopeUpscaler != "auto" {
		t.Fatalf("gamescope defaults = %+v", s)
	}
}

func TestProtonSettingsReducerApplySaveAndDetect(t *testing.T) {
	m := InitialNormal()
	m.Page, m.SettingsSection = LauncherSettings, SettingsProton
	want := DefaultProtonSettings()
	want.UseGamescope = true
	m, fx := Reduce(m, Event{Kind: ProtonSettingsApply, ProtonSettings: want})
	if len(fx) != 1 || fx[0].Kind != EffectSaveProtonSettings || fx[0].ProtonSettings != want || !m.Proton.Saving || m.Proton.Request == 0 {
		t.Fatalf("apply = %+v, %+v", m.Proton, fx)
	}
	token := m.Proton.Request
	m, _ = Reduce(m, Event{Kind: ProtonSettingsSaved, Token: token, ProtonSettings: want})
	if m.Proton.Saving || !m.Proton.Saved || m.Proton.Settings != want || m.Proton.Error != "" {
		t.Fatalf("saved = %+v", m.Proton)
	}

	m, fx = Reduce(m, Event{Kind: ProtonSettingsDetect})
	if len(fx) != 1 || fx[0].Kind != EffectDetectProtonSettings || !m.Proton.Detecting {
		t.Fatalf("detect = %+v, %+v", m.Proton, fx)
	}
	det := ProtonDetection{Capabilities: ProtonCapabilities{HasGamescope: true, HasNVIDIA: true}}
	det.SetCandidates([]string{"/proton/dw", "/proton/classic"})
	m, _ = Reduce(m, Event{Kind: ProtonSettingsDetected, Token: m.Proton.DetectRequest, ProtonDetection: det})
	if m.Proton.Detecting || m.Proton.Capabilities != det.Capabilities || m.Proton.CandidateCount != 2 || m.Proton.Candidates[0] != "/proton/dw" {
		t.Fatalf("detected = %+v", m.Proton)
	}

	failed, _ := Reduce(m, Event{Kind: ProtonSettingsApply, ProtonSettings: DefaultProtonSettings()})
	failed, _ = Reduce(failed, Event{Kind: ProtonSettingsSaveFailed, Token: failed.Proton.Request, Message: "bad"})
	if failed.Proton.Saving || failed.Proton.Saved || failed.Proton.Error != "bad" || failed.Proton.Settings != want {
		t.Fatalf("failed save = %+v", failed.Proton)
	}
}

func TestProtonSelectionClearsFeedbackAndWrongSectionIgnoresApply(t *testing.T) {
	m := InitialNormal()
	m.Page, m.SettingsSection = LauncherSettings, SettingsGeneral
	m, fx := Reduce(m, Event{Kind: ProtonSettingsApply, ProtonSettings: DefaultProtonSettings()})
	if len(fx) != 0 || m.Proton.Saving {
		t.Fatalf("apply outside Proton page: %+v %+v", m.Proton, fx)
	}
	m.SettingsSection = SettingsProton
	m.Proton.Saved, m.Proton.Error = true, "old"
	m, _ = Reduce(m, Event{Kind: SelectLauncherSettingsSection, Index: uint8(SettingsGeneral)})
	m, _ = Reduce(m, Event{Kind: SelectLauncherSettingsSection, Index: uint8(SettingsProton)})
	if m.Proton.Saved || m.Proton.Error != "" {
		t.Fatalf("selection did not clear feedback: %+v", m.Proton)
	}
}

func TestAccountBackendReducerApplyDetectAndErrors(t *testing.T) {
	m := InitialNormal()
	m.Page, m.SettingsSection = LauncherSettings, SettingsProton

	m, fx := Reduce(m, Event{Kind: AccountBackendApply, AccountBackend: "bitwarden"})
	if len(fx) != 1 || fx[0].Kind != EffectSaveAccountBackend || fx[0].AccountBackend != "bitwarden" || !m.Proton.Account.Saving || m.Proton.Account.Request == 0 {
		t.Fatalf("apply = %+v %+v", m.Proton.Account, fx)
	}
	token := m.Proton.Account.Request
	m, _ = Reduce(m, Event{Kind: AccountBackendSaved, Token: token, AccountBackend: "bitwarden"})
	if m.Proton.Account.Saving || !m.Proton.Account.Saved || m.Proton.Account.Status.Stored != "bitwarden" || m.Proton.Account.Status.Effective != "bitwarden" {
		t.Fatalf("saved = %+v", m.Proton.Account)
	}
	m, _ = Reduce(m, Event{Kind: AccountBackendApply, AccountBackend: "secret-service"})
	m, _ = Reduce(m, Event{Kind: AccountBackendSaveFailed, Token: m.Proton.Account.Request, Message: "denied"})
	if m.Proton.Account.Saving || m.Proton.Account.Saved || m.Proton.Account.Error != "denied" || m.Proton.Account.Status.Stored != "bitwarden" {
		t.Fatalf("failed save = %+v", m.Proton.Account)
	}

	m, fx = Reduce(m, Event{Kind: AccountBackendDetect})
	if len(fx) != 1 || fx[0].Kind != EffectDetectAccountBackend || !m.Proton.Account.Detecting || m.Proton.Account.DetectRequest == 0 {
		t.Fatalf("detect = %+v %+v", m.Proton.Account, fx)
	}
	status := AccountBackendStatus{Stored: "auto", Effective: "auto", ActiveStorageKind: "memory", SecretServiceError: "The name is not activatable"}
	m, _ = Reduce(m, Event{Kind: AccountBackendDetected, Token: m.Proton.Account.DetectRequest, AccountStorage: status})
	if m.Proton.Account.Detecting || m.Proton.Account.DetectError != "" || !m.Proton.Account.Loaded || m.Proton.Account.Status != status {
		t.Fatalf("detected = %+v", m.Proton.Account)
	}
	m, _ = Reduce(m, Event{Kind: AccountBackendDetect})
	failedDetect, _ := Reduce(m, Event{Kind: AccountBackendDetectFailed, Token: m.Proton.Account.DetectRequest, Message: "probe failed"})
	if failedDetect.Proton.Account.Detecting || failedDetect.Proton.Account.DetectError != "probe failed" {
		t.Fatalf("detect failed = %+v", failedDetect.Proton.Account)
	}
}

func TestAccountBackendLateDetectCannotOverwriteSavedSelection(t *testing.T) {
	m := InitialNormal()
	m.Page, m.SettingsSection = LauncherSettings, SettingsProton
	m, fx := Reduce(m, Event{Kind: AccountBackendDetect})
	if len(fx) != 1 || fx[0].Kind != EffectDetectAccountBackend {
		t.Fatalf("detect effect = %+v", fx)
	}
	detectToken := m.Proton.Account.DetectRequest
	m, _ = Reduce(m, Event{Kind: AccountBackendApply, AccountBackend: "bitwarden"})
	if m.Proton.Account.Detecting || m.Proton.Account.DetectRequest == detectToken {
		t.Fatalf("save did not invalidate in-flight detect: %+v", m.Proton.Account)
	}
	saveToken := m.Proton.Account.Request
	m, _ = Reduce(m, Event{Kind: AccountBackendSaved, Token: saveToken, AccountBackend: "bitwarden"})
	if m.Proton.Account.Status.Stored != "bitwarden" || m.Proton.Account.Status.Effective != "bitwarden" {
		t.Fatalf("saved selection = %+v", m.Proton.Account.Status)
	}
	oldStatus := AccountBackendStatus{Stored: "auto", Effective: "auto", SecretServiceError: "old probe"}
	m, late := Reduce(m, Event{Kind: AccountBackendDetected, Token: detectToken, AccountStorage: oldStatus})
	if len(late) != 0 || m.Proton.Account.Status.Stored != "bitwarden" || m.Proton.Account.Status.Effective != "bitwarden" {
		t.Fatalf("late detect overwrote saved selection: %+v", m.Proton.Account.Status)
	}
	m, late = Reduce(m, Event{Kind: AccountBackendDetectFailed, Token: detectToken, Message: "late error"})
	if len(late) != 0 || m.Proton.Account.DetectError != "" {
		t.Fatalf("late detect failure changed state: %+v", m.Proton.Account)
	}
	// A fresh probe after saving must report the saved selection, including
	// after a restart where the preference file is loaded again.
	m, fx = Reduce(m, Event{Kind: AccountBackendDetect})
	if len(fx) != 1 || fx[0].Token != m.Proton.Account.DetectRequest {
		t.Fatalf("fresh detect effect = %+v", fx)
	}
	m, _ = Reduce(m, Event{Kind: AccountBackendDetected, Token: m.Proton.Account.DetectRequest, AccountStorage: AccountBackendStatus{Stored: "bitwarden", Effective: "bitwarden", ActiveStorageKind: "memory"}})
	if m.Proton.Account.Status.Stored != "bitwarden" || m.Proton.Account.Status.Effective != "bitwarden" {
		t.Fatalf("fresh detect selection = %+v", m.Proton.Account.Status)
	}
}

func TestAccountBackendDetectReplacesInFlightProbe(t *testing.T) {
	m := InitialNormal()
	m, first := Reduce(m, Event{Kind: AccountBackendDetect})
	if len(first) != 1 || first[0].Kind != EffectDetectAccountBackend {
		t.Fatalf("first detect = %+v", first)
	}
	staleToken := first[0].Token
	m, second := Reduce(m, Event{Kind: AccountBackendDetect})
	if len(second) != 1 || second[0].Kind != EffectDetectAccountBackend || second[0].Token == staleToken ||
		!m.Proton.Account.Detecting || m.Proton.Account.DetectRequest != second[0].Token {
		t.Fatalf("replacement detect = %+v %+v", m.Proton.Account, second)
	}
	m, late := Reduce(m, Event{Kind: AccountBackendDetected, Token: staleToken, AccountStorage: AccountBackendStatus{ActiveStorageKind: "memory"}})
	if len(late) != 0 || m.Proton.Account.Status.ActiveStorageKind != "" {
		t.Fatalf("stale detect result applied: %+v", m.Proton.Account.Status)
	}
	m, _ = Reduce(m, Event{Kind: AccountBackendDetected, Token: m.Proton.Account.DetectRequest, AccountStorage: AccountBackendStatus{ActiveStorageKind: "secret-service"}})
	if m.Proton.Account.Detecting || m.Proton.Account.Status.ActiveStorageKind != "secret-service" {
		t.Fatalf("replacement detect result = %+v", m.Proton.Account)
	}
	// Saving still blocks probes until the active save transaction finishes.
	m.Page, m.SettingsSection = LauncherSettings, SettingsProton
	m, applied := Reduce(m, Event{Kind: AccountBackendApply, AccountBackend: "bitwarden"})
	if len(applied) != 1 || !m.Proton.Account.Saving || m.Proton.Account.Detecting {
		t.Fatalf("save did not invalidate detect: %+v %+v", m.Proton.Account, applied)
	}
	m, blocked := Reduce(m, Event{Kind: AccountBackendDetect})
	if len(blocked) != 0 || m.Proton.Account.Detecting {
		t.Fatalf("detect started during save: %+v %+v", m.Proton.Account, blocked)
	}
}

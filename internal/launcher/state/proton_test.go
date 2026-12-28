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

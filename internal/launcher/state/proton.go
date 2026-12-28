// SPDX-License-Identifier: GPL-3.0-or-later

package state

// ProtonSettings is the Linux-only Proton launch configuration persisted in
// proton.json. All fields are comparable so Model remains comparable.
type ProtonSettings struct {
	ProtonPath         string `json:"protonPath"`
	PrefixPath         string `json:"prefixPath"`
	WindowsRoot        string `json:"windowsRoot"`
	HelperPath         string `json:"helperPath"`
	UseGamescope       bool   `json:"useGamescope"`
	GamescopeMode      string `json:"gamescopeMode"`
	GamescopeUpscaler  string `json:"gamescopeUpscaler"`
	GamescopeRenderRes string `json:"gamescopeRenderRes"`
	GamescopeOutputRes string `json:"gamescopeOutputRes"`
	GamescopeFPSLimit  int    `json:"gamescopeFPSLimit"`
	GamescopeHDR       bool   `json:"gamescopeHDR"`
	GamescopeExtraArgs string `json:"gamescopeExtraArgs"`
	UseGameMode        bool   `json:"useGameMode"`
	GameModeCommand    string `json:"gameModeCommand"`
	UseMangoHud        bool   `json:"useMangoHud"`
	UseWayland         bool   `json:"useWayland"`
	UseSDLInput        bool   `json:"useSDLInput"`
	UseDXVKAsync       bool   `json:"useDXVKAsync"`
	UseFSync           bool   `json:"useFSync"`
	UseESync           bool   `json:"useESync"`
	UsePrimeOffload    bool   `json:"usePrimeOffload"`
	DLSSUpgrade        bool   `json:"dlssUpgrade"`
	DLSSIndicator      bool   `json:"dlssIndicator"`
	UseVKReflex        bool   `json:"useVKReflex"`
	UseCanonicalHole   bool   `json:"useCanonicalHole"`
	CustomEnvVars      string `json:"customEnvVars"`
}

// DefaultProtonSettings returns the LLauncher-aligned Linux defaults. Wayland,
// SDL input, FSYNC and ESYNC are enabled; wrappers and optional performance
// knobs stay off until the user opts in.
func DefaultProtonSettings() ProtonSettings {
	return ProtonSettings{
		UseWayland:        true,
		UseSDLInput:       true,
		UseFSync:          true,
		UseESync:          true,
		GamescopeMode:     "fullscreen",
		GamescopeUpscaler: "auto",
	}
}

// ProtonCapabilities is the detected Linux host feature set used to disable
// unavailable controls in the Proton settings page.
type ProtonCapabilities struct {
	HasGamescope      bool
	HasGameMode       bool
	HasMangoHud       bool
	HasNTSync         bool
	HasNVIDIA         bool
	HybridGraphics    bool
	HasWaylandSession bool
}

// MaxProtonCandidates bounds the fixed candidate list stored in Model.
const MaxProtonCandidates = 8

// ProtonDetection carries host capabilities and discovered Proton entry points.
type ProtonDetection struct {
	Capabilities   ProtonCapabilities
	Candidates     [MaxProtonCandidates]string
	CandidateCount uint8
}

// WithCandidates fills a detection's bounded Proton candidate list.
func (d *ProtonDetection) SetCandidates(paths []string) {
	d.Candidates = [MaxProtonCandidates]string{}
	d.CandidateCount = 0
	for _, path := range paths {
		if path == "" || int(d.CandidateCount) >= MaxProtonCandidates {
			break
		}
		d.Candidates[d.CandidateCount] = path
		d.CandidateCount++
	}
}

// ProtonSettingsState is the pure UI state for the Linux Proton settings page.
type ProtonSettingsState struct {
	Settings       ProtonSettings
	Capabilities   ProtonCapabilities
	Candidates     [MaxProtonCandidates]string
	CandidateCount uint8
	Loaded         bool
	Saving         bool
	Saved          bool
	Error          string
	Request        uint64
	Detecting      bool
	DetectError    string
	DetectRequest  uint64
}

const (
	ProtonSettingsApply EventKind = 700 + iota
	ProtonSettingsSaved
	ProtonSettingsSaveFailed
	ProtonSettingsDetect
	ProtonSettingsDetected
	ProtonSettingsDetectFailed
)

const (
	EffectSaveProtonSettings   EffectKind = 245
	EffectDetectProtonSettings EffectKind = 246
)

func reduceProton(m Model, e Event) (Model, []Effect, bool) {
	st := &m.Proton
	switch e.Kind {
	case ProtonSettingsApply:
		if m.Page != LauncherSettings || m.Overlay != NoOverlay || m.SettingsSection != SettingsProton || st.Saving {
			break
		}
		st.Request++
		st.Saving, st.Saved, st.Error = true, false, ""
		return m, []Effect{{Kind: EffectSaveProtonSettings, Token: st.Request, ProtonSettings: e.ProtonSettings}}, true
	case ProtonSettingsSaved:
		if e.Token != st.Request || !st.Saving {
			break
		}
		st.Saving, st.Saved, st.Error = false, true, ""
		st.Settings = e.ProtonSettings
		return m, nil, true
	case ProtonSettingsSaveFailed:
		if e.Token != st.Request || !st.Saving {
			break
		}
		st.Saving, st.Saved, st.Error = false, false, e.Message
		return m, nil, true
	case ProtonSettingsDetect:
		if m.Page != LauncherSettings || m.Overlay != NoOverlay || m.SettingsSection != SettingsProton || st.Detecting {
			break
		}
		st.DetectRequest++
		st.Detecting, st.DetectError = true, ""
		return m, []Effect{{Kind: EffectDetectProtonSettings, Token: st.DetectRequest}}, true
	case ProtonSettingsDetected:
		if e.Token != st.DetectRequest || !st.Detecting {
			break
		}
		st.Detecting, st.DetectError = false, ""
		st.Capabilities = e.ProtonDetection.Capabilities
		st.Candidates = e.ProtonDetection.Candidates
		st.CandidateCount = e.ProtonDetection.CandidateCount
		return m, nil, true
	case ProtonSettingsDetectFailed:
		if e.Token != st.DetectRequest || !st.Detecting {
			break
		}
		st.Detecting, st.DetectError = false, e.Message
		return m, nil, true
	default:
		return m, nil, false
	}
	return m, nil, true
}

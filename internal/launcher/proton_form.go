// SPDX-License-Identifier: GPL-3.0-or-later

package launcher

import (
	"errors"
	"strconv"
	"strings"

	"github.com/nerv-base/Oddward/internal/launcher/state"
)

// ProtonForm holds unsaved Linux Proton settings edits. Model.Proton keeps the
// persisted values and save status.
type ProtonForm struct {
	ProtonPath, PrefixPath, WindowsRoot, HelperPath string
	UseGamescope                                    bool
	GamescopeMode, GamescopeUpscaler                string
	GamescopeRenderRes, GamescopeOutputRes          string
	GamescopeFPSLimit                               string
	GamescopeHDR                                    bool
	GamescopeExtraArgs                              string
	UseGameMode                                     bool
	GameModeCommand                                 string
	UseMangoHud                                     bool
	UseWayland                                      bool
	UseSDLInput                                     bool
	UseDXVKAsync                                    bool
	UseFSync                                        bool
	UseESync                                        bool
	UsePrimeOffload                                 bool
	DLSSUpgrade                                     bool
	DLSSIndicator                                   bool
	UseVKReflex                                     bool
	UseCanonicalHole                                bool
	CustomEnvVars                                   string
	Error                                           string
}

func protonFormFromSettings(s state.ProtonSettings) ProtonForm {
	return ProtonForm{
		ProtonPath: s.ProtonPath, PrefixPath: s.PrefixPath, WindowsRoot: s.WindowsRoot, HelperPath: s.HelperPath,
		UseGamescope: s.UseGamescope, GamescopeMode: s.GamescopeMode, GamescopeUpscaler: s.GamescopeUpscaler,
		GamescopeRenderRes: s.GamescopeRenderRes, GamescopeOutputRes: s.GamescopeOutputRes,
		GamescopeFPSLimit: strconv.Itoa(s.GamescopeFPSLimit), GamescopeHDR: s.GamescopeHDR,
		GamescopeExtraArgs: s.GamescopeExtraArgs, UseGameMode: s.UseGameMode, GameModeCommand: s.GameModeCommand,
		UseMangoHud: s.UseMangoHud, UseWayland: s.UseWayland, UseSDLInput: s.UseSDLInput,
		UseDXVKAsync: s.UseDXVKAsync, UseFSync: s.UseFSync, UseESync: s.UseESync,
		UsePrimeOffload: s.UsePrimeOffload, DLSSUpgrade: s.DLSSUpgrade, DLSSIndicator: s.DLSSIndicator,
		UseVKReflex: s.UseVKReflex, UseCanonicalHole: s.UseCanonicalHole, CustomEnvVars: s.CustomEnvVars,
	}
}

func (f ProtonForm) settings() (state.ProtonSettings, error) {
	fpsText := strings.TrimSpace(f.GamescopeFPSLimit)
	fps := 0
	if fpsText != "" {
		n, err := strconv.Atoi(fpsText)
		if err != nil || n < 0 || n > 1000 {
			return state.ProtonSettings{}, errors.New("Gamescope FPS 上限请填写 0 到 1000 的整数")
		}
		fps = n
	}
	return state.ProtonSettings{
		ProtonPath: strings.TrimSpace(f.ProtonPath), PrefixPath: strings.TrimSpace(f.PrefixPath),
		WindowsRoot: strings.TrimSpace(f.WindowsRoot), HelperPath: strings.TrimSpace(f.HelperPath),
		UseGamescope: f.UseGamescope, GamescopeMode: f.GamescopeMode, GamescopeUpscaler: f.GamescopeUpscaler,
		GamescopeRenderRes: strings.TrimSpace(f.GamescopeRenderRes), GamescopeOutputRes: strings.TrimSpace(f.GamescopeOutputRes),
		GamescopeFPSLimit: fps, GamescopeHDR: f.GamescopeHDR, GamescopeExtraArgs: strings.TrimSpace(f.GamescopeExtraArgs),
		UseGameMode: f.UseGameMode, GameModeCommand: strings.TrimSpace(f.GameModeCommand),
		UseMangoHud: f.UseMangoHud, UseWayland: f.UseWayland, UseSDLInput: f.UseSDLInput,
		UseDXVKAsync: f.UseDXVKAsync, UseFSync: f.UseFSync, UseESync: f.UseESync,
		UsePrimeOffload: f.UsePrimeOffload, DLSSUpgrade: f.DLSSUpgrade, DLSSIndicator: f.DLSSIndicator,
		UseVKReflex: f.UseVKReflex, UseCanonicalHole: f.UseCanonicalHole, CustomEnvVars: f.CustomEnvVars,
	}, nil
}

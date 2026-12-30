// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package launcher

import "github.com/nerv-base/Oddward/internal/launcher/state"

func (s *Shell) platformSettingsTabs() []settingsTab {
	return []settingsTab{{Localize("Proton"), "\uE7FC", state.SettingsProton}}
}

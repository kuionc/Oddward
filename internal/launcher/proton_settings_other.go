// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !linux

package launcher

import "github.com/nerv-base/Oddward/internal/launcher/state"

func (s *Shell) platformSettingsExtraSection(state.LauncherSettingsSection) bool { return false }

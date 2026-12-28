// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !linux

package launcher

func (s *Shell) platformSettingsTabs() []settingsTab { return nil }

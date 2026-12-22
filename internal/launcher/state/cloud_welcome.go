// SPDX-License-Identifier: GPL-3.0-or-later
package state

// WelcomePrompt 在版本切换时暂存选择，确认后将版本与统计开关一起落盘。
type WelcomePrompt struct {
	Returning               bool
	Version, Previous       string
	Checked, Saving, Failed bool
}

func (s *Station) BeginWelcome(version string) {
	if version != "" && version != s.WelcomeVersion && s.Welcome.Version == "" {
		s.Welcome = WelcomePrompt{Version: version, Previous: s.WelcomeVersion, Checked: true}
	}
}

func (s *Station) welcomeChoice(e Event) []Effect {
	w := &s.Welcome
	if w.Version == "" || w.Saving {
		return nil
	}
	if e.Kind == StationWelcomeCheck {
		w.Checked = e.Enabled
		return nil
	}
	if w.Failed && e.Kind == StationWelcomeDecline {
		// 写入失败时仍允许用户继续使用，下一次启动重新询问。
		s.Welcome = WelcomePrompt{}
		return nil
	}
	w.Saving = true
	w.Failed = false
	s.WelcomeVersion = w.Version
	s.Telemetry = e.Kind == StationWelcomeConfirm && w.Checked
	return []Effect{{Kind: PersistStation}}
}

func (s *Station) finishWelcome(failed bool) {
	if !s.Welcome.Saving {
		return
	}
	if failed {
		s.WelcomeVersion = s.Welcome.Previous
		s.Welcome.Saving = false
		s.Welcome.Failed = true
		return
	}
	s.Welcome = WelcomePrompt{}
}

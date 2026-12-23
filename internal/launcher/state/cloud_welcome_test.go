// SPDX-License-Identifier: GPL-3.0-or-later
package state

import "testing"

func TestCloudWelcome(t *testing.T) {
	for _, tc := range []struct {
		prior                    string
		enabled, accept, decline bool
	}{
		{"", false, true, false}, {"", false, false, false}, {"1.0.0", true, true, true}, {"1.0.0", false, true, false},
	} {
		m := Initial()
		s := &m.Station
		s.WelcomeVersion = tc.prior
		s.Telemetry = tc.enabled
		s.BeginWelcome("1.0.1")
		if !s.Welcome.Checked || s.Welcome.Version != "1.0.1" || s.Telemetry != tc.enabled {
			t.Fatal("首次打开或更新需要预选，不能改动原偏好")
		}
		var fx []Effect
		m, fx = Reduce(m, Event{Kind: StationWelcomeCheck, Enabled: tc.accept})
		if len(fx) != 0 || m.Station.Telemetry != tc.enabled {
			t.Fatal("勾选只影响草稿")
		}
		action := StationWelcomeConfirm
		if tc.decline {
			action = StationWelcomeDecline
		}
		m, fx = Reduce(m, Event{Kind: action})
		want := tc.accept && !tc.decline
		if len(fx) != 1 || fx[0].Kind != PersistStation || m.Station.Telemetry != want || m.Station.WelcomeVersion != "1.0.1" || !m.Station.Welcome.Saving {
			t.Fatal("选择与版本需要同时保存")
		}
		if _, dup := Reduce(m, Event{Kind: action}); len(dup) != 0 {
			t.Fatal("不能重复保存")
		}
		failed, _ := Reduce(m, Event{Kind: StationSaveError, Enabled: true})
		if failed.Station.Telemetry || !failed.Station.Welcome.Failed || failed.Station.WelcomeVersion != tc.prior {
			t.Fatal("保存失败后统计必须关闭且能重试")
		}
		m, _ = Reduce(m, Event{Kind: StationSaveError})
		m.Station.BeginWelcome("1.0.1")
		if m.Station.Welcome.Version != "" || m.Station.Telemetry != want {
			t.Fatal("同一版本不应再次询问")
		}
	}
}

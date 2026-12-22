// SPDX-License-Identifier: GPL-3.0-or-later
package launcher

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/nerv-base/Oddward/internal/launcher/state"
)

type cloudDraft struct {
	events                []string
	message, details, log string
	include               bool
}

func (d *cloudDraft) reset() {
	*d = cloudDraft{events: d.events, include: true}
}

func (d *cloudDraft) remember(download state.DownloadPhase, managed state.ManagedPhase) {
	entry := fmt.Sprintf("D%d.M%d", download, managed)
	if len(d.events) > 0 && d.events[len(d.events)-1] == entry {
		return
	}
	d.events = append(d.events, entry)
	if len(d.events) > 6 {
		d.events = d.events[1:]
	}
}

func (d *cloudDraft) snapshot(system, stack string, download state.DownloadPhase, managed state.ManagedPhase) {
	if system == "" {
		system = "win=0;arch=amd64"
	}
	d.remember(download, managed)
	d.details = system + ";events=" + strings.Join(d.events, ",")
	if stack != "" {
		d.details += ";stack=" + stack
	}
}

func (d *cloudDraft) payload() (string, string, string) {
	if d.include {
		return d.message, d.details, d.log
	}
	return d.message, "", ""
}

func (s *Shell) cloudEditor() func() bool {
	draft := &s.station.feedback
	locked := s.Model.Station.Sending || s.Model.Station.Failed
	message := ui.NewSignal(draft.message)
	include := ui.NewSignal(draft.include)
	invalid := func() bool {
		details := ""
		if include.Get() {
			details = draft.details
		}
		return s.Telemetry == nil || !s.Telemetry.ValidReport(message.Get(), details)
	}
	ui.Column().Style(style.Width(style.Fill), style.Gap(8)).Children(func() {
		ui.Text(Localize("问题描述")).Style(style.FontWeight(600))
		ui.TextInput(message).Placeholder(Localize("可选，最多 500 字，请勿填写个人信息")).Key("cloud-message").Label(Localize("问题描述")).Style(style.Width(style.Fill), style.Height(42), style.Padding(8, 12), style.Radius(10), style.Background(bezel), style.TextColor(paper), style.BorderWidth(1), style.BorderColor(hairline)).Disabled(locked).OnChange(func() {
			draft.message = message.Peek()
		})
		ui.Dynamic(func() {
			if invalid() {
				ui.Text(Localize("请缩短描述或移除敏感内容")).Style(style.TextColor(warning), style.FontSize(12))
			}
		})
		ui.Row().Style(style.Width(style.Fill), style.Align(style.Center)).Children(func() {
			caption := ui.Text(Localize("附带诊断和脱敏日志")).Style(style.Grow(1), style.FontWeight(600))
			s.formSwitch("cloud-diagnostics", caption, include, func() bool { return locked }, func(on bool) { draft.include = on })
		})
		ui.Text(Localize("系统与异常信息 · 近 10 分钟最多 500 行 · 日志保留 30 天")).Style(style.FontSize(12), style.Width(style.Fill), style.TextColor(muted))
		ui.Dynamic(func() {
			if include.Get() {
				ui.ScrollView().Key("report-preview").Label(Localize("附件预览")).Style(style.Height(94), style.Width(style.Fill), style.Background(bezel), style.Radius(8), style.Padding(8)).Scrollbars(true).Children(func() {
					ui.Text(draft.details+"\n"+draft.log).Style(style.FontSize(12), style.Width(style.Fill), style.TextColor(s.toneText()))
				})
			}
		})
	})
	return invalid
}

func (s *Shell) recordCloudEvents(prev *state.Model) {
	j := s.CloudLog
	if j == nil {
		return
	}
	m := &s.Model
	if prev.Download.Phase != m.Download.Phase || prev.Managed.Phase != m.Managed.Phase {
		j.Phase(uint8(m.Download.Phase), uint8(m.Managed.Phase))
	}
	j.Failure("download", prev.Download.Error, m.Download.Error)
	if m.Download.Note == "disk-full" {
		j.Failure("download", prev.Download.Note, m.Download.Note)
	}
	j.Failure("game", prev.Managed.Error, m.Managed.Error)
	j.Failure("gallery", prev.Gallery.Error, m.Gallery.Error)
	j.Failure("storage", prev.Storage.Error, m.Storage.Error)
	j.Failure("network", prev.Network.Error, m.Network.Error)
	j.Failure("voice", prev.VoicePack.Error, m.VoicePack.Error)
	j.Failure("update", prev.Update.Error, m.Update.Error)
	if m.Wish.Failure != prev.Wish.Failure && m.Wish.Failure != state.WishFailureNone {
		j.Failure("wish", "", "failed")
	}
	for i, v := range m.CheckIn.Failure {
		recordCheckIn(j, prev.CheckIn.Failure[i], v)
		recordCheckIn(j, prev.CheckIn.AutoFailure[i], m.CheckIn.AutoFailure[i])
	}
	recordCheckIn(j, prev.CheckIn.LoadFailure, m.CheckIn.LoadFailure)
	recordCheckIn(j, prev.CheckIn.StatusFailure, m.CheckIn.StatusFailure)
}

func recordCheckIn(j ReportJournal, old, next state.CheckInFailure) {
	if old == next || next == state.CheckInFailureNone {
		return
	}
	reason := "failed"
	switch next {
	case state.CheckInFailureAuth, state.CheckInFailureChallenge:
		reason = "authentication"
	case state.CheckInFailureOffline:
		reason = "network"
	}
	j.Failure("checkin", "", reason)
}

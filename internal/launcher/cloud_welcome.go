// SPDX-License-Identifier: GPL-3.0-or-later
package launcher

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/nerv-base/Oddward/internal/launcher/state"
)

// 在加载偏好、注入服务之后，首次调度统计之前调用。
func (s *Shell) PrepareWelcome(returning bool) {
	if s.Model.Station.SaveFailed {
		s.Model.Station.Telemetry = false
		return
	}
	if s.Telemetry == nil || !s.Telemetry.Available() || s.SaveStation == nil {
		return
	}
	s.Model.Station.BeginWelcome(s.TelemetryVersion)
	if s.Model.Station.Welcome.Version != "" {
		s.Model.Station.Welcome.Returning = returning || s.Model.Station.Welcome.Previous != ""
	}
}

func (s *Shell) welcomeMount() {
	sig := s.ensureSignals()
	ui.DynamicOn(func() state.WelcomePrompt {
		if sig.overlay.Get() != state.NoOverlay {
			return state.WelcomePrompt{}
		}
		_ = sig.overlayContent.Get()
		return s.Model.Station.Welcome
	}, func(w state.WelcomePrompt) {
		if w.Version == "" {
			return
		}
		decline := func() { s.Dispatch(state.Event{Kind: state.StationWelcomeDecline}) }
		title := Localize("欢迎使用 Oddward")
		if w.Returning {
			title = Localize("欢迎回来")
		}
		s.secondaryDialog(title, ui.RoleDialog, decline, func() {
			ui.Row().Style(style.Align(style.Center), style.Gap(10)).Children(func() {
				ui.Icon(brandSymbol()).Style(style.Width(28), style.Height(28), style.TextColor(s.toneText())).Label(Localize("Oddward 标志"))
				mono("Oddward  "+w.Version, 14).Style(style.TextColor(s.toneText()))
			})
			ui.Text(Localize("愿意分享匿名使用统计吗？")).Style(style.Width(style.Fill), style.FontSize(18), style.FontWeight(600))
			ui.Text(Localize("匿名统计能帮助我们了解 Oddward 的使用情况。")).Style(style.Width(style.Fill), style.FontSize(14), style.LineHeight(1.55), style.TextColor(paper))
			ui.Text(Localize("每天仅发送日期、版本和每月更换的随机安装标识。明细保留 35 天。可随时在「设置 → 关于」关闭。")).Style(style.Width(style.Fill), style.FontSize(13), style.LineHeight(1.5), style.TextColor(muted))
			if w.Failed {
				ui.Text(Localize("保存失败，统计已关闭。请重试或暂不开启。")).Style(style.Width(style.Fill), style.TextColor(warning))
			}
			if w.Saving {
				ui.Text(Localize("正在保存选择…")).Style(style.TextColor(muted))
				return
			}
			s.updateQuietCheckbox("welcome-consent", Localize("我同意参与匿名使用统计"), w.Checked, state.StationWelcomeCheck)
			ui.Row().Style(style.Width(style.Fill), style.Justify(style.End), style.Align(style.Center), style.Gap(12)).Children(func() {
				if w.Checked || w.Failed {
					s.quietButton("welcome-decline", Localize("暂不开启"), false).Style(style.Background(bezel)).OnClick(decline)
				}
				label := Localize("同意并继续")
				if !w.Checked {
					label = Localize("保持关闭并继续")
				}
				s.accentButton("welcome-confirm", label).OnClick(func() { s.Dispatch(state.Event{Kind: state.StationWelcomeConfirm}) })
			})
		})
	})
}

// SPDX-License-Identifier: GPL-3.0-or-later

package launcher

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/nerv-base/Oddward/internal/launcher/state"
)

// 只列出登录窗口已保存的账号。
func (s *Shell) homeAccountRow(current state.SavedAccount) ui.Element {
	toneText := s.toneText()
	name, label, hint := current.Label, Localize("当前账号 ")+current.Label, Localize("切换下次使用的账号")
	if s.Model.HomeAccounts.Count == 0 {
		name = Localize("游戏账号")
		label, hint = name, Localize("添加账号请在登录窗口中完成")
	}
	b := ui.ButtonBase().Style(s.buttonMotion()).Key("home-account-row").Label(label).Tooltip(hint).Style(
		style.Height(homeStaminaPillHeight), style.Padding(0, 8), style.Radius(6),
		style.Align(style.Center), style.TextColor(paper), style.Gap(7),
		style.Hover(style.Background(hairline)),
		style.FocusVisible(style.BorderWidth(1), style.BorderColor(toneText)),
	)
	if !s.radioHome() {
		b.Style(style.Background(albumBase))
	}
	b.Children(func() {
		ui.Box().Style(style.TextColor(toneText)).Children(func() { glyph("\uE77B", 17) })
		ui.Text(name).Style(style.MaxWidth(112), style.FontSize(13), style.FontWeight(600), style.SingleLine(true))
		glyph("\uE70D", 13)
	}).OnClick(func() { s.Dispatch(state.Event{Kind: state.HomeAccountsToggle}) })
	return b
}

// 账号菜单展示已保存的账号。
func (s *Shell) homeAccountsPopup() ui.Element {
	m := s.Model
	toneText := s.toneText()
	rows := int(m.HomeAccounts.Count)
	visible := rows
	if visible > 6 {
		visible = 6
	}
	box := ui.Column().Key("home-account-popup").Style(style.Width(homeDockWidth), style.Padding(10), style.Gap(4), style.Radius(homeDockPopupRadius), style.Shadow(style.BoxShadow{X: 0, Y: 18, Blur: 42, Spread: -2, Color: style.RGBA(0, 0, 0, .40)})).Style(style.Background(albumBase)).
		Role(ui.RoleGroup).Label(Localize("已保存的账号"))
	box.Children(func() {
		title := Localize("下次使用的账号")
		if rows == 0 {
			title = Localize("还没有已保存的游戏账号")
		}
		ui.Text(title).Style(style.FontSize(11), style.FontWeight(600), style.TextColor(muted), style.Padding(2, 8), style.SingleLine(true))
		ui.ScrollView().Key("home-account-list").Style(style.Height(float32(visible*34)), style.Width(homeDockWidth-20)).
			Scrollbars(rows > 6).Children(func() {
			for i := 0; i < rows; i++ {
				index, account := i, m.HomeAccounts.Accounts[i]
				selected := account.ID == m.HomeAccounts.Current
				rowKey := "home-account-" + account.ID
				bg := style.Transparent
				if selected {
					bg = style.RGBA(255, 255, 255, .10)
				}
				hoverAttr := style.Background(style.RGBA(255, 255, 255, .15))
				row := ui.ButtonBase().Style(s.buttonMotion()).Key(rowKey).Label(account.Label).Style(
					style.Width(style.Fill), style.Height(32), style.Padding(0, 8), style.Radius(10),
					style.Align(style.Center), style.TextColor(paper), style.Background(bg),
					style.Hover(hoverAttr), style.FocusVisible(hoverAttr),
				)
				row.Children(func() {
					ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).PassThrough(true).Children(func() {
						ui.Text(account.Label).Style(style.FontSize(13), style.FontWeight(500), style.SingleLine(true), style.Grow(1), style.TextAlign(style.Start))
						if selected {
							ui.Box().Style(style.TextColor(toneText)).Children(func() { glyph("\uE73E", 13) })
						}
					})
				}).OnClick(func() {
					s.Dispatch(state.Event{Kind: state.HomeAccountUse, Index: uint8(index)})
				})
			}
		})
		if m.HomeAccounts.Error != "" {
			ui.Text(Localize(m.HomeAccounts.Error)).Style(style.FontSize(11), style.TextColor(warning), style.Padding(2, 8))
		}
		ui.Box().Style(style.Width(style.Fill), style.Height(1), style.Background(style.RGBA(255, 255, 255, .08)), style.Margin(2, 4, 2, 4))
		ui.Text(Localize("添加账号请在登录窗口中完成")).Style(style.FontSize(11), style.TextColor(muted), style.Padding(2, 8), style.SingleLine(true))
	})
	return box
}

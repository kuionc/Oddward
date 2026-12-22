// SPDX-License-Identifier: GPL-3.0-or-later

package launcher

import (
	"fmt"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/nerv-base/Oddward/internal/launcher/state"
)

func (s *Shell) installPathDialog() {
	c := ui.Current()
	title := Localize("选择安装路径")
	p := state.PresentDownload(s.Model)
	root := s.Model.Managed.Root
	path := root
	chooseLabel := Localize("更改目录")
	if path == "" {
		path, chooseLabel = Localize("尚未选择目录"), Localize("选择目录")
	}
	height := installDialogEmpty
	if p.AwaitingConfirmation || root != "" && p.Error != "" {
		height = installDialogHeight
	}
	prefs := c.Preferences()
	opaque := prefs.HighContrast || prefs.ReduceTransparency
	ui.Overlay(func() {
		backAttrs := []style.Attr{
			style.Position(style.Absolute), style.Left(0), style.Top(0), style.Right(0), style.Bottom(0),
			style.Background(style.RGBA(5, 7, 12, .48)),
		}
		backAttrs = append(backAttrs, s.overlayBackdropMotionAttrs(opaque)...)
		ui.Box().Key("install-backdrop").Style(backAttrs...)

		wrapAttrs := []style.Attr{
			style.Position(style.Absolute), style.Left(0), style.Top(0), style.Right(0), style.Bottom(0),
			style.Justify(style.Center), style.Align(style.Center),
		}
		wrapAttrs = append(wrapAttrs, s.overlayPanelMotionAttrs(style.Scale(dialogScale), style.Scale(dialogExitScale))...)
		ui.Row().Key("install-dialog-wrap").Style(wrapAttrs...).PassThrough(true).Modal().Children(func() {
			ui.Column().Key("install-dialog").Role(ui.RoleDialog).Label(title).
				Style(
					style.Width(func() style.Length { return style.Px(min(installDialogWidth, c.Size().Get().Width-2*sheetInset)) }),
					style.Height(func() style.Length { return style.Px(min(height, c.Size().Get().Height-2*sheetInset)) }),
					style.Padding(installDialogInset), style.Gap(installDialogGap), style.Radius(sheetRadius), style.Overflow(style.Clip),
					style.Shadow(style.BoxShadow{X: 0, Y: 24, Blur: 60, Spread: 0, Color: style.RGBA(0, 0, 0, .50)}),
				).Style(style.Background(albumBase)).
				Children(func() {
					ui.Row().Style(style.Height(installCloseSize), style.Width(style.Fill), style.Align(style.Center)).Children(func() {
						ui.Text(title).Style(style.FontSize(installDialogTitleSize), style.FontWeight(700), style.Grow(1))
						s.iconButton("install-close", Localize("关闭安装路径"), "\uE8BB", installCloseSize, func() { s.Dispatch(state.Event{Kind: state.Dismiss}) })
					})
					ui.Row().Key("install-edition").Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(downloadGap)).Children(func() {
						ui.Text(Localize("画质包")).Style(style.FontSize(downloadBodySize), style.Grow(1))
						for _, branch := range []string{state.GameEditionFHD, state.GameEditionHD} {
							label := Localize(state.GameEditionTitle(branch))
							b := s.quietButton("install-"+branch, label, !state.CanSelectGameEdition(s.Model)).Style(style.Width(editionButtonWidth), style.Height(downloadButtonHeight), style.Radius(editionButtonRadius))
							if branch == p.InstallBranch {
								b.Label(label+Localize("，已选择")).Style(style.Background(s.tone()), style.TextColor(s.onTone()), style.BorderColor(s.tone()))
							}
							b.OnClick(func() { s.Dispatch(state.Event{Kind: state.DownloadBranchSelect, Branch: branch}) })
						}
					})
					ui.Column().Style(style.Gap(6), style.Width(style.Fill)).Children(func() {
						ui.Text(Localize("安装目录")).Style(style.FontSize(downloadCaptionSize), style.TextColor(muted))
						ui.Row().Style(style.Gap(8), style.Width(style.Fill), style.Align(style.Center)).Children(func() {
							ui.Row().Style(style.Grow(1), style.MinWidth(0), style.Height(installPathHeight), style.Padding(0, 12), style.Radius(12), style.Background(style.RGBA(255, 255, 255, .05)), style.BorderWidth(1), style.BorderColor(style.RGBA(255, 255, 255, .12)), style.Align(style.Center), style.Overflow(style.Clip)).Tooltip(root).Children(func() {
								ui.Text(path).Style(style.SingleLine(true), style.TextColor(paper), style.FontSize(downloadBodySize))
							})
							s.quietButton("install-choose", chooseLabel, !state.CanSelectInstallPath(s.Model)).Style(style.Height(installPathHeight), style.Radius(12), style.NoShrink(true)).OnClick(func() {
								s.Dispatch(state.Event{Kind: state.InstallLocateRequest, Enabled: true})
							})
						})
					})
					if p.AwaitingConfirmation {
						ui.Row().Style(style.Width(style.Fill), style.Gap(10)).Children(func() {
							installMetric(Localize("下载量"), p.Total)
							installMetric(p.BudgetVolume+Localize("可用空间"), p.Free)
							installMetric(p.BudgetVolume+Localize("所需空间"), p.Needed)
						})
						ui.Text(Localize("下载时会一并安装运行组件（约 30 MB），不需要官方启动器。")).Style(style.FontSize(downloadCaptionSize), style.TextColor(muted), style.Width(style.Fill))
					}
					note := p.Error
					if note == "" {
						switch {
						case p.SpaceShort:
							note = p.Note
						case p.StorageNote != "":
							note = p.StorageNote
						case root == "":
							note = Localize("请选择空目录。确认前会检查下载量和磁盘空间。")
						case !p.AwaitingConfirmation:
							note = p.Note
							if note == "" {
								note = Localize("正在检查下载量和磁盘空间…")
							}
						case !p.CanConfirm && state.DownloadNetworkBlocked(s.Model) != "":
							note = state.DownloadNoteText(state.DownloadNetworkBlocked(s.Model))
						}
					}
					if note != "" {
						color := muted
						if p.Error != "" || p.SpaceShort {
							color = s.toneText()
						}
						ui.Text(localizedFeedback(note)).Style(style.FontSize(downloadCaptionSize), style.TextColor(color), style.Width(style.Fill))
					}
					ui.Box().Style(style.Grow(1))
					ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {
						if p.CanSelectCache {
							s.quietButton("install-cache", Localize("选择下载暂存目录"), false).Style(style.Radius(19)).OnClick(func() {
								s.Dispatch(state.Event{Kind: state.DownloadCacheSelect})
							})
						}
						ui.Box().Style(style.Grow(1))
						if root != "" && state.CanSelectInstallPath(s.Model) && (p.SpaceShort || !p.AwaitingConfirmation) {
							s.quietButton("install-retry", Localize("重新规划"), state.DownloadNetworkBlocked(s.Model) != "").Style(style.Radius(19)).OnClick(func() {
								s.Dispatch(state.Event{Kind: state.DownloadRequest, Enabled: true})
							})
						}
						if p.CanConfirm {
							s.accentButton("install-start", Localize("开始下载")).OnClick(func() { s.Dispatch(state.Event{Kind: state.DownloadConfirm}) })
						} else {
							s.quietButton("install-start", Localize("开始下载"), true).Style(style.Radius(19))
						}
					})
				})
		})
	})
}

func installMetric(label string, bytes int64) {
	ui.Column().Style(style.Grow(1), style.Basis(0), style.Padding(10, 12), style.Radius(12), style.Background(style.RGBA(255, 255, 255, .05)), style.BorderWidth(1), style.BorderColor(style.RGBA(255, 255, 255, .09)), style.Gap(4)).Children(func() {
		ui.Text(label).Style(style.FontSize(11), style.TextColor(muted), style.SingleLine(true))
		mono(installSize(bytes), 18).Style(style.FontWeight(700), style.TextColor(paper))
	})
}

func installSize(bytes int64) string {
	switch {
	case bytes >= 1<<30:
		return fmt.Sprintf("%.1f GiB", float64(bytes)/(1<<30))
	case bytes >= 1<<20:
		return fmt.Sprintf("%.1f MiB", float64(bytes)/(1<<20))
	default:
		return fmt.Sprintf("%d B", bytes)
	}
}

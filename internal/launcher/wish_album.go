// SPDX-License-Identifier: GPL-3.0-or-later

package launcher

import (
	"fmt"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/nerv-base/Oddward/internal/gacha"
	"github.com/nerv-base/Oddward/internal/gamemedia"
	"github.com/nerv-base/Oddward/internal/launcher/state"
)

func (s *Shell) wishAlbum(data wishPageData, top, height float32) {
	pools := [...]gacha.Pool{gacha.Limited, gacha.Permanent, gacha.Weapon}
	selected := s.Model.Wish.AlbumPool
	pool := pools[selected]
	rows := s.ensureWishPoolRows(data)[selected]
	stat := data.Stats.Pools[pool]
	tone := s.toneText()
	current := min(s.Model.Wish.AlbumRow, len(rows)-1)
	selectRow := func(i int) {
		s.Dispatch(state.Event{Kind: state.WishSelectRecord, StationIndex: i, WishCount: len(rows)})
	}
	ui.ScrollView().Style(style.Position(style.Absolute), style.Top(top), style.Left(stationLeft), style.Right(stationInset), style.Bottom(wishBottomInset)).Scrollbars(true).Children(func() {
		ui.Column().Style(style.Width(style.Fill), style.Gap(16)).Children(func() {
			hairlineRule()
			ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(stationPoolTabGap)).Children(func() {
				for i, p := range pools {
					label := wishPoolName(p)
					b := ui.ButtonBase().Style(s.colorTransition()).Key("album-"+string(p)).Label(label).Style(
						style.Height(stationPoolTabHeight), style.MinWidth(stationPoolTabWidth), style.Radius(stationPoolTabHeight/2),
						style.Padding(0, 18), style.Gap(10), style.NoShrink(true),
						style.Align(style.Center), style.Justify(style.Center), style.TextColor(muted),
						style.FocusVisible(style.BorderWidth(2), style.BorderColor(tone)),
						style.Hover(style.Background(albumBase)),
					)
					if selected == i {
						b.Current(ui.CurrentPage).Style(style.TextColor(tone))
					}
					b.Children(func() {
						if selected == i {
							canvas("pool-selection").PassThrough(true).Style(style.Radius(stationPoolTabHeight/2), style.Background(tone.Mix(bezel, .86)), s.indicatorMotion(poolIndicator))
						}
						ui.Text(label).Style(style.FontSize(16), style.FontWeight(650), style.SingleLine(true))
						mono(fmt.Sprint(data.Stats.Pools[p].SCount), 15).Style(style.FontWeight(600), style.TextColor(muted))
					})
					b.OnClick(func() { s.Dispatch(state.Event{Kind: state.WishSelectPool, StationIndex: i}) })
				}
				ui.Box().Style(style.Grow(1))
				if stat.Anomalous > 0 {
					ui.Textf(Localize("%d 条异常抽数未计入平均"), stat.Anomalous).Style(style.TextColor(s.wishWarningColor()), style.FontSize(12))
				}
			})
			if current < 0 {
				ui.Text(Localize("尚无 S 级出货记录")).Style(style.TextColor(muted))
			} else {
				pr := rows[current]
				rec := data.Archive.Records[pr.index]
				body := max(float32(370), height-133)
				ui.Row().Style(style.Width(style.Fill), style.Height(body), style.Gap(38), style.Align(style.Stretch)).Children(func() {
					ui.Column().Style(style.Grow(638), style.Basis(0), style.MinWidth(0), style.Gap(18)).Children(func() {
						ui.Box().Style(style.Width(style.Fill), style.Height(body*.41), style.Radius(16), style.Overflow(style.Clip)).Children(func() {
							stationSleeve(tone, tone.Mix(bezel, .8), albumBlue)
							var art *ui.Bitmap
							if data.Image != nil {
								if !pr.isArc && gacha.Kind(pr.itemID) == gacha.Character {
									art = data.Image(gamemedia.DetailKey(pr.itemID))
								}
								if art == nil {
									art = data.Image(pr.itemID)
								}
							}
							if art != nil {
								ui.Image(art).Fit(ui.Contain).Style(style.Position(style.Absolute), style.Right(0), style.Width(style.Percent(54)), style.Height(style.Fill))
							} else {
								ui.Text(pr.initial).Style(style.Position(style.Absolute), style.Right(70), style.Top(18), style.FontSize(78), style.TextColor(paper.Alpha(.45)))
							}
							ui.Column().Style(style.Width(style.Percent(51)), style.Height(style.Fill), style.Padding(18, 22), style.Gap(8)).Children(func() {
								mono(gacha.FormatTime(rec.At, data.Location), 13)
								ui.Box().Style(style.Grow(1))
								name := pr.name
								if !pr.known {
									name += Localize(" · 未收录")
								}
								ui.Text(name).Style(style.FontSize(31), style.FontWeight(800), style.Skew(-9, 0), style.SingleLine(true)).Tooltip(name)
								ui.Row().Style(style.Align(style.Center), style.Gap(12)).Children(func() {
									mono(pr.pityText, 36).Style(style.LetterSpacing(-.5), style.FontWeight(800), style.TextColor(tone))
									if pr.featured {
										ui.Text(Localize("当期限定")).Style(style.TextColor(warning))
									}
									if pr.band == gacha.Abnormal {
										ui.Text(Localize("异常抽数")).Style(style.TextColor(warning))
									}
								})
							})
						})
						ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(14)).Children(func() {
							ui.Text(Localize("每次出 S 的抽数")).Style(style.FontWeight(700), style.FontSize(17), style.Grow(1))
							ui.Text(Localize("平均  ") + wishPoolStatValue(stat, fmt.Sprintf("%.1f", stat.AveragePity))).Style(style.TextColor(warning))
							ui.Text(Localize("最欧 / 最非  ")+wishPoolSpread(stat)).Style(style.TextColor(muted), style.FontSize(13))
						})
						s.albumTrend(data, rows, current, selectRow)
					})
					ui.Column().Style(style.Grow(362), style.Basis(0), style.MinWidth(0), style.Gap(7)).Children(func() {
						start := current / 5 * 5
						end := min(start+5, len(rows))
						ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(6)).Children(func() {
							ui.Text(Localize("出 S 记录")).Style(style.Grow(1), style.FontWeight(700), style.FontSize(18))
							mono(fmt.Sprintf("%d – %d / %d", start+1, end, len(rows)), 13).Style(style.TextColor(muted))
							s.iconButton("prev-draw", Localize("上一页记录"), "\uE72B", 32, func() { selectRow(start - 5) }).Disabled(start == 0)
							s.iconButton("next-draw", Localize("下一页记录"), "\uE76C", 32, func() { selectRow(end) }).Disabled(end >= len(rows))
						})
						for i := start; i < end; i++ {
							row := rows[i]
							color, fill := paper, style.Transparent
							if current == i {
								color, fill = tone, tone.Mix(bezel, .87)
							}
							b := ui.ButtonBase().Style(s.colorTransition()).Key(row.btnKey).Label(row.label).Tooltip(row.label).Style(style.Width(style.Fill), style.Height((body-76)/5), style.Align(style.Center), style.Padding(0, 14), style.Gap(12), style.Radius(12), style.Background(fill), style.TextColor(color), style.Hover(style.Background(hairline)), style.FocusVisible(style.BorderWidth(1), style.BorderColor(tone)))
							b.OnClick(func() { selectRow(i) }).Children(func() {
								var img *ui.Bitmap
								if data.Image != nil {
									img = data.Image(row.itemID)
								}
								if img != nil {
									ui.Image(img).Fit(ui.Contain).Style(style.Width(44), style.Height(44), style.Radius(22))
								} else {
									ui.Text(row.initial).Style(style.Width(40), style.TextAlign(style.Center), style.FontSize(20), style.TextColor(muted))
								}
								ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(3)).Children(func() {
									name := row.name
									if !row.known {
										name += Localize(" · 未收录")
									}
									ui.Text(name).Style(style.SingleLine(true), style.FontWeight(650)).Tooltip(name)
									mono(gacha.FormatTime(data.Archive.Records[row.index].At, data.Location), 11).Style(style.TextColor(muted))
								})
								if row.band == gacha.Abnormal || row.band == gacha.Boosted {
									color = s.wishWarningColor()
								}
								mono(row.pityText, 16).Style(style.TextColor(color), style.FontWeight(700))
							})
						}
					})
				})
			}
			ui.Row().Style(style.Width(style.Fill), style.Gap(12), style.Align(style.Center)).Children(func() {
				ui.Box().Style(style.Grow(1), style.MinWidth(0)).Children(func() { s.wishStatus(data) })
				wishTotals(data, tone)
			})
			now := data.Now
			if now.IsZero() {
				now = s.now
			}
			if !now.IsZero() && !stat.Earliest.IsZero() && stat.Earliest.Before(now.AddDate(0, -6, 0)) {
				ui.Text(Localize("更早的记录来自本地档案")).Style(style.TextColor(muted), style.FontSize(12))
			}
			if data.Stats.Tajiduo != nil {
				for _, meta := range data.Stats.Tajiduo.Pools {
					if meta.Pool == pool {
						s.wishSnapshot(meta, data.Stats.Tajiduo.LuckTitle)
					}
				}
			}
		})
	})
}

func (s *Shell) albumTrend(data wishPageData, rows []wishPreparedRow, active int, selectRow func(int)) {
	tone := s.toneText()
	start := active / 10 * 10
	end := min(len(rows), start+10)
	count := end - start
	peak := 1
	for _, row := range rows[start:end] {
		peak = max(peak, data.Archive.Records[row.index].Pity)
	}
	ratio := func(i int) float32 { return float32(max(0, data.Archive.Records[rows[i].index].Pity)) / float32(peak) }
	ui.Row().Role(ui.RoleGroup).Label(Localize("S 级出货趋势")).Style(style.Width(style.Fill), style.Grow(1), style.MinHeight(100)).Draw(func(p *ui.Painter, r ui.Rect) {
		bottom := r.Y + r.H - 26
		height := r.H - 54
		for j := 0; j <= 3; j++ {
			y := bottom - height*float32(j)/3
			// 分段绘制长网格线，保留分数坐标的抗锯齿。
			mid := r.X + r.W/2
			strokeSegment(p, r.X, y, mid, y, 1, hairline)
			strokeSegment(p, mid, y, r.X+r.W, y, 1, hairline)
		}
		var x0, y0 float32
		for i := end - 1; i >= start; i-- {
			x := r.X + (float32(end-1-i)+.5)*r.W/float32(count)
			y := bottom - height*ratio(i)
			if i < end-1 {
				var region ui.Path
				region.MoveTo(x0, bottom).LineTo(x0, y0).LineTo(x, y).LineTo(x, bottom).Close()
				p.FillPath(&region, tone.Alpha(.08))
				strokeSegment(p, x0, y0, x, y, 2, tone)
			}
			if i == active {
				cityRing(p, x, y, 10, 2, tone)
				strokeSegment(p, x, y+10, x, bottom, 1, tone.Alpha(.4))
			}
			cityCircle(p, x, y, 4, tone)
			x0, y0 = x, y
		}
	}).Children(func() {
		for i := end - 1; i >= start; i-- {
			row := rows[i]
			rec := data.Archive.Records[row.index]
			ui.ButtonBase().Label(Localize("趋势 ")+row.label).Tooltip(row.label).Style(style.Grow(1), style.Basis(0), style.Height(style.Fill), style.Hover(style.Background(hairline)), style.FocusVisible(style.Background(hairline))).OnClick(func() { selectRow(i) }).Children(func() {
				ui.Box().Style(style.Position(style.Absolute), style.Left(0), style.Right(0), style.Top(28), style.Bottom(26)).PassThrough(true).Children(func() {
					mono(fmt.Sprint(rec.Pity), 12).Style(style.Position(style.Absolute), style.Left(0), style.Right(0), style.TextAlign(style.Center), style.Bottom(style.Percent(100*ratio(i))), style.Y(-10))
				})
				mono(gacha.FormatTime(rec.At, data.Location)[5:10], 11).Style(style.Position(style.Absolute), style.Left(0), style.Right(0), style.TextAlign(style.Center), style.Bottom(0), style.TextColor(muted))
			})
		}
	})
}

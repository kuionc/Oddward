// SPDX-License-Identifier: GPL-3.0-or-later

package launcher

import (
	"fmt"
	"math"
	"slices"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/nerv-base/Oddward/internal/gamemedia"
	"github.com/nerv-base/Oddward/internal/launcher/state"
	"github.com/nerv-base/Oddward/internal/uitext"
)

func cityCircle(p *ui.Painter, x, y, r float32, c style.Color) {
	p.Fill(ui.Rect{X: x - r, Y: y - r, W: r * 2, H: r * 2}, c, r)
}

func cityRing(p *ui.Painter, x, y, r, width float32, c style.Color) {
	p.Border(ui.Rect{X: x - r, Y: y - r, W: r * 2, H: r * 2}, c, width, r)
}

// MyGo 的 Line 只用于水平或垂直线，斜线用路径描边。
func strokeSegment(p *ui.Painter, x1, y1, x2, y2, width float32, color style.Color) {
	var line ui.Path
	line.MoveTo(x1, y1).LineTo(x2, y2)
	p.StrokePath(&line, width, color)
}

func cityPoint(x, y, dist float32, angle float64) (float32, float32) {
	return x + dist*float32(math.Cos(angle)), y + dist*float32(math.Sin(angle))
}

func cityDisc(x, y, size float32, accent style.Color) ui.Element {
	return turningDisc(x, y, size, accent, coverTurn{})
}

func turningDisc(x, y, size float32, accent style.Color, turn coverTurn) ui.Element {
	vinyl := style.Hex("#0A1013")
	return ui.Box().Style(style.Position(style.Absolute), style.Left(x), style.Top(y), style.Width(size), style.Height(size)).PassThrough(true).Draw(func(p *ui.Painter, r ui.Rect) {
		rad := r.W / 2
		cx, cy := r.X+rad, r.Y+rad
		cityCircle(p, cx, cy, rad, vinyl)
		for i := 0; i < 42; i++ {
			level := float32(.055)
			if i%7 == 0 {
				level = .16
			}
			cityRing(p, cx, cy, rad*(.98-.016*float32(i)), .9, accent.Alpha(level))
		}
		// 黑胶上的两束反光，保持刻纹可见。
		rotation := ui.Rotation(float32(turn.rotation(p)*180/math.Pi)).Around(cx, cy)
		// 反光的每一束都是同一片扇形。共用窄遮罩，旋转到各自的角度。
		var ray ui.Path
		x1, y1 := cityPoint(cx, cy, rad*.994, -.0175)
		x2, y2 := cityPoint(cx, cy, rad*.994, .0175)
		ray.MoveTo(cx, cy).LineTo(x1, y1).LineTo(x2, y2).Close()
		p.Transform(rotation, func() {
			for _, angle := range []float64{-.83, 2.31} {
				for j := -12; j <= 12; j++ {
					a := angle + (float64(j)+.5)*.035
					p.Transform(ui.Rotation(float32(a*180/math.Pi)).Around(cx, cy), func() {
						p.FillPath(&ray, accent.Alpha(.16*float32(1-math.Abs(float64(j))/13)))
					})
				}
			}
		})
		cityRing(p, cx, cy, rad, 1.3, accent.Alpha(.45))
		cityRing(p, cx, cy, rad*.94, 1, accent.Alpha(.27))
		cityCircle(p, cx, cy, rad*.35, accent)
		cityRing(p, cx, cy, rad*.31, 1, vinyl.Alpha(.5))
		cityCircle(p, cx, cy, rad*.06, vinyl)
	})
}

func (s *Shell) characterRecord(list []state.CheckInCharacter, lookup func(string) *ui.Bitmap) {
	r := s.Model.Station.Record
	ch := list[r.Character]
	ch.Name = uitext.GameName(ch.ID, ch.Name)
	ch.Fork.Name = uitext.GameName(ch.Fork.ID, ch.Fork.Name)
	tone := s.toneText()
	ids := r.Order(list)
	for key, dir := range map[ui.Key]int{ui.KeyLeft: -1, ui.KeyRight: 1} {
		ui.Shortcut(0, key, func() { s.Dispatch(state.Event{Kind: state.StationStep, StationIndex: dir}) })
	}

	sz := ui.Current().Size().Get()
	left := (sz.Width - railWidth - 92) * .49
	diameter := min(albumDiscSize, (sz.Width-railWidth-92-left)*.53)
	ui.Row().Key("record").Style(style.Position(style.Absolute), style.Left(0), style.Right(0), style.Top(0), style.Bottom(0), style.Background(bezel), style.Padding(24, 36, 32, railWidth+28), style.Align(style.Stretch), style.Gap(28)).Children(func() {
		ui.ScrollView().Style(style.Width(left), style.Height(style.Fill), style.Background(albumBase), style.Radius(20), style.Overflow(style.Clip)).Scrollbars(true).Children(func() {
			ui.Column().Style(style.Width(style.Fill)).Children(func() {
				ui.Box().Label(Localize("角色档案封面")).Style(style.Width(style.Fill), style.Height((sz.Height-56)*.52), style.Overflow(style.Clip)).Children(func() {
					var art *ui.Bitmap
					if lookup != nil {
						art = lookup(gamemedia.DetailKey(ch.ID))
						if art == nil {
							art = lookup(ch.ID)
						}
					}
					albumPortrait(art, ch.Name, tone)
					s.quietButton("back-record", Localize("返回角色列表"), false).Style(style.Position(style.Absolute), style.Top(16), style.Left(16), style.Background(bezel.Alpha(.85))).OnClick(func() { s.Dispatch(state.Event{Kind: state.Dismiss}) })
					mono(fmt.Sprintf("%02d  /  %02d", slices.Index(ids, r.Character)+1, len(ids)), 13).Style(style.Position(style.Absolute), style.Top(16), style.Right(16), style.Background(bezel), style.Radius(18), style.Padding(8, 20))
					for _, b := range []struct {
						label, icon string
						dir         int
					}{{Localize("上一位"), "\uE72B", -1}, {Localize("下一位"), "\uE76C", 1}} {
						edge := style.Left(14)
						if b.dir > 0 {
							edge = style.Right(14)
						}
						s.iconButton(b.label, b.label, b.icon, 38, func() { s.Dispatch(state.Event{Kind: state.StationStep, StationIndex: b.dir}) }).Style(style.Position(style.Absolute), edge, style.Top((sz.Height-56)*.25-19), style.Background(bezel.Alpha(.8)), style.TextColor(paper)).Disabled(len(ids) < 2)
					}
					ui.Row().Style(style.Position(style.Absolute), style.Bottom(14), style.Left(24), style.Right(22), style.Align(style.Center), style.Gap(12)).Children(func() {
						ui.Text(ch.Name).Style(style.FontSize(min(46, left*.084)), style.FontWeight(800), style.Skew(-10, 0), style.SingleLine(true), style.MinWidth(0), style.Shrink(1)).Tooltip(ch.Name)
						ui.Column().Children(func() {
							mono(fmt.Sprintf("Lv.%d", ch.Level), 17)
							ui.Text(gameDataQualityLabel(ch.Quality)+"  "+gameDataElementLabel(ch.ElementType)).Style(style.FontSize(12), style.TextColor(tone))
						})
						ui.Box().Style(style.Grow(1))
						ui.Text(fmt.Sprintf(Localize("觉醒 %d    好感 %d"), ch.Awaken, ch.Likeability)).Style(style.FontSize(13))
					})
				})
				ui.Column().Style(style.Width(style.Fill), style.Padding(24, 24), style.Gap(18)).Children(func() {
					ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(12)).Children(func() {
						if lookup != nil && ch.Fork.ID != "" {
							if img := lookup(ch.Fork.ID); img != nil {
								ui.Image(img).Fit(ui.Contain).Label(ch.Fork.Name).Style(style.Width(48), style.Height(48))
							}
						}
						if ch.Fork.Name != "" {
							ui.Text(Localize("弧盘")).Style(style.TextColor(muted))
							ui.Text(ch.Fork.Name).Style(style.FontSize(17), style.FontWeight(700), style.Grow(1), style.MinWidth(0), style.SingleLine(true)).Tooltip(ch.Fork.Name)
							mono(fmt.Sprintf("Lv.%d", ch.Fork.Level), 14)
							ui.Text(fmt.Sprintf(Localize("精炼 %d 阶"), ch.Fork.MixLevel)).Style(style.TextColor(muted))
						} else {
							ui.Text(Localize("暂无弧盘数据")).Style(style.TextColor(muted))
						}
					})
					hairlineRule()
					ui.Row().Label(Localize("战斗属性")).Style(style.Width(style.Fill), style.Gap(26)).Children(func() {
						if len(ch.Properties) == 0 {
							ui.Text(Localize("暂无属性数据")).Style(style.TextColor(muted))
						}
						half := (len(ch.Properties) + 1) / 2
						for _, group := range [][]state.CheckInCharacterProperty{ch.Properties[:half], ch.Properties[half:]} {
							ui.Column().Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Gap(22)).Children(func() {
								for _, v := range group {
									recordStat(Localize(v.Name), v.Value, paper)
								}
							})
						}
					})
					if len(ch.Fork.Properties) > 0 {
						hairlineRule()
						ui.Text(Localize("弧盘属性")).Style(style.TextColor(tone))
						for _, v := range ch.Fork.Properties {
							recordStat(Localize(v.Name), v.Value, paper)
						}
					}
				})
			})
		})
		ui.Column().Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Justify(style.Start), style.Height(style.Fill), style.Padding(26, 0, 0, 0), style.Gap(18)).Children(func() {
			ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(22)).Children(func() {
				s.equipmentDisc(ch, r.Piece, diameter)
				ui.Column().Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Gap(12)).Children(func() {
					ui.Row().Style(style.Width(style.Fill), style.Align(style.Center)).Children(func() {
						scoreSize := float32(15)
						if diameter >= 270 {
							stationWave(tone)
							scoreSize = 17
						}
						ui.Text(Localize("空幕评分")).Style(style.Padding(0, 6), style.Grow(1), style.MinWidth(0), style.SingleLine(true), style.FontSize(scoreSize), style.FontWeight(700))
						if ch.CurtainScored {
							ui.Text(ch.CurtainGrade).Style(style.FontSize(34), style.Skew(-10, 0), style.FontWeight(800), style.TextColor(tone))
						}
					})
					if ch.CurtainScored {
						ui.Row().Style(style.Align(style.End), style.Gap(6)).Children(func() {
							mono(fmt.Sprintf("%.1f", ch.CurtainScore), diameter*.19).Style(style.LetterSpacing(-.9), style.FontWeight(800))
							mono("/ 350", 14).Style(style.TextColor(muted), style.Padding(0, 0, 8, 0))
						})
						progressTrack(float32(ch.CurtainScore/350), 4, s.tone())
						recordStat(Localize("卡带"), fmt.Sprintf("%.1f / 150", ch.CurtainCore), paper)
						recordStat(Localize("驱动块"), fmt.Sprintf("%.1f / 200", ch.CurtainPie), paper)
					} else if ch.CurtainEquipped {
						ui.Text(Localize("未评分"))
					} else {
						ui.Text(Localize("未装备空幕"))
					}
					hairlineRule()
					total := 0
					for _, it := range ch.CurtainItems {
						if !it.Core {
							total += it.Area
						}
					}
					recordStat(Localize("空幕容量"), fmt.Sprintf(Localize("%d / 20 格"), total), paper)
					if len(ch.CurtainItems) > 0 {
						recordStat(Localize("当前装备"), fmt.Sprintf("%02d / %02d", r.Piece+1, len(ch.CurtainItems)), tone)
					}
				})
			})
			ui.ScrollView().Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill)).Scrollbars(true).Children(func() {
				ui.Column().Key(fmt.Sprintf("piece-%d-%d", r.Character, r.Piece)).Style(style.Width(style.Fill), style.Gap(20)).Children(func() {
					if len(ch.CurtainItems) == 0 {
						ui.Text(Localize("暂无装备词条")).Style(style.TextColor(muted))
						return
					}
					active := ch.CurtainItems[min(r.Piece, len(ch.CurtainItems)-1)]
					active.Name = Localize(active.Name)
					ui.Row().Style(style.Width(style.Fill), style.Gap(10), style.Align(style.Center)).Children(func() {
						if active.ID != "" {
							if art := s.wishIcon(gamemedia.DriveKey(active.ID)); art != nil {
								ui.Image(art).Fit(ui.Contain).Style(style.Width(44), style.Height(44))
							}
						}
						ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(3)).Children(func() {
							ui.Text(active.Name).Style(style.FontWeight(700), style.FontSize(17), style.SingleLine(true)).Tooltip(active.Name)
							caption := fmt.Sprintf("%s  ·  Lv.%d", gearCaption(active), active.Level)
							ui.Text(caption).Style(style.FontSize(13), style.TextColor(muted), style.SingleLine(true)).Tooltip(caption)
						})
						if ch.CurtainScored && active.Max > 0 {
							mono(fmt.Sprintf("%.1f / %.0f", active.Score, active.Max), 17).Style(style.FontWeight(700), style.Shrink(0))
							ui.Text(active.Grade).Style(style.TextColor(stationApricot), style.FontSize(18), style.FontWeight(800), style.Skew(-10, 0))
							ui.Text(Localize("权重")).Style(style.FontSize(13), style.Width(68), style.TextAlign(style.Center), style.TextColor(muted))
						}
					})
					hairlineRule()
					for i, group := range [][]state.CheckInCurtainProperty{active.MainProperties, active.Properties} {
						for j, v := range group {
							color := paper
							if v.Highlight {
								color = tone
							}
							ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(12)).Children(func() {
								heading := ""
								if j == 0 {
									heading = []string{Localize("主词条"), Localize("副词条")}[i]
								}
								ui.Text(heading).Style(style.Width(66), style.TextColor(muted), style.FontSize(14), style.SingleLine(true))
								if v.Highlight {
									ui.Box().Style(style.Width(6), style.Height(6), style.Radius(3), style.Background(tone))
								}
								ui.Text(Localize(v.Name)).Style(style.Grow(1), style.MinWidth(0), style.FontSize(15), style.TextColor(color), style.SingleLine(true)).Tooltip(Localize(v.Name))
								mono(v.Value, 16).Style(style.FontWeight(650), style.LetterSpacing(0), style.TextAlign(style.End))
								weight := "—"
								if ch.CurtainScored && v.Weight > 0 {
									weight = fmt.Sprintf("× %.2f", v.Weight)
								}
								mono(weight, 14).Style(style.TextColor(color), style.Width(68), style.TextAlign(style.End), style.LetterSpacing(.1))
							})
						}
					}
				})
			})
			if ch.CurtainScored {
				hairlineRule()
				ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {
					ui.Box().Style(style.Width(6), style.Height(6), style.Radius(3), style.Background(tone))
					ui.Text(Localize("推荐词条")).Style(style.FontSize(12), style.TextColor(muted))
					ui.Box().Style(style.Grow(1))
					ui.Text(Localize("评分权重来自异环工坊")).Style(style.FontSize(12), style.TextColor(muted))
				})
			}
		})
	})
}

func gearCaption(it state.CheckInCurtainItem) string {
	if it.Core {
		return Localize("卡带")
	}
	return fmt.Sprintf(Localize("驱动块 · %d 格"), it.Area)
}

func albumPortrait(art *ui.Bitmap, name string, tone style.Color) {
	canvas("portrait-groove").PassThrough(true).Style(ui.GradientFill(ui.RadialGradient{Radius: 290, Stops: []ui.GradientStop{{Color: albumGlow, At: 0}, {Color: albumBlue, At: .62}, {Color: albumBase, At: 1}}})).Draw(func(p *ui.Painter, r ui.Rect) {
		for j := 0; j < 96; j++ {
			angle := float64(j) * math.Pi / 48
			cx, cy := r.X+r.W*.55, r.Y+r.H*.58
			a, b := cityPoint(cx, cy, r.H*.30, angle)
			x, y := cityPoint(cx, cy, r.W, angle)
			strokeSegment(p, a, b, x, y, 1, paper.Alpha(.055))
		}
		for j := 0; j < 5; j++ {
			cityRing(p, r.X+r.W*.55, r.Y+r.H*.58, r.H*(.42+float32(j)*.065), 1, paper.Alpha(.2))
		}
		cityStar(p, r.X+r.W*.17, r.Y+r.H*.31, 15, paper)
		cityStar(p, r.X+r.W*.20, r.Y+r.H*.26, 6, tone)
		cityStar(p, r.X+r.W*.84, r.Y+r.H*.56, 10, paper)
	})
	if art != nil {
		ui.Image(art).Fit(ui.Contain).Label(name).Style(style.Position(style.Absolute), style.Width(style.Fill), style.Height(style.Fill))
	}
	ui.Box().Style(style.Position(style.Absolute), style.Left(0), style.Right(0), style.Bottom(0), style.Height(style.Percent(44)), ui.GradientFill(ui.LinearGradient{From: albumBase.Alpha(0), To: albumBase, Angle: 180})).PassThrough(true)
}

func recordStat(label, value string, color style.Color) {
	ui.Row().Style(style.Width(style.Fill), style.Gap(6), style.Align(style.Center)).Children(func() {
		ui.Text(label).Style(style.Grow(1), style.MinWidth(0), style.FontSize(14), style.TextColor(muted), style.SingleLine(true)).Tooltip(label)
		ui.Text(value).Style(style.FontWeight(650), style.FontSize(16), style.TextColor(color))
	})
}

func (s *Shell) equipmentDisc(ch state.CheckInCharacter, active int, size float32) {
	tone := s.toneText()
	total, cores := 0, 0
	valid := true
	for _, it := range ch.CurtainItems {
		if it.Core {
			cores++
		} else if it.Area < 2 {
			valid = false
		}
		if !it.Core && it.Area > 0 {
			total += it.Area
		}
	}
	if !valid || cores > 1 || total > 20 {
		ui.ScrollView().Style(style.Width(size), style.Height(size)).Scrollbars(true).Children(func() {
			ui.Column().Style(style.Width(style.Fill), style.Gap(6)).Children(func() {
				for i, it := range ch.CurtainItems {
					s.stationOption(state.StationGear, i, fmt.Sprintf("%02d  %s  %s", i+1, gearCaption(it), Localize(it.Name)), i == active, false)
				}
			})
		})
		return
	}
	center := size / 2
	ui.Box().Style(style.Width(size), style.Height(size)).Children(func() {
		cityDisc(5, 5, size-10, tone)
		canvas("dial").PassThrough(true).Draw(func(p *ui.Painter, r ui.Rect) {
			for j := 0; j < 60; j++ {
				a := float64(j) * math.Pi / 30
				length := float32(4)
				if j%5 == 0 {
					length = 10
				}
				x, y := cityPoint(r.X+center, r.Y+center, center-10, a)
				u, v := cityPoint(r.X+center, r.Y+center, center-10-length, a)
				strokeSegment(p, x, y, u, v, 1, paper.Alpha(.42))
			}
		})
		selectedAt := s.rx.sig.gearSelectedAt
		canvas("tracks").PassThrough(true).Draw(func(p *ui.Painter, r ui.Rect) {
			x, y := r.X+center, r.Y+center
			angle := -math.Pi / 2
			for i, it := range ch.CurtainItems {
				if it.Core {
					continue
				}
				span := 2 * math.Pi * float64(it.Area) / 20
				start, end := angle+.02, angle+span-.02
				stationArc(p, x, y, center-4, 5, start, end, tone.Alpha(.45))
				if i == active {
					// 从选中的驱动块向两侧展开，保留整段刻度作为参照。
					gap := 0.0
					if elapsed := p.Now().Sub(selectedAt); elapsed < selectorDuration {
						left := 1 - float64(elapsed)/float64(selectorDuration)
						gap = (end - start) * .45 * left * left
						p.RepaintNext()
					}
					stationArc(p, x, y, center-4, 5, start+gap, end-gap, stationApricot)
				}
				angle += span
			}
		})
		angle := -math.Pi / 2
		for i, it := range ch.CurtainItems {
			x, y := center, center
			if !it.Core {
				span := 2 * math.Pi * float64(it.Area) / 20
				x, y = cityPoint(x, y, size*.34, angle+span/2)
				angle += span
			}
			var art *ui.Bitmap
			if it.ID != "" {
				art = s.wishIcon(gamemedia.DriveKey(it.ID))
			}
			fill, fg, border := style.Transparent, tone, float32(0)
			radius := min(float32(24), size*.09)
			if art == nil {
				fill, border = bezel, 1
			}
			if it.Core {
				radius = size * .14
				fill, border = albumBase, 2
			}
			if i == active {
				fill, fg, border = stationApricot.Mix(albumBase, .85), stationApricot, 2
			}
			ui.ButtonBase().Style(s.buttonMotion()).Key(fmt.Sprintf("gear-%d", i)).Label(fmt.Sprintf(Localize("查看第 %d 件装备 %s"), i+1, Localize(it.Name))).
				Style(style.Position(style.Absolute), style.Left(x-radius), style.Top(y-radius),
					style.Width(radius*2), style.Height(radius*2), style.Radius(radius),
					style.BorderColor(fg), style.BorderWidth(border), style.Align(style.Center), style.Justify(style.Center),
					style.Background(fill), style.TextColor(fg), style.FocusVisible(style.BorderWidth(3), style.BorderColor(paper)),
					style.Hover(style.Background(paper.Alpha(.25)))).
				OnClick(func() { s.Dispatch(state.Event{Kind: state.StationGear, StationIndex: i}) }).Children(func() {
				if art != nil {
					ui.Image(art).Fit(ui.Contain).Style(style.Width(radius*1.75), style.Height(radius*1.75)).PassThrough(true)
				} else {
					mono(fmt.Sprintf("%02d", i+1), 13)
				}
			})
		}
	})
}

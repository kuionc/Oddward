// SPDX-License-Identifier: GPL-3.0-or-later

package launcher

import (
	"math"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/nerv-base/Oddward/internal/launcher/state"
)

const openingDuration = 1850 * time.Millisecond

// 首页照常挂载并处理后台任务。问候弹窗等到开场结束后才接收输入。
func (s *Shell) openingMount() {
	c := ui.Current()
	allowed := func() bool {
		prefs := c.Preferences()
		return s.motion() && !prefs.ReduceMotion && !prefs.HighContrast && !prefs.ReduceTransparency &&
			s.Model.Page == state.Home && s.Model.Overlay == state.NoOverlay && !s.Model.Closed
	}
	if !s.PlayOpening || !allowed() {
		s.PlayOpening = false
		s.welcomeMount()
		return
	}
	playing := ui.NewSignal(true)
	ui.DynamicOn(playing.Get, func(active bool) {
		if !active {
			s.welcomeMount()
			return
		}
		ui.Overlay(func() {
			start := c.Now()
			tone := s.toneText()
			skip := func() {
				s.PlayOpening = false
				s.promptAfterUpdate()
				playing.Set(false)
			}
			layer := ui.ButtonBase().Key("opening").Label(Localize("跳过开场动画")).Modal().Style(
				style.Position(style.Absolute), style.Left(0), style.Right(0), style.Top(0), style.Bottom(0), style.Overflow(style.Clip), style.Background(style.Transparent),
			).OnClick(skip)
			layer.OverlayShortcut(0, ui.KeyEscape, skip)
			layer.Draw(func(p *ui.Painter, r ui.Rect) {
				drawOpening(p, r, p.Now().Sub(start).Seconds(), tone)
			})
			ui.OnFrame(func(f ui.Frame) bool {
				if !allowed() || f.Now.Sub(start) >= openingDuration {
					skip()
					return false
				}
				layer.Repaint()
				return true
			})
		})
	})
}

// 各段按绝对时间采样，低帧率下也不会逐帧累积延迟。
func introEase(t, from, to float64) float32 {
	u := min(1, max(0, (t-from)/(to-from)))
	return float32(u * u * (3 - 2*u))
}

func drawOpening(p *ui.Painter, r ui.Rect, t float64, tone style.Color) {
	k := min(r.W/1280, r.H/720)
	if k <= 0 {
		return
	}
	cx := r.X + r.W/2
	cy := r.Y + r.H/2 - 42*k*introEase(t, .27, .76)
	wipe := introEase(t, 1.36, openingDuration.Seconds())
	// 斜切边缘始终覆盖矩形裁剪线，只在转场时绘制色带。
	margin := r.H*.25 + 110*k
	edge := r.X - margin + (r.W+2*margin)*wipe
	cut := max(edge, r.X)
	if cut < r.X+r.W {
		p.Clip(ui.Rect{X: cut, Y: r.Y, W: r.X + r.W - cut, H: r.H}, 0, func() {
			p.FillRadialGradient(r, ui.RadialGradient{Center: ui.Point{X: .5, Y: .43}, Radius: 625 * k, Stops: []ui.GradientStop{
				{At: 0, Color: tone.Mix(bezel, .52)}, {At: .42, Color: tone.Mix(bezel, .88)},
				{At: .76, Color: stationDusk.Mix(ink, .92)}, {At: 1, Color: ink},
			}}, 0)
			drawTransmission(p, cx, cy, k, t, tone)
			drawOpeningDisc(p, cx, cy, k, t, tone)
			if t > .58 {
				reveal := introEase(t, .58, .96)
				y := cy + (241+24*(1-reveal))*k
				name := p.ShapeText("ODDWARD", style.Of(style.Font(monoFont), style.FontWeight(750), style.FontSize(60*k), style.LetterSpacing(1*k)), 600*k)
				p.Clip(ui.Rect{X: cx - 230*k, Y: cy + 190*k, W: 460 * k, H: 91 * k * reveal}, 0, func() {
					p.Transform(ui.Skewing(-11, 0).Around(cx, y), func() {
						p.Text(name, cx-name.Width/2, y-name.Height/2, paper)
					})
				})
			}
		})
	}
	if wipe > 0 && wipe < 1 {
		mid := r.Y + r.H/2
		pad := r.H * .13
		p.Transform(ui.Rotation(12).Around(edge, mid), func() {
			stripe := func(dx, w float32, col style.Color) {
				p.Fill(ui.Rect{X: edge + dx, Y: mid - r.H, W: w, H: r.H * 2}, col, 0)
			}
			stripe(-pad, 2*pad, bezel)
			stripe(-pad-46*k, 46*k, tone)
			stripe(-pad-70*k, 14*k, paper)
			stripe(-pad-105*k, 5*k, stationApricot)
		})
	}
}

func drawTransmission(p *ui.Painter, x, y, k float32, t float64, tone style.Color) {
	// 两个信号从左右相遇，随后沿音轨向外扩散。
	hit := introEase(t, 0, .32)
	expand := introEase(t, .26, .78)
	wave := 1 - introEase(t, 1.07, 1.52)
	for _, dir := range []float32{-1, 1} {
		for i := range openingBarCount {
			u := float32(i) / float32(openingBarCount-1)
			pos := u + (1-hit)*.08
			phase := float64(pos - (1 - hit))
			if phase < -.02 {
				continue
			}
			attack := math.Exp(-phase * phase * 50)
			decay := float64(1 - u)
			amp := math.Abs(math.Sin(float64(i)*1.86+t*11) * math.Cos(float64(i)*.25-t*4))
			h := k * (3 + float32(amp*(135*attack+decay*74*float64(expand)))*wave)
			px := x + dir*(210*expand+pos*(616-210*expand))*k
			col := tone
			if i%13 == 5 {
				col = stationApricot
			}
			p.Fill(ui.Rect{X: px - 2*k, Y: y - h/2, W: 4 * k, H: h}, col.Alpha((.23+.7*(1-u))*wave), 2*k)
		}
		if hit < 1 {
			head := x + dir*600*k*(1-hit)
			cityStar(p, head, y, 18*k, paper)
		}
	}
	// 信号到达前，收缩的两道刻线瞄准唱片轴心。
	if t < .34 {
		lock := introEase(t, 0, .30)
		flash := introEase(t, .21, .31)
		light := 1 - introEase(t, .30, .34)
		for i := range 2 {
			radius := (34+float32(i)*19)*(1-lock) + 7
			cityRing(p, x, y, k*radius, 1, tone.Alpha(.6*light))
		}
		cityStar(p, x, y, k*(17+flash*32), paper.Alpha(light))
	}
	if t < .26 {
		return
	}
	for i := range 3 {
		delay := float64(i) * .115
		progress := introEase(t, .26+delay, 1.38+delay)
		if progress > 0 && progress < 1 {
			cityRing(p, x, y, (120+520*progress)*k, 1, tone.Alpha(.36*(1-progress)))
		}
	}
	for i := range 36 {
		angle := float64(i)*math.Pi/18 + .2*t
		progress := introEase(t, .27+.012*float64(i%7), 1.4+.05*float64(i%5))
		dist := float32(130 + i*113%467)
		px, py := cityPoint(x, y, k*(70+dist*progress), angle)
		col := paper
		if i%3 == 0 {
			col = stationApricot
		}
		alpha := min(1, progress*5) * (1 - progress)
		if i%4 == 0 {
			cityStar(p, px, py, k*float32(7+i%11), col.Alpha(alpha))
		} else {
			cityCircle(p, px, py, 2*k, col.Alpha(alpha))
		}
	}
}

func drawOpeningDisc(p *ui.Painter, x, y, k float32, t float64, tone style.Color) {
	rise := introEase(t, .24, .63)
	if rise == 0 {
		return
	}
	scale := k * (rise*1.065 - .065*introEase(t, .61, .81) + .12*introEase(t, 1.21, 1.63))
	radius := openingRadius * scale
	spin := float32(t*62) + 160*introEase(t, .24, .89) + 85*introEase(t, 1.18, 1.64)
	shine := tone.Mix(ink, .68)
	p.FillConicGradient(ui.Rect{X: x - radius, Y: y - radius, W: 2 * radius, H: 2 * radius}, ui.ConicGradient{
		Angle: spin, Stops: []ui.GradientStop{
			{At: 0, Color: ink}, {At: .09, Color: shine}, {At: .19, Color: ink},
			{At: .5, Color: ink}, {At: .59, Color: shine}, {At: .69, Color: ink}, {At: 1, Color: ink},
		},
	}, radius)
	for i := range 15 {
		cityRing(p, x, y, radius-float32(i)*4.6*scale, 1, tone.Alpha(.13))
	}
	cityRing(p, x, y, radius, 1.5, tone.Alpha(.7))
	for i := range openingTickCount {
		angle := float64(spin*.32)*math.Pi/180 + float64(i)*2*math.Pi/openingTickCount
		length := float32(5)
		col := tone.Alpha(.5)
		if i%8 == 0 {
			length = 13
			col = paper
		}
		if i == 0 || i == openingTickCount/2 {
			length = 24
			col = stationApricot
		}
		px, py := cityPoint(x, y, (169+length/2)*scale, angle)
		p.Transform(ui.Rotation(float32(angle*180/math.Pi)).Around(px, py), func() {
			p.Fill(ui.Rect{X: px - length*scale/2, Y: py - k, W: length * scale, H: 2 * k}, col, k)
		})
	}
	label := openingLabelRadius * scale
	cityCircle(p, x, y, label, tone)
	cityRing(p, x, y, label-6*scale, 1, ink.Alpha(.45))
	// 使用原标志的三个切片，合拢后只画一次完整图标。
	if t <= .35 {
		return
	}
	size := openingMarkSize * scale
	mark := ui.Rect{X: x - size/2, Y: y - size/2, W: size, H: size}
	if t >= .76 {
		p.Icon(brandSymbol(), mark, bezel)
	} else {
		for i, dir := range []float32{1, -1, 1} {
			delay := .055 * float64(i)
			shift := (1 - introEase(t, .35+delay, .65+delay)) * size * dir
			p.Clip(ui.Rect{X: mark.X, Y: mark.Y + float32(i)*size/3, W: size, H: size / 3}, 0, func() {
				part := mark
				part.X += shift
				p.Icon(brandSymbol(), part, bezel)
			})
		}
	}
}

// SPDX-License-Identifier: GPL-3.0-or-later

package launcher

import (
	"math"

	"github.com/egoist/mygo/plugins/glass"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// liquidGlass renders MyGo's native GPU/CPU Liquid Glass material (backdrop
// blur, curved edge lens refraction, and interactive press/hover feedback)
// finished with a clean uniform hairline border. Falls back cleanly to a crisp
// opaque surface in reduced-transparency and high-contrast modes.
type liquidGlass struct {
	Style       glass.Style
	Tint        s.Color
	Clarity     float32
	Interactive bool
	// OpaqueFill overrides the reduced-transparency fallback surface when non-zero.
	OpaqueFill s.Color
	// RimTint optionally overrides the uniform hairline border color.
	RimTint s.Color
	// Accent is accepted for callers passing a version tone; kept neutral on glass rims.
	Accent s.Color
}

func (g liquidGlass) AttachMaterial(e ui.Element) ui.Material {
	if !g.Interactive {
		return g
	}
	inner := glass.Glass{
		Style:       g.Style,
		Tint:        g.Tint,
		Clarity:     g.Clarity,
		Interactive: true,
	}
	return liquidGlassBuilt{
		spec:  g,
		inner: inner.AttachMaterial(e),
	}
}

func (g liquidGlass) PaintMaterial(p *ui.Painter, box ui.Rect, radii [4]float32) {
	paintLiquidGlass(p, box, radii, g, glass.Glass{
		Style:   g.Style,
		Tint:    g.Tint,
		Clarity: g.Clarity,
	})
}

func (g liquidGlass) String() string { return "liquid-glass" }

type liquidGlassBuilt struct {
	spec  liquidGlass
	inner ui.Material
}

func (b liquidGlassBuilt) PaintMaterial(p *ui.Painter, box ui.Rect, radii [4]float32) {
	paintLiquidGlass(p, box, radii, b.spec, b.inner)
}

func (b liquidGlassBuilt) String() string { return "liquid-glass(interactive)" }

func paintLiquidGlass(p *ui.Painter, box ui.Rect, radii [4]float32, spec liquidGlass, inner ui.Material) {
	if box.W <= 0 || box.H <= 0 {
		return
	}
	rad := max(radii[0], radii[1], radii[2], radii[3])
	prefs := p.Preferences()
	if prefs.ReduceTransparency || prefs.HighContrast {
		fill := spec.OpaqueFill
		if fill.A == 0 {
			fill = p.Theme().Surface
		}
		p.FillRadii(box, radii, fill)
		border := s.RGBA(255, 255, 255, .20)
		if prefs.HighContrast {
			border = p.Theme().TextMuted
		}
		if spec.RimTint.A > 0 {
			border = spec.RimTint
		}
		p.Border(box, border, 1, rad)
		return
	}
	inner.PaintMaterial(p, box, radii)
	// Gentle neutral top-down depth veil without harsh corner glare or color smears.
	p.FillGradient(box, ui.LinearGradient{
		Angle: 180,
		Stops: []ui.GradientStop{
			{Color: pureWhite.Alpha(.045), At: 0},
			{Color: s.Transparent, At: .38},
		},
	}, rad)
	border := pureWhite.Alpha(.12)
	if spec.RimTint.A > 0 {
		border = spec.RimTint
	}
	p.Border(box, border, 1, rad)
}

// frostedSurface blurs the in-window backdrop evenly and layers an atmospheric
// veil over it. Used for full-bleed sub-pages so the version's key art breathes
// behind optical foreground cards without edge distortion.
type frostedSurface struct {
	Tint   s.Color
	Radius float32
}

func (f frostedSurface) PaintMaterial(p *ui.Painter, box ui.Rect, radii [4]float32) {
	if box.W <= 0 || box.H <= 0 {
		return
	}
	prefs := p.Preferences()
	if prefs.ReduceTransparency || prefs.HighContrast {
		p.FillRadii(box, radii, p.Theme().Surface)
		return
	}
	radius := f.Radius
	if radius <= 0 {
		radius = 28
	}
	glass.Blur{Radius: radius}.PaintMaterial(p, box, radii)
	p.FillRadii(box, radii, f.Tint)
}

func (f frostedSurface) String() string { return "frosted-veil" }

// crystallineSurface draws a clean translucent card over a blurred sub-page
// veil, with optional top-edge aura bloom and a uniform subtle hairline border.
type crystallineSurface struct {
	Tint    s.Color
	Border  s.Color
	TopGlow s.Color
	// Aura adds a soft radial flare along the top edge of the card (used for
	// wish pool signatures, check-in passes, and hero character cards).
	Aura s.Color
	// Accent is accepted for callers passing a version tone.
	Accent s.Color
}

func (cs crystallineSurface) PaintMaterial(p *ui.Painter, box ui.Rect, radii [4]float32) {
	if box.W <= 0 || box.H <= 0 {
		return
	}
	rad := max(radii[0], radii[1], radii[2], radii[3])
	prefs := p.Preferences()
	if prefs.ReduceTransparency || prefs.HighContrast {
		p.FillRadii(box, radii, p.Theme().Surface)
		b := cs.Border
		if b.A == 0 || prefs.HighContrast {
			b = p.Theme().TextMuted
		}
		p.Border(box, b, 1, rad)
		return
	}
	base := cs.Tint
	if base.A == 0 {
		base = s.RGBA(14, 18, 30, .54)
	}
	p.FillRadii(box, radii, base)

	// Optional signature top-edge radial aura wash.
	if cs.Aura.A > 0 {
		p.FillRadialGradient(box, ui.RadialGradient{
			Center: ui.Point{X: .48, Y: 0},
			Radius: min(max(box.W*.65, 160), 340),
			Stops: []ui.GradientStop{
				{Color: cs.Aura.Alpha(.18), At: 0},
				{Color: cs.Aura.Alpha(.05), At: .48},
				{Color: s.Transparent, At: 1},
			},
		}, rad)
	}

	// Quiet neutral top-down depth sheen.
	p.FillGradient(box, ui.LinearGradient{
		Angle: 180,
		Stops: []ui.GradientStop{
			{Color: pureWhite.Alpha(.035), At: 0},
			{Color: s.Transparent, At: .34},
		},
	}, rad)

	border := cs.Border
	if border.A == 0 {
		border = pureWhite.Alpha(.10)
	}
	p.Border(box, border, 1, rad)
}

func (cs crystallineSurface) String() string { return "crystalline" }

// appendCircularArc appends an exact cubic Bézier approximation of a circular
// arc from startRad to endRad (<=90 deg per segment) and returns the endpoint.
func appendCircularArc(p *ui.Path, cx, cy, rad float32, startRad, endRad float64) (float32, float32) {
	sweep := endRad - startRad
	segs := int(math.Ceil(math.Abs(sweep) / (math.Pi / 2)))
	if segs < 1 {
		segs = 1
	}
	step := sweep / float64(segs)
	k := float64(4.0/3.0) * math.Tan(step/4.0)
	s0, c0 := math.Sincos(startRad)
	x0 := cx + rad*float32(c0)
	y0 := cy + rad*float32(s0)
	p.MoveTo(x0, y0)
	for i := 0; i < segs; i++ {
		a1 := startRad + step*float64(i+1)
		s1, c1 := math.Sincos(a1)
		x1 := cx + rad*float32(c1)
		y1 := cy + rad*float32(s1)
		kr := float64(rad) * k
		cp1x := x0 - float32(kr*s0)
		cp1y := y0 + float32(kr*c0)
		cp2x := x1 + float32(kr*s1)
		cp2y := y1 - float32(kr*c1)
		p.CubeTo(cp1x, cp1y, cp2x, cp2y, x1, y1)
		s0, c0, x0, y0 = s1, c1, x1, y1
	}
	return x0, y0
}

// paintJewelCapsule renders a crisp, subtly shaded tone pill used for
// Oddward's Launch CTA and prominent safe actions.
func paintJewelCapsule(p *ui.Painter, box ui.Rect, rad float32, fill, companion s.Color, glow float32) {
	if box.W <= 0 || box.H <= 0 {
		return
	}
	prefs := p.Preferences()
	if prefs.ReduceTransparency || prefs.HighContrast {
		p.Fill(box, fill, rad)
		border := pureWhite.Alpha(.34)
		if prefs.HighContrast {
			border = p.Theme().Text
		}
		p.Border(box, border, 1, rad)
		return
	}
	topCol := fill.Mix(pureWhite, .08)
	botCol := fill.Mix(ink, .08).Mix(companion.Mix(ink, .20), .06)
	p.FillGradient(box, ui.LinearGradient{
		Angle: 180,
		Stops: []ui.GradientStop{
			{Color: topCol, At: 0},
			{Color: fill, At: .52},
			{Color: botCol, At: 1},
		},
	}, rad)
	if glow > .05 {
		p.FillGradient(box, ui.LinearGradient{
			Angle: 180,
			Stops: []ui.GradientStop{
				{Color: pureWhite.Alpha(.08 * min(glow, 1)), At: 0},
				{Color: s.Transparent, At: .55},
			},
		}, rad)
	}
	p.Border(box, pureWhite.Alpha(.20), 1, rad)
}

// paintOrbitalGauge draws a precision circular optical ring gauge starting at
// 12 o'clock with a subtle colored glow halo and an optional bright tip bead.
func paintOrbitalGauge(pt *ui.Painter, r ui.Rect, fraction, strokeWidth float32, trackColor, fillColor s.Color, glowHead bool) {
	cx, cy := r.X+r.W/2, r.Y+r.H/2
	rad := min(r.W, r.H)/2 - strokeWidth - 1
	if rad <= 1 {
		return
	}
	// Native analytic SDF circular stroke for the full ring track (zero trig/path).
	outer := rad + strokeWidth/2
	pt.Border(ui.Rect{X: cx - outer, Y: cy - outer, W: outer * 2, H: outer * 2}, trackColor, strokeWidth, outer)

	f := min(max(fraction, 0), 1)
	if f <= 0.005 {
		return
	}
	var arc ui.Path
	headX, headY := appendCircularArc(&arc, cx, cy, rad, -math.Pi/2, -math.Pi/2+2*math.Pi*float64(f))
	// Soft outer optical bloom behind the active progress arc.
	if !pt.Preferences().HighContrast {
		pt.StrokePath(&arc, strokeWidth+3.2, fillColor.Alpha(.22))
	}
	pt.StrokePath(&arc, strokeWidth, fillColor)

	if glowHead && !pt.Preferences().HighContrast {
		halo := strokeWidth * 1.45
		core := max(strokeWidth*0.62, 1.5)
		pt.Fill(ui.Rect{X: headX - halo, Y: headY - halo, W: halo * 2, H: halo * 2}, fillColor.Alpha(.48), halo)
		pt.Fill(ui.Rect{X: headX - core, Y: headY - core, W: core * 2, H: core * 2}, pureWhite.Alpha(.95), core)
	}
}

// paintAnomalyRingAccent draws Oddward × 《异环》's signature broken twin-arc
// orbital ring framing key focal medallions (brand crest & launch core).
func paintAnomalyRingAccent(pt *ui.Painter, r ui.Rect, ringColor, nodeColor s.Color) {
	cx, cy := r.X+r.W/2, r.Y+r.H/2
	rad := min(r.W, r.H)/2 - 1.5
	if rad <= 4 {
		return
	}
	var p1, p2 ui.Path
	appendCircularArc(&p1, cx, cy, rad, -132*math.Pi/180, 34*math.Pi/180)
	pt.StrokePath(&p1, 1.25, ringColor)
	appendCircularArc(&p2, cx, cy, rad, 64*math.Pi/180, 198*math.Pi/180)
	pt.StrokePath(&p2, 1.0, ringColor.Alpha(.52))
	// Tiny orbital node pip resting on the ring break.
	const sin49, cos49 = 0.75470958, 0.65605903
	nx, ny := cx+rad*cos49, cy+rad*sin49
	pt.Fill(ui.Rect{X: nx - 2.2, Y: ny - 2.2, W: 4.4, H: 4.4}, nodeColor, 2.2)
}

// paintAnomalyOrbitWatermark paints the whisper-subtle Hethereau orbital
// geometric architecture in the upper-right negative space of sub-pages.
func paintAnomalyOrbitWatermark(pt *ui.Painter, r ui.Rect, accent s.Color) {
	if r.W < 300 || r.H < 240 {
		return
	}
	cx, cy := r.X+r.W-72, r.Y+68
	var p1, p2, p3, axis ui.Path
	appendCircularArc(&p1, cx, cy, 320, 92*math.Pi/180, 232*math.Pi/180)
	pt.StrokePath(&p1, 1.0, pureWhite.Alpha(.055))
	appendCircularArc(&p2, cx, cy, 218, 108*math.Pi/180, 258*math.Pi/180)
	pt.StrokePath(&p2, 1.15, accent.Alpha(.13))
	appendCircularArc(&p3, cx, cy, 136, 78*math.Pi/180, 214*math.Pi/180)
	pt.StrokePath(&p3, 0.9, pureWhite.Alpha(.045))

	// Subtle diagonal transit axis.
	axis.MoveTo(cx-340, cy+210).LineTo(cx+90, cy-55)
	pt.StrokePath(&axis, 0.8, pureWhite.Alpha(.04))

	// Orbital intersection node (152 deg).
	const sin152, cos152 = 0.46947156, -0.88294759
	nx, ny := cx+218*cos152, cy+218*sin152
	pt.Border(ui.Rect{X: nx - 6, Y: ny - 6, W: 12, H: 12}, accent.Alpha(.26), 1, 6)
	pt.Fill(ui.Rect{X: nx - 2.2, Y: ny - 2.2, W: 4.4, H: 4.4}, accent.Alpha(.48), 2.2)
}

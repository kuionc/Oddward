// SPDX-License-Identifier: GPL-3.0-or-later

package launcher

import (
	"math"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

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

// paintAnomalyOrbitWatermark paints a whisper-subtle orbital geometric arc
// in the upper-right negative space of sub-pages without distracting foreground nodes.
func paintAnomalyOrbitWatermark(pt *ui.Painter, r ui.Rect, accent s.Color) {
	if r.W < 300 || r.H < 240 {
		return
	}
	cx, cy := r.X+r.W-48, r.Y+42
	var p1, p2 ui.Path
	appendCircularArc(&p1, cx, cy, 340, 96*math.Pi/180, 224*math.Pi/180)
	pt.StrokePath(&p1, 1.0, pureWhite.Alpha(.038))
	appendCircularArc(&p2, cx, cy, 226, 108*math.Pi/180, 246*math.Pi/180)
	pt.StrokePath(&p2, 1.0, accent.Alpha(.075))
}

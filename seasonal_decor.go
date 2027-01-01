package main

import (
	"math"
	"sync"
	"time"

	"github.com/vivaui/viva/gfx"
)

type seasonalStampKind uint8

const (
	stampSakuraTR seasonalStampKind = iota
	stampSakuraBL
	stampSakuraModalTR
	stampSummerTR
	stampSummerModalTR
	stampAutumnBL
	stampAutumnBR
	stampAutumnModalBL
	stampValentinesTR
	stampValentinesBL
	stampHalloweenWebTR
	stampHalloweenWebSpiderTR
	stampChristmasHollyTR
	stampChristmasHollyBL
	stampNYEStarburstTR
	stampNYEStarburstBL
	seasonalStampCount
)

const (
	seasonalStampScale   = 2
	seasonalBitmapIDBase = uint64(2_000_000)
)

type seasonalStampSpec struct {
	logicalW float32
	logicalH float32
	radius   float32
	corner   uint8 // 0=TR, 1=BL, 2=BR
}

const (
	cornerTopRight    uint8 = 0
	cornerBottomLeft  uint8 = 1
	cornerBottomRight uint8 = 2
)

var seasonalStampSpecs = [seasonalStampCount]seasonalStampSpec{
	stampSakuraTR:             {logicalW: 180, logicalH: 130, radius: 18, corner: cornerTopRight},
	stampSakuraBL:             {logicalW: 96, logicalH: 72, radius: 18, corner: cornerBottomLeft},
	stampSakuraModalTR:        {logicalW: 120, logicalH: 88, radius: 22, corner: cornerTopRight},
	stampSummerTR:             {logicalW: 220, logicalH: 180, radius: 18, corner: cornerTopRight},
	stampSummerModalTR:        {logicalW: 168, logicalH: 132, radius: 22, corner: cornerTopRight},
	stampAutumnBL:             {logicalW: 160, logicalH: 140, radius: 18, corner: cornerBottomLeft},
	stampAutumnBR:             {logicalW: 100, logicalH: 84, radius: 18, corner: cornerBottomRight},
	stampAutumnModalBL:        {logicalW: 120, logicalH: 96, radius: 22, corner: cornerBottomLeft},
	stampValentinesTR:         {logicalW: 136, logicalH: 124, radius: 18, corner: cornerTopRight},
	stampValentinesBL:         {logicalW: 112, logicalH: 100, radius: 18, corner: cornerBottomLeft},
	stampHalloweenWebTR:       {logicalW: 150, logicalH: 140, radius: 18, corner: cornerTopRight},
	stampHalloweenWebSpiderTR: {logicalW: 150, logicalH: 140, radius: 18, corner: cornerTopRight},
	stampChristmasHollyTR:     {logicalW: 96, logicalH: 92, radius: 22, corner: cornerTopRight},
	stampChristmasHollyBL:     {logicalW: 92, logicalH: 88, radius: 18, corner: cornerBottomLeft},
	stampNYEStarburstTR:       {logicalW: 148, logicalH: 134, radius: 18, corner: cornerTopRight},
	stampNYEStarburstBL:       {logicalW: 116, logicalH: 106, radius: 18, corner: cornerBottomLeft},
}

var (
	seasonalDarkOnce  sync.Once
	seasonalLightOnce sync.Once
	seasonalDarkSet   [seasonalStampCount]gfx.Bitmap
	seasonalLightSet  [seasonalStampCount]gfx.Bitmap
)

func (a *app) hasSeasonalDecor() bool {
	_, ok := seasonalByStyle(a.p.Style)
	return ok
}

func (a *app) hasDockedInspector() bool {
	return a.page == PageLibrary && a.docked() && a.inspected != 0 && a.findMod(a.inspected) != nil
}

func seasonalStamp(dark bool, kind seasonalStampKind) gfx.Bitmap {
	if dark {
		seasonalDarkOnce.Do(func() { buildSeasonalStampSet(true, &seasonalDarkSet) })
		return seasonalDarkSet[kind]
	}
	seasonalLightOnce.Do(func() { buildSeasonalStampSet(false, &seasonalLightSet) })
	return seasonalLightSet[kind]
}

func buildSeasonalStampSet(dark bool, dst *[seasonalStampCount]gfx.Bitmap) {
	offset := uint64(0)
	if dark {
		offset = uint64(seasonalStampCount)
	}
	for kind := range seasonalStampCount {
		dst[kind] = buildSeasonalStamp(dark, kind, seasonalBitmapIDBase+offset+uint64(kind))
	}
}

// stampCanvas is a small 2x software rasterizer used once per stamp to bake smooth
// radial glows, delicate blossoms, cobwebs, pine sprigs, and starbursts into BGRA bitmaps.
type stampCanvas struct {
	w, h  int
	scale float32
	buf   []float32 // premultiplied float RGBA
}

func newStampCanvas(logicalW, logicalH float32) *stampCanvas {
	scale := float32(seasonalStampScale)
	w, h := int(logicalW*scale), int(logicalH*scale)
	return &stampCanvas{w: w, h: h, scale: scale, buf: make([]float32, w*h*4)}
}

func (s *stampCanvas) blend(px, py int, col frostRGB, alpha float32) {
	if px < 0 || py < 0 || px >= s.w || py >= s.h || alpha <= 0 {
		return
	}
	blendOver(s.buf, (py*s.w+px)*4, col, alpha)
}

func (s *stampCanvas) radialGlow(cx, cy, radius float32, col frostRGB, maxAlpha float32) {
	cx *= s.scale
	cy *= s.scale
	radius *= s.scale
	if radius <= 0 || maxAlpha <= 0 {
		return
	}
	minX := max(0, int(math.Floor(float64(cx-radius))))
	maxX := min(s.w-1, int(math.Ceil(float64(cx+radius))))
	minY := max(0, int(math.Floor(float64(cy-radius))))
	maxY := min(s.h-1, int(math.Ceil(float64(cy+radius))))
	for py := minY; py <= maxY; py++ {
		dy := float32(py) + 0.5 - cy
		for px := minX; px <= maxX; px++ {
			dx := float32(px) + 0.5 - cx
			t := float32(math.Hypot(float64(dx), float64(dy))) / radius
			if t >= 1 {
				continue
			}
			falloff := (1 - t) * (1 - t)
			s.blend(px, py, col, maxAlpha*falloff)
		}
	}
}

func (s *stampCanvas) disc(cx, cy, radius float32, col frostRGB, alpha float32) {
	cx *= s.scale
	cy *= s.scale
	radius *= s.scale
	minX := max(0, int(math.Floor(float64(cx-radius-1))))
	maxX := min(s.w-1, int(math.Ceil(float64(cx+radius+1))))
	minY := max(0, int(math.Floor(float64(cy-radius-1))))
	maxY := min(s.h-1, int(math.Ceil(float64(cy+radius+1))))
	for py := minY; py <= maxY; py++ {
		dy := float32(py) + 0.5 - cy
		for px := minX; px <= maxX; px++ {
			dx := float32(px) + 0.5 - cx
			cov := clamp01(radius + 0.6 - float32(math.Hypot(float64(dx), float64(dy))))
			if cov > 0 {
				s.blend(px, py, col, alpha*cov)
			}
		}
	}
}

func (s *stampCanvas) segment(x0, y0, x1, y1, width, a0, a1 float32, col frostRGB) {
	x0, y0 = x0*s.scale, y0*s.scale
	x1, y1 = x1*s.scale, y1*s.scale
	halfW := width * s.scale * 0.5
	dx, dy := x1-x0, y1-y0
	segLenSq := dx*dx + dy*dy
	if segLenSq < 1e-4 {
		return
	}
	pad := halfW + 1.2
	minX := max(0, int(math.Floor(float64(min(x0, x1)-pad))))
	maxX := min(s.w-1, int(math.Ceil(float64(max(x0, x1)+pad))))
	minY := max(0, int(math.Floor(float64(min(y0, y1)-pad))))
	maxY := min(s.h-1, int(math.Ceil(float64(max(y0, y1)+pad))))
	for py := minY; py <= maxY; py++ {
		fy := float32(py) + 0.5
		for px := minX; px <= maxX; px++ {
			fx := float32(px) + 0.5
			proj := clamp01(((fx-x0)*dx + (fy-y0)*dy) / segLenSq)
			dist := float32(math.Hypot(float64(fx-(x0+dx*proj)), float64(fy-(y0+dy*proj))))
			cov := clamp01(halfW + 0.7 - dist)
			if cov > 0 {
				s.blend(px, py, col, (a0+(a1-a0)*proj)*cov)
			}
		}
	}
}

func (s *stampCanvas) quadStroke(x0, y0, cx, cy, x1, y1, width, a0, a1 float32, col frostRGB, steps int) {
	px, py := x0, y0
	prevA := a0
	for i := 1; i <= steps; i++ {
		t := float32(i) / float32(steps)
		inv := 1 - t
		nx := inv*inv*x0 + 2*inv*t*cx + t*t*x1
		ny := inv*inv*y0 + 2*inv*t*cy + t*t*y1
		na := a0 + (a1-a0)*t
		s.segment(px, py, nx, ny, width, prevA, na, col)
		px, py, prevA = nx, ny, na
	}
}

func (s *stampCanvas) arcStroke(cx, cy, radius, startAngle, endAngle, width, alpha float32, col frostRGB, steps int) {
	px := cx + radius*float32(math.Cos(float64(startAngle)))
	py := cy + radius*float32(math.Sin(float64(startAngle)))
	for i := 1; i <= steps; i++ {
		t := float32(i) / float32(steps)
		ang := startAngle + (endAngle-startAngle)*t
		nx := cx + radius*float32(math.Cos(float64(ang)))
		ny := cy + radius*float32(math.Sin(float64(ang)))
		s.segment(px, py, nx, ny, width, alpha, alpha, col)
		px, py = nx, ny
	}
}

func (s *stampCanvas) ellipseFill(cx, cy, rx, ry, rot float32, col frostRGB, alpha float32) {
	cosR, sinR := float32(math.Cos(float64(-rot))), float32(math.Sin(float64(-rot)))
	bound := max(rx, ry) + 2
	minX := max(0, int(math.Floor(float64((cx-bound)*s.scale))))
	maxX := min(s.w-1, int(math.Ceil(float64((cx+bound)*s.scale))))
	minY := max(0, int(math.Floor(float64((cy-bound)*s.scale))))
	maxY := min(s.h-1, int(math.Ceil(float64((cy+bound)*s.scale))))
	for py := minY; py <= maxY; py++ {
		dy := (float32(py)+0.5)/s.scale - cy
		for px := minX; px <= maxX; px++ {
			dx := (float32(px)+0.5)/s.scale - cx
			lx := dx*cosR - dy*sinR
			ly := dx*sinR + dy*cosR
			d := float32(math.Hypot(float64(lx/rx), float64(ly/ry)))
			cov := clamp01((1 - d) * min(rx, ry) * s.scale * 0.9)
			if cov > 0 {
				s.blend(px, py, col, alpha*cov)
			}
		}
	}
}

func (s *stampCanvas) fourStar(cx, cy, r float32, col frostRGB, alpha float32) {
	bound := r + 2
	minX := max(0, int(math.Floor(float64((cx-bound)*s.scale))))
	maxX := min(s.w-1, int(math.Ceil(float64((cx+bound)*s.scale))))
	minY := max(0, int(math.Floor(float64((cy-bound)*s.scale))))
	maxY := min(s.h-1, int(math.Ceil(float64((cy+bound)*s.scale))))
	for py := minY; py <= maxY; py++ {
		dy := float32(math.Abs(float64((float32(py)+0.5)/s.scale - cy)))
		for px := minX; px <= maxX; px++ {
			dx := float32(math.Abs(float64((float32(px)+0.5)/s.scale - cx)))
			// Astroid curve x^(2/3) + y^(2/3) <= r^(2/3) gives a crisp 4-point star.
			val := float32(math.Pow(float64(dx/r), 0.65) + math.Pow(float64(dy/r), 0.65))
			cov := clamp01((1 - val) * r * 1.1)
			if cov > 0 {
				s.blend(px, py, col, alpha*cov)
			}
		}
	}
}

func (s *stampCanvas) miniHeart(cx, cy, size float32, col frostRGB, alpha float32) {
	bound := size * 1.5
	minX := max(0, int(math.Floor(float64((cx-bound)*s.scale))))
	maxX := min(s.w-1, int(math.Ceil(float64((cx+bound)*s.scale))))
	minY := max(0, int(math.Floor(float64((cy-bound)*s.scale))))
	maxY := min(s.h-1, int(math.Ceil(float64((cy+bound)*s.scale))))
	for py := minY; py <= maxY; py++ {
		y := -((float32(py)+0.5)/s.scale - cy) / (size * 0.85)
		for px := minX; px <= maxX; px++ {
			x := ((float32(px)+0.5)/s.scale - cx) / (size * 0.85)
			a := x*x + y*y - 1
			// Classic implicit heart equation (x^2 + y^2 - 1)^3 - x^2*y^3 <= 0
			f := a*a*a - x*x*y*y*y
			cov := clamp01(0.5 - f*size*0.75)
			if cov > 0 {
				s.blend(px, py, col, alpha*cov)
			}
		}
	}
}

func (s *stampCanvas) sakuraPetal(cx, cy, length, rot float32, col frostRGB, alpha float32) {
	cosR, sinR := float32(math.Cos(float64(-rot))), float32(math.Sin(float64(-rot)))
	rx, ry := length*0.56, length*0.30
	bound := length + 2
	minX := max(0, int(math.Floor(float64((cx-bound)*s.scale))))
	maxX := min(s.w-1, int(math.Ceil(float64((cx+bound)*s.scale))))
	minY := max(0, int(math.Floor(float64((cy-bound)*s.scale))))
	maxY := min(s.h-1, int(math.Ceil(float64((cy+bound)*s.scale))))
	for py := minY; py <= maxY; py++ {
		dy := (float32(py)+0.5)/s.scale - cy
		for px := minX; px <= maxX; px++ {
			dx := (float32(px)+0.5)/s.scale - cx
			lx := dx*cosR - dy*sinR
			ly := dx*sinR + dy*cosR
			d := float32(math.Hypot(float64(lx/rx), float64(ly/ry)))
			// Small notch at the tip (lx > 0.65*rx near ly = 0)
			if lx > rx*0.58 && float32(math.Abs(float64(ly))) < ry*0.26 {
				notch := (lx - rx*0.58) / (rx * 0.42)
				d += notch * 0.42
			}
			cov := clamp01((1 - d) * ry * s.scale * 1.0)
			if cov > 0 {
				s.blend(px, py, col, alpha*cov)
			}
		}
	}
}

func (s *stampCanvas) sakuraBlossom(cx, cy, radius, rot float32, dark bool) {
	petalOuter := frostRGB{255.0 / 255, 228.0 / 255, 239.0 / 255}
	petalInner := frostRGB{245.0 / 255, 178.0 / 255, 206.0 / 255}
	center := frostRGB{244.0 / 255, 212.0 / 255, 119.0 / 255}
	if !dark {
		petalOuter = frostRGB{252.0 / 255, 205.0 / 255, 222.0 / 255}
		petalInner = frostRGB{220.0 / 255, 112.0 / 255, 152.0 / 255}
		center = frostRGB{214.0 / 255, 153.0 / 255, 54.0 / 255}
	}
	for i := range 5 {
		ang := rot + float32(i)*2*math.Pi/5
		px := cx + float32(math.Cos(float64(ang)))*radius*0.52
		py := cy + float32(math.Sin(float64(ang)))*radius*0.52
		s.sakuraPetal(px, py, radius*0.95, ang, petalOuter, 0.90)
		s.disc(cx+float32(math.Cos(float64(ang)))*radius*0.24, cy+float32(math.Sin(float64(ang)))*radius*0.24, radius*0.24, petalInner, 0.45)
	}
	s.disc(cx, cy, radius*0.22, center, 0.95)
}

func (s *stampCanvas) autumnLeaf(cx, cy, size, rot float32, col, vein frostRGB, alpha float32) {
	cosR, sinR := float32(math.Cos(float64(-rot))), float32(math.Sin(float64(-rot)))
	bound := size * 1.45
	minX := max(0, int(math.Floor(float64((cx-bound)*s.scale))))
	maxX := min(s.w-1, int(math.Ceil(float64((cx+bound)*s.scale))))
	minY := max(0, int(math.Floor(float64((cy-bound)*s.scale))))
	maxY := min(s.h-1, int(math.Ceil(float64((cy+bound)*s.scale))))
	for py := minY; py <= maxY; py++ {
		dy := (float32(py)+0.5)/s.scale - cy
		for px := minX; px <= maxX; px++ {
			dx := (float32(px)+0.5)/s.scale - cx
			lx := (dx*cosR - dy*sinR) / size
			ly := (dx*sinR + dy*cosR) / size
			// 3-lobe maple-inspired leaf SDF: central upright lobe + two angled side lobes.
			dMain := float32(math.Hypot(float64(lx/0.44), float64((ly+0.12)/0.92)))
			// Side lobes tilted +-52 deg
			lxAbs := float32(math.Abs(float64(lx)))
			sx := (lxAbs-0.34)*0.72 + (ly-0.08)*0.69
			sy := -(lxAbs-0.34)*0.69 + (ly-0.08)*0.72
			dSide := float32(math.Hypot(float64(sx/0.54), float64(sy/0.30)))
			d := min(dMain, dSide)
			cov := clamp01((1 - d) * size * 0.72)
			if cov > 0 {
				s.blend(px, py, col, alpha*cov)
			}
		}
	}
	// Stem & delicate center vein
	rotPt := func(lx, ly float32) (float32, float32) {
		c, sn := float32(math.Cos(float64(rot))), float32(math.Sin(float64(rot)))
		return cx + lx*c - ly*sn, cy + lx*sn + ly*c
	}
	x0, y0 := rotPt(0, size*1.12)
	x1, y1 := rotPt(0, -size*0.72)
	s.segment(x0, y0, x1, y1, max(0.75, size*0.065), alpha*0.72, alpha*0.45, vein)
	vx0, vy0 := rotPt(0, size*0.20)
	vxL, vyL := rotPt(-size*0.48, -size*0.06)
	vxR, vyR := rotPt(size*0.48, -size*0.06)
	s.segment(vx0, vy0, vxL, vyL, max(0.6, size*0.05), alpha*0.60, alpha*0.25, vein)
	s.segment(vx0, vy0, vxR, vyR, max(0.6, size*0.05), alpha*0.60, alpha*0.25, vein)
}

func (s *stampCanvas) pineHolly(cx, cy, scale float32, dark bool, mirrorBL bool) {
	pt := func(x, y float32) (float32, float32) {
		if mirrorBL {
			return cx - x*scale, cy - y*scale
		}
		return cx + x*scale, cy + y*scale
	}
	pine1 := frostRGB{45.0 / 255, 106.0 / 255, 79.0 / 255}
	pine2 := frostRGB{69.0 / 255, 143.0 / 255, 108.0 / 255}
	stemCol := frostRGB{74.0 / 255, 58.0 / 255, 42.0 / 255}
	berryCol := frostRGB{217.0 / 255, 83.0 / 255, 83.0 / 255}
	if !dark {
		pine1 = frostRGB{42.0 / 255, 98.0 / 255, 73.0 / 255}
		pine2 = frostRGB{61.0 / 255, 130.0 / 255, 98.0 / 255}
		stemCol = frostRGB{94.0 / 255, 73.0 / 255, 52.0 / 255}
		berryCol = frostRGB{184.0 / 255, 50.0 / 255, 50.0 / 255}
	}
	twigs := [][2]float32{
		{math.Pi * 0.88, 56},
		{math.Pi * 0.62, 48},
		{math.Pi * 0.75, 40},
	}
	for ti, tw := range twigs {
		ang, length := tw[0], tw[1]
		ca, sa := float32(math.Cos(float64(ang))), float32(math.Sin(float64(ang)))
		x0, y0 := pt(0, 0)
		x1, y1 := pt(ca*length, sa*length)
		s.segment(x0, y0, x1, y1, 1.3*scale, 0.75, 0.45, stemCol)
		for d := float32(8); d < length; d += 4.2 {
			nLen := (10 + (1-d/length)*8)
			if ti == 2 {
				nLen *= 0.8
			}
			for _, side := range []float32{-1, 1} {
				col := pine1
				if int(d)%2 == 1 {
					col = pine2
				}
				nx := d + nLen*0.55
				ny := side * nLen * 0.72
				sx, sy := pt(d*ca, d*sa)
				ex, ey := pt(nx*ca-ny*sa, nx*sa+ny*ca)
				s.segment(sx, sy, ex, ey, 1.15*scale, 0.82, 0.48, col)
			}
		}
	}
	berries := [][3]float32{{-13, 12, 3.3}, {-19, 16, 2.9}, {-12, 19, 3.0}}
	for _, b := range berries {
		bx, by := pt(b[0], b[1])
		s.disc(bx, by, b[2]*scale, berryCol, 0.94)
		hx, hy := pt(b[0]-b[2]*0.28, b[1]-b[2]*0.28)
		s.disc(hx, hy, b[2]*0.28*scale, frostRGB{1, 0.94, 0.92}, 0.75)
	}
}

func (s *stampCanvas) finalize(spec seasonalStampSpec, id uint64) gfx.Bitmap {
	pix := make([]byte, s.w*s.h*4)
	radPx := spec.radius * s.scale
	fadeUStart := float32(s.w) * 0.84
	fadeVStart := float32(s.h) * 0.84

	for py := range s.h {
		for px := range s.w {
			var u, v float32
			switch spec.corner {
			case cornerTopRight:
				u, v = float32(s.w-1-px)+0.5, float32(py)+0.5
			case cornerBottomLeft:
				u, v = float32(px)+0.5, float32(s.h-1-py)+0.5
			default: // cornerBottomRight
				u, v = float32(s.w-1-px)+0.5, float32(s.h-1-py)+0.5
			}
			fadeU := float32(1)
			if u > fadeUStart {
				t := clamp01((u - fadeUStart) / (float32(s.w) - fadeUStart))
				fadeU = 1 - t*t*(3-2*t)
			}
			fadeV := float32(1)
			if v > fadeVStart {
				t := clamp01((v - fadeVStart) / (float32(s.h) - fadeVStart))
				fadeV = 1 - t*t*(3-2*t)
			}
			cornerMask := clamp01(cornerInnerDistance(u, v, radPx) + 0.5)
			mask := cornerMask * fadeU * fadeV
			if mask <= 0 {
				continue
			}
			idx := (py*s.w + px) * 4
			a := clamp01(s.buf[idx+3] * mask)
			if a <= 0 {
				continue
			}
			pr := clamp01(s.buf[idx+0] * mask)
			pg := clamp01(s.buf[idx+1] * mask)
			pb := clamp01(s.buf[idx+2] * mask)
			ba := uint8(math.Round(float64(a * 255)))
			br := min(ba, uint8(math.Round(float64(pr*255))))
			bg := min(ba, uint8(math.Round(float64(pg*255))))
			bb := min(ba, uint8(math.Round(float64(pb*255))))
			pix[idx+0] = bb
			pix[idx+1] = bg
			pix[idx+2] = br
			pix[idx+3] = ba
		}
	}
	return gfx.Bitmap{Pix: pix, Width: s.w, Height: s.h, Stride: s.w * 4, ID: id, Version: 1}
}

func buildSeasonalStamp(dark bool, kind seasonalStampKind, id uint64) gfx.Bitmap {
	spec := seasonalStampSpecs[kind]
	sc := newStampCanvas(spec.logicalW, spec.logicalH)
	w, h := spec.logicalW, spec.logicalH

	switch kind {
	case stampSakuraTR:
		blush := frostRGB{242.0 / 255, 167.0 / 255, 190.0 / 255}
		if dark {
			sc.radialGlow(w, 0, 155, blush, 0.13)
		} else {
			sc.radialGlow(w, 0, 155, frostRGB{232.0 / 255, 140.0 / 255, 175.0 / 255}, 0.16)
		}
		twig := frostRGB{135.0 / 255, 92.0 / 255, 108.0 / 255}
		if !dark {
			twig = frostRGB{104.0 / 255, 66.0 / 255, 82.0 / 255}
		}
		sc.quadStroke(w+2, 16, w-52, 16, w-120, 26, 2.4, 0.72, 0.45, twig, 24)
		sc.quadStroke(w-42, 18, w-58, 38, w-84, 48, 1.5, 0.65, 0.38, twig, 14)
		sc.quadStroke(w-76, 24, w-96, 13, w-124, 11, 1.3, 0.58, 0.32, twig, 14)
		sc.sakuraBlossom(w-22, 19, 9.5, 0.3, dark)
		sc.sakuraBlossom(w-54, 21, 8.2, 1.1, dark)
		sc.sakuraBlossom(w-78, 44, 7.2, 2.0, dark)
		sc.sakuraBlossom(w-98, 25, 7.5, 0.6, dark)
		sc.sakuraBlossom(w-120, 12, 5.5, 1.7, dark)
		bud := frostRGB{245.0 / 255, 176.0 / 255, 199.0 / 255}
		if !dark {
			bud = frostRGB{214.0 / 255, 104.0 / 255, 144.0 / 255}
		}
		sc.ellipseFill(w-44, 34, 3.0, 2.0, -0.4, bud, 0.85)
		sc.ellipseFill(w-112, 27, 2.8, 1.9, -0.3, bud, 0.80)
		sc.ellipseFill(w-62, 12, 2.7, 1.8, 0.3, bud, 0.80)

	case stampSakuraBL:
		p1 := frostRGB{244.0 / 255, 182.0 / 255, 202.0 / 255}
		p2 := frostRGB{255.0 / 255, 224.0 / 255, 235.0 / 255}
		if !dark {
			p1 = frostRGB{223.0 / 255, 125.0 / 255, 160.0 / 255}
			p2 = frostRGB{242.0 / 255, 158.0 / 255, 187.0 / 255}
		}
		sc.sakuraPetal(22, h-14, 10.5, -0.35, p1, 0.68)
		sc.sakuraPetal(39, h-10, 8.8, 0.55, p2, 0.58)
		sc.sakuraPetal(14, h-29, 7.8, 1.1, p1, 0.50)

	case stampSakuraModalTR:
		if dark {
			sc.radialGlow(w, 0, 100, frostRGB{242.0 / 255, 167.0 / 255, 190.0 / 255}, 0.13)
		} else {
			sc.radialGlow(w, 0, 100, frostRGB{232.0 / 255, 140.0 / 255, 175.0 / 255}, 0.15)
		}
		twig := frostRGB{135.0 / 255, 92.0 / 255, 108.0 / 255}
		if !dark {
			twig = frostRGB{104.0 / 255, 66.0 / 255, 82.0 / 255}
		}
		sc.quadStroke(w+2, 14, w-26, 16, w-58, 22, 1.8, 0.65, 0.35, twig, 14)
		sc.sakuraBlossom(w-20, 18, 7.8, 0.45, dark)
		sc.sakuraBlossom(w-44, 21, 5.8, 1.4, dark)

	case stampSummerTR, stampSummerModalTR:
		reach := float32(200)
		if kind == stampSummerModalTR {
			reach = 150
		}
		if dark {
			sc.radialGlow(w-12, -8, reach, frostRGB{255.0 / 255, 204.0 / 255, 138.0 / 255}, 0.16)
			sc.radialGlow(w-32, 22, reach*0.75, frostRGB{84.0 / 255, 199.0 / 255, 195.0 / 255}, 0.08)
		} else {
			sc.radialGlow(w-12, -8, reach, frostRGB{255.0 / 255, 194.0 / 255, 108.0 / 255}, 0.25)
			sc.radialGlow(w-32, 22, reach*0.75, frostRGB{84.0 / 255, 199.0 / 255, 195.0 / 255}, 0.11)
		}
		arcCol := frostRGB{255.0 / 255, 224.0 / 255, 175.0 / 255}
		arcAlpha := float32(0.15)
		if !dark {
			arcCol = frostRGB{1, 1, 1}
			arcAlpha = 0.55
		}
		for i := range 4 {
			r := float32(38 + i*25)
			if kind == stampSummerModalTR {
				r = float32(28 + i*20)
			}
			sc.arcStroke(w-8, -8, r, math.Pi*0.54, math.Pi*0.97, 1.15, arcAlpha*(1-float32(i)*0.12), arcCol, 28)
		}

	case stampAutumnBL, stampAutumnBR, stampAutumnModalBL:
		leaves := []frostRGB{
			{212.0 / 255, 125.0 / 255, 68.0 / 255},
			{229.0 / 255, 181.0 / 255, 103.0 / 255},
			{168.0 / 255, 77.0 / 255, 94.0 / 255},
			{146.0 / 255, 155.0 / 255, 112.0 / 255},
		}
		vein := frostRGB{40.0 / 255, 22.0 / 255, 14.0 / 255}
		if !dark {
			leaves = []frostRGB{
				{196.0 / 255, 105.0 / 255, 48.0 / 255},
				{207.0 / 255, 150.0 / 255, 56.0 / 255},
				{150.0 / 255, 60.0 / 255, 77.0 / 255},
				{115.0 / 255, 125.0 / 255, 78.0 / 255},
			}
			vein = frostRGB{255.0 / 255, 244.0 / 255, 225.0 / 255}
		}
		switch kind {
		case stampAutumnBL:
			sc.radialGlow(0, h, 145, leaves[1], 0.14)
			sc.autumnLeaf(24, h-20, 14.5, 0.42, leaves[0], vein, 0.84)
			sc.autumnLeaf(45, h-11, 11.2, 1.12, leaves[1], vein, 0.80)
			sc.autumnLeaf(14, h-40, 10.2, -0.25, leaves[2], vein, 0.74)
			sc.autumnLeaf(60, h-20, 8.8, 0.75, leaves[3], vein, 0.68)
		case stampAutumnBR:
			sc.autumnLeaf(w-23, h-17, 11.5, -0.55, leaves[1], vein, 0.68)
			sc.autumnLeaf(w-40, h-11, 9.2, -1.1, leaves[0], vein, 0.58)
		case stampAutumnModalBL:
			sc.radialGlow(0, h, 100, leaves[1], 0.12)
			sc.autumnLeaf(24, h-17, 11.0, 0.48, leaves[0], vein, 0.80)
			sc.autumnLeaf(42, h-11, 8.8, 1.15, leaves[2], vein, 0.72)
		}

	case stampValentinesTR:
		rose := frostRGB{242.0 / 255, 162.0 / 255, 194.0 / 255}
		gold := frostRGB{244.0 / 255, 208.0 / 255, 186.0 / 255}
		if !dark {
			rose = frostRGB{188.0 / 255, 68.0 / 255, 118.0 / 255}
			gold = frostRGB{192.0 / 255, 114.0 / 255, 138.0 / 255}
		}
		sc.radialGlow(w, 0, 122, rose, 0.18)
		sc.quadStroke(w-74, 2, w-22, 6, w-3, 58, 0.95, 0.42, 0.42, gold, 20)
		sc.quadStroke(w-50, 2, w-14, 14, w-3, 40, 0.85, 0.36, 0.36, gold, 16)
		sc.miniHeart(w-19, 19, 4.4, rose, 0.72)
		sc.fourStar(w-35, 12, 3.0, gold, 0.68)

	case stampValentinesBL:
		rose := frostRGB{242.0 / 255, 162.0 / 255, 194.0 / 255}
		gold := frostRGB{244.0 / 255, 208.0 / 255, 186.0 / 255}
		if !dark {
			rose = frostRGB{188.0 / 255, 68.0 / 255, 118.0 / 255}
			gold = frostRGB{192.0 / 255, 114.0 / 255, 138.0 / 255}
		}
		sc.radialGlow(0, h, 92, rose, 0.14)
		sc.quadStroke(3, h-46, 12, h-12, 50, h-3, 0.9, 0.38, 0.38, gold, 16)

	case stampHalloweenWebTR, stampHalloweenWebSpiderTR:
		if dark {
			sc.radialGlow(w, 0, 138, frostRGB{156.0 / 255, 118.0 / 255, 224.0 / 255}, 0.15)
		} else {
			sc.radialGlow(w, 0, 138, frostRGB{130.0 / 255, 90.0 / 255, 196.0 / 255}, 0.13)
		}
		silk := frostRGB{224.0 / 255, 214.0 / 255, 248.0 / 255}
		silkA := float32(0.30)
		spCol := frostRGB{232.0 / 255, 224.0 / 255, 248.0 / 255}
		if !dark {
			silk = frostRGB{72.0 / 255, 54.0 / 255, 102.0 / 255}
			silkA = 0.25
			spCol = frostRGB{54.0 / 255, 38.0 / 255, 78.0 / 255}
		}
		size := float32(94)
		const rays = 6
		var angles [rays]float64
		for i := range rays {
			angles[i] = math.Pi*0.5 + float64(i)/float64(rays-1)*math.Pi*0.5
			rayLen := size * 0.94
			if i == 0 || i == rays-1 {
				rayLen = size * 1.04
			} else if i%2 == 1 {
				rayLen = size * 1.00
			}
			sc.segment(w, 0, w+float32(math.Cos(angles[i]))*rayLen, float32(math.Sin(angles[i]))*rayLen, 0.85, silkA*1.15, silkA*0.45, silk)
		}
		rings := []float32{0.22, 0.42, 0.64, 0.86}
		for ri, rf := range rings {
			r := size * rf
			wLine := float32(0.8)
			if ri == len(rings)-1 {
				wLine = 0.65
			}
			for i := range rays - 1 {
				x1, y1 := w+float32(math.Cos(angles[i]))*r, float32(math.Sin(angles[i]))*r
				x2, y2 := w+float32(math.Cos(angles[i+1]))*r, float32(math.Sin(angles[i+1]))*r
				midA := (angles[i] + angles[i+1]) * 0.5
				sag := r * 0.84
				mx, my := w+float32(math.Cos(midA))*sag, float32(math.Sin(midA))*sag
				sc.quadStroke(x1, y1, mx, my, x2, y2, wLine, silkA, silkA, silk, 10)
			}
		}
		if kind == stampHalloweenWebSpiderTR {
			sx, sy := w-size*0.30, size*0.52
			spy := sy + size*0.36
			sc.segment(sx, sy, sx, spy, 0.7, silkA, silkA, silk)
			sc.disc(sx, spy, 2.7, spCol, 0.74)
			sc.disc(sx, spy+3.2, 1.7, spCol, 0.74)
			for _, side := range []float32{-1, 1} {
				for k, dy := range []float32{-2.2, 0.2, 2.4} {
					sc.quadStroke(sx+side*1.5, spy+dy*0.5, sx+side*(5+float32(k)*0.5), spy+dy-1.5, sx+side*7.2, spy+dy+1.5, 0.75, 0.72, 0.62, spCol, 6)
				}
			}
		}

	case stampChristmasHollyTR:
		sc.pineHolly(w, 0, 0.94, dark, false)

	case stampChristmasHollyBL:
		sc.pineHolly(0, h, 0.86, dark, true)

	case stampNYEStarburstTR, stampNYEStarburstBL:
		isTR := kind == stampNYEStarburstTR
		reach := float32(128)
		scale := float32(1.0)
		seed := uint32(71)
		if !isTR {
			reach, scale, seed = 96, 0.76, 113
		}
		gold := frostRGB{238.0 / 255, 206.0 / 255, 134.0 / 255}
		silver := frostRGB{216.0 / 255, 224.0 / 255, 242.0 / 255}
		if !dark {
			gold = frostRGB{164.0 / 255, 118.0 / 255, 34.0 / 255}
			silver = frostRGB{104.0 / 255, 112.0 / 255, 148.0 / 255}
		}
		pt := func(u, v float32) (float32, float32) {
			if isTR {
				return w - u, v
			}
			return u, h - v
		}
		gx, gy := pt(0, 0)
		sc.radialGlow(gx, gy, reach*0.95, gold, 0.20)
		rng := mulberry32{state: seed}
		ox, oy := pt(14*scale, 14*scale)
		const rays = 15
		for i := range rays {
			a := float64(i) / float64(rays-1) * (math.Pi * 0.5)
			lenMul := float32(0.34 + 0.22 + rng.next()*0.12)
			if i%2 == 0 {
				lenMul += 0.22
			}
			ex, ey := pt(14*scale+float32(math.Cos(a))*reach*lenMul, 14*scale+float32(math.Sin(a))*reach*lenMul)
			col := gold
			if i%3 == 0 {
				col = silver
			}
			lw := float32(0.65)
			if i%2 == 0 {
				lw = 0.95
			}
			sc.segment(ox, oy, ex, ey, lw, 0.52, 0, col)
		}
		for i := range 6 {
			a := float64(rng.next()) * math.Pi * 0.48
			dist := 18*scale + rng.next()*reach*0.68
			sx, sy := pt(float32(math.Cos(a))*dist, float32(math.Sin(a))*dist)
			col := gold
			if i%2 == 1 {
				col = silver
			}
			sc.fourStar(sx, sy, 2.6+rng.next()*3.2, col, 0.78)
		}
		for range 65 {
			a := float64(rng.next()) * math.Pi * 0.5
			rN := float32(math.Pow(float64(rng.next()), 1.45))
			sx, sy := pt(float32(math.Cos(a))*rN*reach, float32(math.Sin(a))*rN*reach)
			col := gold
			if rng.next() >= 0.7 {
				col = silver
			}
			sc.disc(sx, sy, 0.5+rng.next()*0.65, col, (1-rN)*0.65)
		}
	}

	return sc.finalize(spec, id)
}

func (a *app) drawSeasonalStamp(canvas *gfx.Canvas, rect gfx.Rect, kind seasonalStampKind) {
	if rect.Width < 24 || rect.Height < 20 {
		return
	}
	spec := seasonalStampSpecs[kind]
	bmp := seasonalStamp(a.p.Dark, kind)
	scale := float32(seasonalStampScale)
	drawW := min(spec.logicalW, rect.Width*0.65)
	drawH := min(spec.logicalH, rect.Height*0.85)
	if drawW < 12 || drawH < 12 {
		return
	}
	srcW, srcH := drawW*scale, drawH*scale
	var src, dst gfx.Rect
	switch spec.corner {
	case cornerTopRight:
		src = gfx.Rect{X: float32(bmp.Width) - srcW, Y: 0, Width: srcW, Height: srcH}
		dst = gfx.Rect{X: rect.X + rect.Width - drawW, Y: rect.Y, Width: drawW, Height: drawH}
	case cornerBottomLeft:
		src = gfx.Rect{X: 0, Y: float32(bmp.Height) - srcH, Width: srcW, Height: srcH}
		dst = gfx.Rect{X: rect.X, Y: rect.Y + rect.Height - drawH, Width: drawW, Height: drawH}
	default:
		src = gfx.Rect{X: float32(bmp.Width) - srcW, Y: float32(bmp.Height) - srcH, Width: srcW, Height: srcH}
		dst = gfx.Rect{X: rect.X + rect.Width - drawW, Y: rect.Y + rect.Height - drawH, Width: drawW, Height: drawH}
	}
	canvas.DrawBitmapRegion(bmp, src, dst)
}

func drawRimHighlight(canvas *gfx.Canvas, rect gfx.Rect, x0Frac, x1Frac float32, from, to gfx.Color) {
	if rect.Width < 60 {
		return
	}
	x0 := rect.X + rect.Width*x0Frac
	x1 := rect.X + rect.Width*x1Frac
	w := x1 - x0
	if w < 16 {
		return
	}
	line := gfx.Rect{X: x0, Y: rect.Y + 0.5, Width: w, Height: 1.5}
	canvas.FillLinearGradient(line, gfx.LinearGradient{
		Start: gfx.Point{X: 0, Y: 0},
		End:   gfx.Point{X: w, Y: 0},
		From:  from,
		To:    to,
	})
}

// drawPanelTopDecor paints top-edge seasonal adornments on the unclipped outer
// wrapper of the main panel (snow cap for Winter Wonderland, string lights for Christmas).
func (a *app) drawPanelTopDecor(canvas *gfx.Canvas, rect gfx.Rect) {
	switch a.p.Style {
	case styleWinterWonderland:
		a.drawSnowCapRect(canvas, rect, a.p.CardRadius, 5.2, 1.4)
	case styleChristmas:
		a.drawChristmasLights(canvas, rect)
	}
}

// drawPanelInnerDecor paints the outer panel's non-duplicated seasonal touches.
// When the Library has a docked inspector, top-right motifs move to drawLibraryInnerDecor
// so they never get hidden behind the inspector or duplicated across both panes.
func (a *app) drawPanelInnerDecor(canvas *gfx.Canvas, rect gfx.Rect, dockedInspector bool) {
	switch a.p.Style {
	case styleWinterWonderland:
		a.drawFrostCorners(canvas, rect, frostPanel)
	case styleSakuraSpring:
		a.drawSeasonalStamp(canvas, rect, stampSakuraBL)
		if !dockedInspector {
			a.drawSeasonalStamp(canvas, rect, stampSakuraTR)
		}
	case styleSummerSolstice:
		if !dockedInspector {
			a.drawSummerTopDecor(canvas, rect, stampSummerTR)
		}
	case styleAutumnHarvest:
		a.drawSeasonalStamp(canvas, rect, stampAutumnBL)
		if !dockedInspector {
			a.drawSeasonalStamp(canvas, rect, stampAutumnBR)
		}
	case styleValentinesDay:
		a.drawSeasonalStamp(canvas, rect, stampValentinesBL)
		if !dockedInspector {
			a.drawSeasonalStamp(canvas, rect, stampValentinesTR)
		}
	case styleHalloween:
		if !dockedInspector {
			a.drawSeasonalStamp(canvas, rect, stampHalloweenWebSpiderTR)
		}
	case styleChristmas:
		a.drawSeasonalStamp(canvas, rect, stampChristmasHollyBL)
	case styleNewYearsEve:
		a.drawSeasonalStamp(canvas, rect, stampNYEStarburstBL)
		if !dockedInspector {
			a.drawNYETopDecor(canvas, rect)
		}
	}
}

// drawLibraryInnerDecor paints the single top-right motif on the Library column
// while a docked Inspector card occupies the right side of the main panel.
func (a *app) drawLibraryInnerDecor(canvas *gfx.Canvas, rect gfx.Rect) {
	switch a.p.Style {
	case styleSakuraSpring:
		a.drawSeasonalStamp(canvas, rect, stampSakuraTR)
	case styleSummerSolstice:
		a.drawSummerTopDecor(canvas, rect, stampSummerTR)
	case styleValentinesDay:
		a.drawSeasonalStamp(canvas, rect, stampValentinesTR)
	case styleHalloween:
		a.drawSeasonalStamp(canvas, rect, stampHalloweenWebSpiderTR)
	case styleNewYearsEve:
		a.drawNYETopDecor(canvas, rect)
	}
}

// drawModalDecor paints each seasonal theme's signature touch on floating dialogs.
func (a *app) drawModalDecor(canvas *gfx.Canvas, rect gfx.Rect) {
	switch a.p.Style {
	case styleWinterWonderland:
		a.drawFrostCorners(canvas, rect, frostModal)
		a.drawSnowCapRect(canvas, rect, a.p.DialogRadius, 5.0, 2.8)
	case styleSakuraSpring:
		a.drawSeasonalStamp(canvas, rect, stampSakuraModalTR)
		a.drawSeasonalStamp(canvas, rect, stampSakuraBL)
	case styleSummerSolstice:
		a.drawSummerTopDecor(canvas, rect, stampSummerModalTR)
	case styleAutumnHarvest:
		a.drawSeasonalStamp(canvas, rect, stampAutumnModalBL)
	case styleValentinesDay:
		a.drawSeasonalStamp(canvas, rect, stampValentinesTR)
		a.drawSeasonalStamp(canvas, rect, stampValentinesBL)
	case styleHalloween:
		a.drawSeasonalStamp(canvas, rect, stampHalloweenWebSpiderTR)
		glow := gfx.RGB24(0xf59e42).WithAlpha(0.24)
		if !a.p.Dark {
			glow = gfx.RGB24(0x9875d1).WithAlpha(0.28)
		}
		drawRimHighlight(canvas, rect, 0.08, 0.50, glow.WithAlpha(0), glow)
		drawRimHighlight(canvas, rect, 0.50, 0.92, glow, glow.WithAlpha(0))
	case styleChristmas:
		a.drawSeasonalStamp(canvas, rect, stampChristmasHollyTR)
		a.drawWarmSnowCapRect(canvas, rect, a.p.DialogRadius, 4.6, 3.4)
	case styleNewYearsEve:
		a.drawSeasonalStamp(canvas, rect, stampNYEStarburstBL)
		a.drawNYETopDecor(canvas, rect)
	}
}

func (a *app) drawSummerTopDecor(canvas *gfx.Canvas, rect gfx.Rect, stamp seasonalStampKind) {
	a.drawSeasonalStamp(canvas, rect, stamp)
	rim := gfx.RGB24(0xffd69e).WithAlpha(0.42)
	if !a.p.Dark {
		rim = gfx.RGB24(0xffffff).WithAlpha(0.82)
	}
	drawRimHighlight(canvas, rect, 0.20, 0.72, rim.WithAlpha(0), rim)
	drawRimHighlight(canvas, rect, 0.72, 0.96, rim, rim.WithAlpha(0))
}

func (a *app) drawNYETopDecor(canvas *gfx.Canvas, rect gfx.Rect) {
	a.drawSeasonalStamp(canvas, rect, stampNYEStarburstTR)
	gold := gfx.RGB24(0xe8cb86).WithAlpha(0.36)
	silver := gfx.RGB24(0xdae2f4).WithAlpha(0.40)
	if !a.p.Dark {
		gold = gfx.RGB24(0xb08024).WithAlpha(0.38)
		silver = gfx.RGB24(0x787eb2).WithAlpha(0.34)
	}
	drawRimHighlight(canvas, rect, 0.06, 0.42, gold.WithAlpha(0), gold)
	drawRimHighlight(canvas, rect, 0.42, 0.72, gold, silver)
	drawRimHighlight(canvas, rect, 0.72, 0.95, silver, silver.WithAlpha(0))
}

// drawWarmSnowCapRect reuses the cached snow-cap curve with Christmas candlelit cream tones.
func (a *app) drawWarmSnowCapRect(canvas *gfx.Canvas, rect gfx.Rect, radius, maxH float32, seed float64) {
	if rect.Width < 30 || rect.Height <= 0 || maxH <= 0 {
		return
	}
	effectiveRadius := min(radius, min(rect.Height/2, rect.Width/2))
	geom := buildSnowCapGeom(rect.Width, effectiveRadius, maxH, seed)
	if geom.capH <= 0 {
		return
	}
	topCol, botCol, edgeCol := gfx.RGB24(0xfcf6ea), gfx.RGB24(0xe5d6bd), gfx.RGB24(0xdac398).WithAlpha(0.35)
	if !a.p.Dark {
		topCol, botCol, edgeCol = gfx.RGB24(0xffffff), gfx.RGB24(0xf3ead9), gfx.RGB24(0x967e5a).WithAlpha(0.28)
	}
	bounds := gfx.Rect{X: rect.X, Y: rect.Y - maxH + 1, Width: rect.Width, Height: geom.capH}
	grad := gfx.LinearGradient{
		Start: gfx.Point{X: 0, Y: 0},
		End:   gfx.Point{X: 0, Y: maxH + geom.drop + 1},
		From:  topCol,
		To:    botCol,
	}
	canvas.DrawPath(geom.body, bounds, gfx.PathStyle{FillGradient: &grad})
	canvas.DrawPath(geom.edge, bounds, gfx.PathStyle{Stroke: edgeCol, StrokeWidth: 0.9, Cap: gfx.CapRound, Join: gfx.JoinRound})
}

var (
	christmasWireMu    sync.Mutex
	christmasWireCache = map[int]gfx.Path{}
)

func christmasWirePath(w, boxH, inset, topY, sagY float32, swags int) gfx.Path {
	key := int(math.Round(float64(w)))
	christmasWireMu.Lock()
	if cached, ok := christmasWireCache[key]; ok {
		christmasWireMu.Unlock()
		return cached
	}
	christmasWireMu.Unlock()

	swagW := (w - 2*inset) / float32(swags)
	var wire []gfx.PathCommand
	wire = append(wire, gfx.MoveTo(inset, topY))
	for s := range swags {
		sx := inset + float32(s)*swagW
		wire = append(wire, gfx.QuadTo(sx+swagW*0.5, sagY, sx+swagW, topY))
	}
	path := gfx.NewPath(w, boxH, wire...)

	christmasWireMu.Lock()
	if len(christmasWireCache) >= 32 {
		clear(christmasWireCache)
	}
	christmasWireCache[key] = path
	christmasWireMu.Unlock()
	return path
}

// drawChristmasLights drapes a delicate scalloped evergreen wire with warm glowing
// fairy bulbs along the top rim of the main panel.
func (a *app) drawChristmasLights(canvas *gfx.Canvas, rect gfx.Rect) {
	w := rect.Width
	if w < 80 {
		return
	}
	const inset = float32(20)
	span := w - 2*inset
	swags := max(3, int(math.Round(float64(span/145))))
	swagW := span / float32(swags)
	const (
		boxH     = float32(24)
		topY     = float32(7)
		sagY     = float32(15.5)
		bulbsPer = 4
	)

	wireCol := gfx.RGB24(0x3e6c56).WithAlpha(0.85)
	if !a.p.Dark {
		wireCol = gfx.RGB24(0x264e3a).WithAlpha(0.72)
	}
	bounds := gfx.Rect{X: rect.X, Y: rect.Y - topY, Width: w, Height: boxH}
	canvas.DrawPath(christmasWirePath(w, boxH, inset, topY, sagY, swags), bounds, gfx.PathStyle{
		Stroke:      wireCol,
		StrokeWidth: 1.3,
		Cap:         gfx.CapRound,
		Join:        gfx.JoinRound,
	})

	phase := 0.0
	if !a.prefs.ReduceMotion {
		phase = float64(a.particleTime) / float64(time.Second)
	}
	bulbColors := [4]gfx.Color{
		gfx.RGB24(0xf6d27a),
		gfx.RGB24(0xe86666),
		gfx.RGB24(0x65c493),
		gfx.RGB24(0xfff2d2),
	}
	haloScale := float32(1.0)
	if !a.p.Dark {
		haloScale = 0.65
	}
	idx := 0
	for s := range swags {
		sx := inset + float32(s)*swagW
		for b := range bulbsPer {
			u := (float32(b) + 0.5) / bulbsPer
			inv := 1 - u
			bx := bounds.X + sx + u*swagW
			by := bounds.Y + inv*inv*topY + 2*inv*u*sagY + u*u*topY + 2.6
			col := bulbColors[idx%len(bulbColors)]
			twinkle := float32(0.85)
			if !a.prefs.ReduceMotion {
				twinkle = float32(0.62 + 0.38*math.Sin(phase*2.2+float64(idx)*1.4))
			}
			// Soft concentric warm halo
			canvas.Rounded(gfx.Rect{X: bx - 9, Y: by - 9, Width: 18, Height: 18}, 9, col.WithAlpha(0.11*twinkle*haloScale))
			canvas.Rounded(gfx.Rect{X: bx - 5.5, Y: by - 5.5, Width: 11, Height: 11}, 5.5, col.WithAlpha(0.24*twinkle*haloScale))
			// Bulb capsule + specular pinpoint
			canvas.Rounded(gfx.Rect{X: bx - 2.3, Y: by - 3.0, Width: 4.6, Height: 6.0}, 2.3, col.WithAlpha(twinkle))
			canvas.Rounded(gfx.Rect{X: bx - 1.2, Y: by - 1.9, Width: 1.8, Height: 1.8}, 0.9, gfx.RGB24(0xffffff).WithAlpha(0.75*twinkle))
			idx++
		}
	}
}

var (
	stylePreviewPathsOnce sync.Once
	previewWinterFrost    gfx.Path
	previewHalloweenWeb   gfx.Path

	previewSnowCapMu    sync.Mutex
	previewSnowCapCache = map[int]gfx.Path{}
)

func getStylePreviewPaths() (winterFrost, halloweenWeb gfx.Path) {
	stylePreviewPathsOnce.Do(func() {
		previewWinterFrost = gfx.NewPath(18, 18,
			gfx.MoveTo(17, 1), gfx.LineTo(9, 9),
			gfx.MoveTo(13, 1), gfx.LineTo(6, 5),
			gfx.MoveTo(17, 6), gfx.LineTo(12, 13),
		)
		previewHalloweenWeb = gfx.NewPath(18, 18,
			gfx.MoveTo(18, 0), gfx.LineTo(3, 15),
			gfx.MoveTo(18, 0), gfx.LineTo(9, 17),
			gfx.MoveTo(18, 0), gfx.LineTo(1, 8),
			gfx.MoveTo(8, 0), gfx.QuadTo(12, 6, 18, 10),
		)
	})
	return previewWinterFrost, previewHalloweenWeb
}

func previewSnowCapPath(w float32) gfx.Path {
	key := int(math.Round(float64(w)))
	previewSnowCapMu.Lock()
	if cached, ok := previewSnowCapCache[key]; ok {
		previewSnowCapMu.Unlock()
		return cached
	}
	previewSnowCapMu.Unlock()

	p := gfx.NewPath(w, 3.2,
		gfx.MoveTo(1.5, 3.2), gfx.QuadTo(w*0.35, 0.2, w*0.65, 1.0),
		gfx.QuadTo(w*0.85, 0.3, w-1.5, 3.2), gfx.ClosePath(),
	)
	previewSnowCapMu.Lock()
	if len(previewSnowCapCache) >= 32 {
		clear(previewSnowCapCache)
	}
	previewSnowCapCache[key] = p
	previewSnowCapMu.Unlock()
	return p
}

// drawStylePreviewAccent adds a miniature seasonal hint to the Settings style preview tile.
func drawStylePreviewAccent(canvas *gfx.Canvas, rect gfx.Rect, style ThemeStyle, dark bool) {
	if rect.Width < 30 || rect.Height < 20 {
		return
	}
	switch style {
	case styleWinterWonderland:
		topCol, botCol := gfx.RGB24(0xf1f6ff), gfx.RGB24(0xc9dcf9)
		frostCol := gfx.RGB24(0xd2e6ff).WithAlpha(0.45)
		if !dark {
			topCol, botCol = gfx.RGB24(0xffffff), gfx.RGB24(0xeaf2fd)
			frostCol = gfx.RGB24(0x608ed0).WithAlpha(0.42)
		}
		capRect := gfx.Rect{X: rect.X + 4, Y: rect.Y - 2, Width: max(0, rect.Width-8), Height: 3.2}
		grad := gfx.LinearGradient{Start: gfx.Point{X: 0, Y: 0}, End: gfx.Point{X: 0, Y: 3.2}, From: topCol, To: botCol}
		canvas.DrawPath(previewSnowCapPath(capRect.Width), capRect, gfx.PathStyle{FillGradient: &grad})
		winterFrost, _ := getStylePreviewPaths()
		tr := gfx.Rect{X: rect.X + rect.Width - 18, Y: rect.Y, Width: 18, Height: 18}
		canvas.DrawPath(winterFrost, tr, gfx.PathStyle{Stroke: frostCol, StrokeWidth: 0.9, Cap: gfx.CapRound})
	case styleSakuraSpring:
		blossom := gfx.RGB24(0xf2a7be).WithAlpha(0.85)
		if !dark {
			blossom = gfx.RGB24(0xd4678f).WithAlpha(0.82)
		}
		canvas.Rounded(gfx.Rect{X: rect.X + rect.Width - 13, Y: rect.Y + 4, Width: 5, Height: 5}, 2.5, blossom)
		canvas.Rounded(gfx.Rect{X: rect.X + rect.Width - 20, Y: rect.Y + 7, Width: 3.6, Height: 3.6}, 1.8, blossom.WithAlpha(0.65))
	case styleSummerSolstice:
		rim := gfx.RGB24(0xffd69e).WithAlpha(0.65)
		if !dark {
			rim = gfx.RGB24(0xffffff).WithAlpha(0.9)
		}
		drawRimHighlight(canvas, rect, 0.25, 0.92, rim.WithAlpha(0), rim)
	case styleAutumnHarvest:
		canvas.Rounded(gfx.Rect{X: rect.X + 4, Y: rect.Y + rect.Height - 9, Width: 5, Height: 5}, 2.5, gfx.RGB24(0xd47d44).WithAlpha(0.85))
		canvas.Rounded(gfx.Rect{X: rect.X + 10, Y: rect.Y + rect.Height - 7, Width: 4, Height: 4}, 2, gfx.RGB24(0xe5b567).WithAlpha(0.80))
	case styleValentinesDay:
		rose := gfx.RGB24(0xf2a2c2).WithAlpha(0.75)
		if !dark {
			rose = gfx.RGB24(0xbc4476).WithAlpha(0.72)
		}
		canvas.DrawPath(getParticlePaths().heart, gfx.Rect{X: rect.X + rect.Width - 14, Y: rect.Y + 3, Width: 9, Height: 9}, gfx.PathStyle{Fill: rose})
	case styleHalloween:
		web := gfx.RGB24(0xdcd2f5).WithAlpha(0.45)
		if !dark {
			web = gfx.RGB24(0x483666).WithAlpha(0.40)
		}
		_, halloweenWeb := getStylePreviewPaths()
		tr := gfx.Rect{X: rect.X + rect.Width - 18, Y: rect.Y, Width: 18, Height: 18}
		canvas.DrawPath(halloweenWeb, tr, gfx.PathStyle{Stroke: web, StrokeWidth: 0.85, Cap: gfx.CapRound})
	case styleChristmas:
		bulbs := [4]gfx.Color{gfx.RGB24(0xf6d27a), gfx.RGB24(0xe86666), gfx.RGB24(0x65c493), gfx.RGB24(0xfff2d2)}
		for i := range 4 {
			bx := rect.X + 10 + float32(i)*((rect.Width-20)/3)
			canvas.Rounded(gfx.Rect{X: bx - 1.5, Y: rect.Y + 1, Width: 3, Height: 3}, 1.5, bulbs[i])
		}
	case styleNewYearsEve:
		gold := gfx.RGB24(0xe8cb86).WithAlpha(0.88)
		if !dark {
			gold = gfx.RGB24(0xa47622).WithAlpha(0.85)
		}
		canvas.DrawPath(getParticlePaths().star, gfx.Rect{X: rect.X + rect.Width - 15, Y: rect.Y + 3, Width: 10, Height: 10}, gfx.PathStyle{Fill: gold})
	}
}

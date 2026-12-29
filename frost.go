package main

import (
	"math"
	"sync"

	"github.com/vivaui/viva/gfx"
)

type frostKind uint8

const (
	frostPanel frostKind = iota
	frostCard
	frostModal
	frostSearch
	frostKindCount
)

type frostCorner uint8

const (
	frostCornerTR frostCorner = iota
	frostCornerBL
)

const (
	frostStampScale   = 2
	frostBitmapIDBase = uint64(1_000_000)
)

type frostSpec struct {
	logicalW float32
	logicalH float32
	radius   float32
	strength float32
	compact  bool
	seed     uint32
}

var frostSpecs = [frostKindCount]frostSpec{
	frostPanel:  {logicalW: 140, logicalH: 120, radius: 18, strength: 0.50, seed: 17},
	frostCard:   {logicalW: 136, logicalH: 116, radius: 18, strength: 1.00, seed: 42},
	frostModal:  {logicalW: 136, logicalH: 116, radius: 22, strength: 1.05, seed: 77},
	frostSearch: {logicalW: 64, logicalH: 34, radius: 10, strength: 0.90, compact: true, seed: 63},
}

var (
	frostDarkOnce  sync.Once
	frostLightOnce sync.Once
	frostDarkSet   [frostKindCount][2]gfx.Bitmap
	frostLightSet  [frostKindCount][2]gfx.Bitmap
)

func (a *app) winterFrost() bool { return a.p.Style == styleWinterWonderland }

func frostStamps(dark bool, kind frostKind) [2]gfx.Bitmap {
	if dark {
		frostDarkOnce.Do(func() { buildFrostSet(true, &frostDarkSet) })
		return frostDarkSet[kind]
	}
	frostLightOnce.Do(func() { buildFrostSet(false, &frostLightSet) })
	return frostLightSet[kind]
}

func buildFrostSet(dark bool, dst *[frostKindCount][2]gfx.Bitmap) {
	modeOffset := uint64(0)
	if dark {
		modeOffset = uint64(frostKindCount) * 2
	}
	for kind := range frostKindCount {
		spec := frostSpecs[kind]
		baseID := frostBitmapIDBase + modeOffset + uint64(kind)*2
		dst[kind][frostCornerTR] = buildFrostStamp(dark, spec, frostCornerTR, baseID)
		dst[kind][frostCornerBL] = buildFrostStamp(dark, spec, frostCornerBL, baseID+1)
	}
}

// mulberry32 is a deterministic PRNG so frost crystals stay stable across runs.
type mulberry32 struct{ state uint32 }

func (r *mulberry32) next() float32 {
	r.state += 0x6d2b79f5
	t := r.state
	t = (t ^ (t >> 15)) * (t | 1)
	t ^= t + (t^(t>>7))*(t|61)
	return float32(t^(t>>14)) / 4294967296.0
}

type frostRGB struct{ r, g, b float32 }

func blendOver(buf []float32, idx int, col frostRGB, alpha float32) {
	if alpha <= 0 {
		return
	}
	if alpha > 1 {
		alpha = 1
	}
	inv := 1 - alpha
	buf[idx+0] = col.r*alpha + buf[idx+0]*inv
	buf[idx+1] = col.g*alpha + buf[idx+1]*inv
	buf[idx+2] = col.b*alpha + buf[idx+2]*inv
	buf[idx+3] = alpha + buf[idx+3]*inv
}

// buildFrostStamp synthesizes one corner hoarfrost texture at 2x resolution as
// premultiplied BGRA with the rounded-corner mask baked into alpha.
func buildFrostStamp(dark bool, spec frostSpec, corner frostCorner, id uint64) gfx.Bitmap {
	scale := float32(frostStampScale)
	w := int(spec.logicalW * scale)
	h := int(spec.logicalH * scale)
	buf := make([]float32, w*h*4) // premultiplied linear-ish float RGBA in canonical (u,v) corner coords

	cornerScale := float32(1.0)
	cornerIdx := uint32(0)
	if corner == frostCornerBL {
		cornerScale = 0.76
		cornerIdx = 1
	}
	reachU := spec.logicalW * cornerScale * scale
	reachV := spec.logicalH * cornerScale * scale
	strength := spec.strength
	radPx := spec.radius * scale

	needleCol := frostRGB{228.0 / 255, 240.0 / 255, 1.0}
	speckCol := frostRGB{236.0 / 255, 245.0 / 255, 1.0}
	mistCol := frostRGB{188.0 / 255, 214.0 / 255, 252.0 / 255}
	rimCol := frostRGB{220.0 / 255, 236.0 / 255, 1.0}
	mistBase := float32(0.21) * strength
	if !dark {
		needleCol = frostRGB{96.0 / 255, 142.0 / 255, 208.0 / 255}
		speckCol = frostRGB{1.0, 1.0, 1.0}
		mistCol = frostRGB{152.0 / 255, 192.0 / 255, 242.0 / 255}
		rimCol = frostRGB{120.0 / 255, 164.0 / 255, 224.0 / 255}
		mistBase = 0.24 * strength
	}

	// 1. Soft frosty corner mist radial gradient.
	mistR := max(reachU, reachV) * 0.92
	for v := range h {
		fv := float32(v) + 0.5
		for u := range w {
			fu := float32(u) + 0.5
			t := float32(math.Hypot(float64(fu), float64(fv))) / mistR
			if t >= 1 {
				continue
			}
			var falloff float32
			switch {
			case t < 0.38:
				falloff = 1 - (t/0.38)*0.55
			case t < 0.75:
				falloff = 0.45 - ((t-0.38)/0.37)*0.35
			default:
				falloff = 0.10 * (1 - (t-0.75)/0.25)
			}
			blendOver(buf, (v*w+u)*4, mistCol, mistBase*falloff)
		}
	}

	drawSegment := func(x0, y0, x1, y1, widthPx, a0, a1 float32, col frostRGB) {
		dx, dy := x1-x0, y1-y0
		segLenSq := dx*dx + dy*dy
		if segLenSq < 1e-4 {
			return
		}
		halfW := widthPx * 0.5
		pad := halfW + 1.2
		minX := max(0, int(math.Floor(float64(min(x0, x1)-pad))))
		maxX := min(w-1, int(math.Ceil(float64(max(x0, x1)+pad))))
		minY := max(0, int(math.Floor(float64(min(y0, y1)-pad))))
		maxY := min(h-1, int(math.Ceil(float64(max(y0, y1)+pad))))
		for py := minY; py <= maxY; py++ {
			fy := float32(py) + 0.5
			for px := minX; px <= maxX; px++ {
				fx := float32(px) + 0.5
				proj := ((fx-x0)*dx + (fy-y0)*dy) / segLenSq
				if proj < 0 {
					proj = 0
				} else if proj > 1 {
					proj = 1
				}
				cx, cy := x0+dx*proj, y0+dy*proj
				dist := float32(math.Hypot(float64(fx-cx), float64(fy-cy)))
				cov := clamp01(halfW + 0.75 - dist)
				if cov <= 0 {
					continue
				}
				alpha := (a0 + (a1-a0)*proj) * cov
				blendOver(buf, (py*w+px)*4, col, alpha)
			}
		}
	}

	rng := mulberry32{state: spec.seed*997 + cornerIdx*313 + 1}

	// 2. Feathery dendritic frost needles branching at ~60 degrees.
	needleCount := int(math.Round(float64(18 * cornerScale)))
	if spec.compact {
		needleCount = int(math.Round(float64(11 * cornerScale)))
	}
	for range needleCount {
		onTop := rng.next() > 0.45
		t := float32(math.Pow(float64(rng.next()), 1.65))
		var sx, sy float32
		if onTop {
			sx, sy = t*reachU*0.78, rng.next()*3*scale
		} else {
			sx, sy = rng.next()*3*scale, t*reachV*0.75
		}
		distFactor := 1 - min(float32(1), float32(math.Hypot(float64(sx/reachU), float64(sy/reachV))))
		length := (14 + rng.next()*38) * scale * cornerScale * (0.45 + 0.55*distFactor)
		if spec.compact {
			length *= 0.52
		}
		var angle float64
		if onTop {
			angle = math.Pi*0.22 + float64(rng.next())*math.Pi*0.56
		} else {
			angle = math.Pi*0.06 + float64(rng.next())*math.Pi*0.44
		}
		ex := sx + float32(math.Cos(angle))*length
		ey := sy + float32(math.Sin(angle))*length
		lineAlpha := (0.14 + rng.next()*0.30) * distFactor * strength
		lineWidth := (0.55 + rng.next()*0.65) * scale
		drawSegment(sx, sy, ex, ey, lineWidth, min(float32(0.68), lineAlpha*1.35), 0, needleCol)

		branches := 2 + int(rng.next()*3)
		for b := range branches {
			frac := 0.22 + (float32(b)/float32(branches))*0.58
			bx, by := sx+(ex-sx)*frac, sy+(ey-sy)*frac
			side := float64(1)
			if b%2 == 1 {
				side = -1
			}
			bAngle := angle + side*(0.85+float64(rng.next())*0.32)
			bLen := length * (0.22 + rng.next()*0.26) * (1 - frac*0.5)
			drawSegment(bx, by, bx+float32(math.Cos(bAngle))*bLen, by+float32(math.Sin(bAngle))*bLen,
				0.5*scale, lineAlpha*0.68, 0, needleCol)
		}
	}

	// 3. Fine crystalline rime stippling tightly hugging the corner & rims.
	speckCount := int(math.Round(float64(235 * cornerScale)))
	if spec.compact {
		speckCount = int(math.Round(float64(115 * cornerScale)))
	}
	for range speckCount {
		var fx, fy, falloff float32
		if rng.next() < 0.65 {
			ang := float64(rng.next()) * math.Pi * 0.5
			rNorm := float32(math.Pow(float64(rng.next()), 1.55))
			fx = float32(math.Cos(ang)) * rNorm * reachU
			fy = float32(math.Sin(ang)) * rNorm * reachV
			falloff = float32(math.Pow(float64(1-rNorm), 1.45))
		} else {
			alongU := rng.next() > 0.48
			u := float32(math.Pow(float64(rng.next()), 1.35))
			v := float32(math.Pow(float64(rng.next()), 2.4))
			if alongU {
				fx, fy = u*reachU*1.02, v*reachV*0.30
			} else {
				fx, fy = v*reachU*0.34, u*reachV*0.95
			}
			falloff = (1 - u) * (1 - v)
		}
		alpha := min(float32(0.85), (0.14+rng.next()*0.56)*falloff*strength)
		if alpha < 0.03 {
			continue
		}
		radius := (0.45 + rng.next()*0.62) * scale
		col := speckCol
		if !dark && rng.next() < 0.52 {
			col = needleCol
		}
		minX := max(0, int(math.Floor(float64(fx-radius-0.5))))
		maxX := min(w-1, int(math.Ceil(float64(fx+radius+0.5))))
		minY := max(0, int(math.Floor(float64(fy-radius-0.5))))
		maxY := min(h-1, int(math.Ceil(float64(fy+radius+0.5))))
		for py := minY; py <= maxY; py++ {
			dy := float32(py) + 0.5 - fy
			for px := minX; px <= maxX; px++ {
				dx := float32(px) + 0.5 - fx
				cov := clamp01(radius + 0.5 - float32(math.Hypot(float64(dx), float64(dy))))
				if cov > 0 {
					blendOver(buf, (py*w+px)*4, col, alpha*cov)
				}
			}
		}
	}

	// 4. Crisp frosted corner arc specular glint fading cleanly along straight edges.
	rimReach := radPx + 24*scale*cornerScale
	rimWidth := 1.35 * scale
	for v := range h {
		fv := float32(v) + 0.5
		if fv > rimReach {
			break
		}
		for u := range w {
			fu := float32(u) + 0.5
			if fu > rimReach {
				break
			}
			distFromEdge := cornerInnerDistance(fu, fv, radPx)
			if distFromEdge < 0 || distFromEdge > rimWidth+1 {
				continue
			}
			radial := float32(math.Hypot(float64(fu), float64(fv))) / rimReach
			if radial >= 1 {
				continue
			}
			cov := clamp01(1 - float32(math.Abs(float64(distFromEdge-rimWidth*0.45)))/(rimWidth*0.65))
			rimAlpha := 0.50 * (1 - radial) * (1 - radial) * min(float32(1.2), strength) * cov
			blendOver(buf, (v*w+u)*4, rimCol, rimAlpha)
		}
	}

	// Map canonical (u,v) into destination bitmap pixels with exact rounded-corner
	// clip and smooth inner-edge fade so stamps never show a rectangular seam.
	pix := make([]byte, w*h*4)
	fadeUStart, fadeVStart := float32(w)*0.82, float32(h)*0.82
	for v := range h {
		fv := float32(v) + 0.5
		fadeV := float32(1)
		if fv > fadeVStart {
			t := clamp01((fv - fadeVStart) / (float32(h) - fadeVStart))
			fadeV = 1 - t*t*(3-2*t)
		}
		for u := range w {
			fu := float32(u) + 0.5
			fadeU := float32(1)
			if fu > fadeUStart {
				t := clamp01((fu - fadeUStart) / (float32(w) - fadeUStart))
				fadeU = 1 - t*t*(3-2*t)
			}
			edgeDist := cornerInnerDistance(fu, fv, radPx)
			cornerMask := clamp01(edgeDist + 0.5)
			mask := cornerMask * fadeU * fadeV
			if mask <= 0 {
				continue
			}
			srcIdx := (v*w + u) * 4
			a := clamp01(buf[srcIdx+3] * mask)
			if a <= 0 {
				continue
			}
			// buf[0..2] are already premultiplied; scale by mask to keep premultiplied BGRA.
			pr := clamp01(buf[srcIdx+0] * mask)
			pg := clamp01(buf[srcIdx+1] * mask)
			pb := clamp01(buf[srcIdx+2] * mask)

			var bx, by int
			if corner == frostCornerTR {
				bx, by = w-1-u, v
			} else {
				bx, by = u, h-1-v
			}
			dstIdx := (by*w + bx) * 4
			ba := uint8(math.Round(float64(a * 255)))
			br := min(ba, uint8(math.Round(float64(pr*255))))
			bg := min(ba, uint8(math.Round(float64(pg*255))))
			bb := min(ba, uint8(math.Round(float64(pb*255))))
			pix[dstIdx+0] = bb
			pix[dstIdx+1] = bg
			pix[dstIdx+2] = br
			pix[dstIdx+3] = ba
		}
	}

	return gfx.Bitmap{Pix: pix, Width: w, Height: h, Stride: w * 4, ID: id, Version: 1}
}

// cornerInnerDistance returns signed distance inward from a rounded corner's boundary
// (positive inside the rounded rectangle, negative outside the corner arc).
func cornerInnerDistance(u, v, radius float32) float32 {
	if u < radius && v < radius {
		return radius - float32(math.Hypot(float64(radius-u), float64(radius-v)))
	}
	return min(u, v)
}

// drawFrostCorners stamps cached top-right and bottom-left hoarfrost onto rect.
func (a *app) drawFrostCorners(canvas *gfx.Canvas, rect gfx.Rect, kind frostKind) {
	if !a.winterFrost() || rect.Width < 24 || rect.Height < 16 {
		return
	}
	spec := frostSpecs[kind]
	stamps := frostStamps(a.p.Dark, kind)
	scale := float32(frostStampScale)

	drawW := min(spec.logicalW, rect.Width*0.52)
	drawH := min(spec.logicalH, rect.Height*0.85)
	if drawW < 10 || drawH < 10 {
		return
	}
	srcW, srcH := drawW*scale, drawH*scale

	// Top-right corner: sample from the top-right region of the TR bitmap.
	tr := stamps[frostCornerTR]
	trSrc := gfx.Rect{X: float32(tr.Width) - srcW, Y: 0, Width: srcW, Height: srcH}
	trDst := gfx.Rect{X: rect.X + rect.Width - drawW, Y: rect.Y, Width: drawW, Height: drawH}
	canvas.DrawBitmapRegion(tr, trSrc, trDst)

	// Bottom-left corner: sample from the bottom-left region of the BL bitmap.
	bl := stamps[frostCornerBL]
	blSrc := gfx.Rect{X: 0, Y: float32(bl.Height) - srcH, Width: srcW, Height: srcH}
	blDst := gfx.Rect{X: rect.X, Y: rect.Y + rect.Height - drawH, Width: drawW, Height: drawH}
	canvas.DrawBitmapRegion(bl, blSrc, blDst)
}

type snowCapKey struct {
	width   int
	radius  int
	maxH    int
	seedKey int
}

type snowCapGeom struct {
	body     gfx.Path
	edge     gfx.Path
	crest    gfx.Path
	hasCrest bool
	capH     float32
	drop     float32
}

var (
	snowCapMu    sync.Mutex
	snowCapCache = map[snowCapKey]snowCapGeom{}
)

func buildSnowCapGeom(w, radius, maxH float32, seed float64) snowCapGeom {
	key := snowCapKey{
		width:   int(math.Round(float64(w))),
		radius:  int(math.Round(float64(radius * 2))),
		maxH:    int(math.Round(float64(maxH * 10))),
		seedKey: int(math.Round(seed * 10)),
	}
	snowCapMu.Lock()
	if cached, ok := snowCapCache[key]; ok {
		snowCapMu.Unlock()
		return cached
	}
	snowCapMu.Unlock()

	inset := max(float32(5), radius*0.52)
	xStart, xEnd := inset, w-inset
	if xEnd <= xStart+8 {
		return snowCapGeom{}
	}
	baseY := maxH
	span := xEnd - xStart
	taperLen := min(float32(28), span*0.22)

	edgeY := func(x float32) float32 {
		if x < radius {
			dx := radius - x
			return baseY + radius - float32(math.Sqrt(max(0, float64(radius*radius-dx*dx))))
		}
		if x > w-radius {
			dx := x - (w - radius)
			return baseY + radius - float32(math.Sqrt(max(0, float64(radius*radius-dx*dx))))
		}
		return baseY
	}
	crestY := func(x float32) float32 {
		dl := min(float32(1), (x-xStart)/taperLen)
		dr := min(float32(1), (xEnd-x)/taperLen)
		edge := min(dl, dr)
		smooth := edge * edge * (3 - 2*edge)
		fx := float64(x)
		wave := float32(0.66 +
			0.16*math.Sin(fx*0.029+seed) +
			0.11*math.Sin(fx*0.071+seed*2.3) +
			0.07*math.Cos(fx*0.145+seed*4.1) +
			0.04*math.Sin(fx*0.27+seed*5.7))
		if wave < 0.2 {
			wave = 0.2
		}
		return edgeY(x) - maxH*smooth*wave
	}

	drop := edgeY(xStart) - baseY
	capH := baseY + drop + 2.5
	step := max(float32(3), span/96)

	var body []gfx.PathCommand
	body = append(body, gfx.MoveTo(xStart, edgeY(xStart)+0.8))
	for x := xStart + 2; x < xEnd; x += step {
		body = append(body, gfx.LineTo(x, crestY(x)))
	}
	body = append(body, gfx.LineTo(xEnd, edgeY(xEnd)+0.8))
	for x := xEnd; x > xStart; x -= step {
		body = append(body, gfx.LineTo(x, edgeY(x)+1.0))
	}
	body = append(body, gfx.LineTo(xStart, edgeY(xStart)+1.0), gfx.ClosePath())

	var edgeCmds []gfx.PathCommand
	edgeCmds = append(edgeCmds, gfx.MoveTo(xStart, edgeY(xStart)+0.85))
	for x := xStart + step; x < xEnd; x += step {
		edgeCmds = append(edgeCmds, gfx.LineTo(x, edgeY(x)+0.85))
	}
	edgeCmds = append(edgeCmds, gfx.LineTo(xEnd, edgeY(xEnd)+0.85))

	var crestCmds []gfx.PathCommand
	if xEnd-xStart > 14 {
		crestCmds = append(crestCmds, gfx.MoveTo(xStart+6, crestY(xStart+6)+0.6))
		for x := xStart + 6 + step; x < xEnd-6; x += step {
			crestCmds = append(crestCmds, gfx.LineTo(x, crestY(x)+0.6))
		}
		crestCmds = append(crestCmds, gfx.LineTo(xEnd-6, crestY(xEnd-6)+0.6))
	}

	geom := snowCapGeom{
		body:     gfx.NewPath(w, capH, body...),
		edge:     gfx.NewPath(w, capH, edgeCmds...),
		crest:    gfx.NewPath(w, capH, crestCmds...),
		hasCrest: len(crestCmds) > 0,
		capH:     capH,
		drop:     drop,
	}

	snowCapMu.Lock()
	if len(snowCapCache) >= 64 {
		clear(snowCapCache)
	}
	snowCapCache[key] = geom
	snowCapMu.Unlock()
	return geom
}

// drawSnowCapRect paints an organic undulating snow drift resting along the top
// rim of rect and tapering cleanly around its rounded corner shoulders.
func (a *app) drawSnowCapRect(canvas *gfx.Canvas, rect gfx.Rect, radius, maxH float32, seed float64) {
	if !a.winterFrost() || rect.Width < 30 || rect.Height <= 0 || maxH <= 0 {
		return
	}
	effectiveRadius := min(radius, min(rect.Height/2, rect.Width/2))
	geom := buildSnowCapGeom(rect.Width, effectiveRadius, maxH, seed)
	if geom.capH <= 0 {
		return
	}

	topCol, botCol, edgeCol := gfx.RGB24(0xf1f6ff), gfx.RGB24(0xc9dcf9), gfx.RGB24(0x82a8e0).WithAlpha(0.35)
	if !a.p.Dark {
		topCol, botCol, edgeCol = gfx.RGB24(0xffffff), gfx.RGB24(0xeaf2fd), gfx.RGB24(0x6892ca).WithAlpha(0.34)
	}

	bounds := gfx.Rect{X: rect.X, Y: rect.Y - maxH + 1, Width: rect.Width, Height: geom.capH}
	grad := gfx.LinearGradient{
		Start: gfx.Point{X: 0, Y: 0},
		End:   gfx.Point{X: 0, Y: maxH + geom.drop + 1},
		From:  topCol,
		To:    botCol,
	}
	canvas.DrawPath(geom.body, bounds, gfx.PathStyle{FillGradient: &grad})
	canvas.DrawPath(geom.edge, bounds, gfx.PathStyle{Stroke: edgeCol, StrokeWidth: 1, Cap: gfx.CapRound, Join: gfx.JoinRound})
	if a.p.Dark && geom.hasCrest {
		canvas.DrawPath(geom.crest, bounds, gfx.PathStyle{
			Stroke:      gfx.RGB24(0xffffff).WithAlpha(0.45),
			StrokeWidth: 0.75,
			Cap:         gfx.CapRound,
			Join:        gfx.JoinRound,
		})
	}
}

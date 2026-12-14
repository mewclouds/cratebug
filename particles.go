package main

import (
	"math"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// Particle shapes a seasonal style can set on its palette.
const (
	particleNone = iota
	particleSnow
	particlePetals
	particleLeaves
	particleBubbles
	particleHearts
	particleGhosts
	particleSparkles
)

func snowHash(seed float64) float32 {
	value := math.Sin(seed*12.9898) * 43758.5453
	return float32(value - math.Floor(value))
}

func positiveMod(value, modulus float64) float64 {
	result := math.Mod(value, modulus)
	if result < 0 {
		result += modulus
	}
	return result
}

// particles drifts the seasonal effect over the page. It rides the drag
// band, so dialogs and menus still paint above it.
func (a *app) particles(c ui.C) {
	if a.p.ParticleShape == particleNone || len(a.p.Particles) == 0 {
		return
	}
	if !a.prefs.ReduceMotion {
		c.Canvas().RequestFrame()
	}
	ui.Overlay(c, ui.OverlaySpec{Band: ui.LayerDrag, Bounds: c.Bounds()}).Children(func() {
		ui.Slot(c).Fill().Draw(func(d *ui.DrawContext) {
			width, height := float64(d.Rect.Width), float64(d.Rect.Height)
			if width <= 0 || height <= 0 {
				return
			}
			seconds := 0.0
			if !a.prefs.ReduceMotion {
				seconds = float64(d.Canvas.Now()) / float64(time.Second)
			}
			count, speedMin, speedMax, driftAmp := particleMotion(a.p.ParticleShape)
			track := height + 24
			for i := range count {
				f := float64(i)
				color := a.p.Particles[i%len(a.p.Particles)]
				alpha := 0.35 + snowHash(f*6.3+6)*0.55
				speed := speedMin + snowHash(f*7.1+2)*(speedMax-speedMin)
				var x, y float64
				if a.p.ParticleShape == particleGhosts {
					x = float64(snowHash(f*3.7+1)) * width
					x += math.Sin(seconds*0.4+f*1.3) * float64(driftAmp)
					y = float64(snowHash(f*5.3+3))*height + math.Sin(seconds*0.7+f*2.1)*12
				} else {
					fall := positiveMod(float64(snowHash(f*5.3+3))*track+seconds*float64(speed), track) - 12
					if a.p.ParticleShape == particleBubbles {
						fall = positiveMod(float64(snowHash(f*5.3+3))*track-seconds*float64(speed), track) - 12
					}
					drift := math.Sin(seconds*0.9+f*1.7) * float64(driftAmp*(0.4+snowHash(f*9.4+4)))
					x = positiveMod(float64(snowHash(f*3.7+1))*width+drift, width)
					y = fall
				}
				size := particleSize(a.p.ParticleShape, f)
				rect := gfx.Rect{
					X: d.Rect.X + float32(x) - size/2, Y: d.Rect.Y + float32(y) - size/2,
					Width: size, Height: size,
				}
				drawParticle(d, a.p.ParticleShape, rect, color.WithAlpha(alpha), f, seconds)
			}
		})
	})
}

func particleMotion(shape int) (count int, speedMin, speedMax, drift float32) {
	switch shape {
	case particleSnow:
		return 42, 14, 40, 7
	case particlePetals:
		return 30, 10, 26, 12
	case particleLeaves:
		return 26, 16, 38, 10
	case particleBubbles:
		return 22, 8, 20, 5
	case particleHearts:
		return 20, 10, 24, 6
	case particleGhosts:
		return 14, 0, 0, 10
	case particleSparkles:
		return 34, 20, 46, 4
	}
	return 0, 0, 0, 0
}

func particleSize(shape int, f float64) float32 {
	switch shape {
	case particleSnow:
		return 2.2 + snowHash(f*4.9+5)*3.4
	case particlePetals:
		return 5 + snowHash(f*4.9+5)*4
	case particleLeaves:
		return 6 + snowHash(f*4.9+5)*4
	case particleBubbles:
		return 4 + snowHash(f*4.9+5)*7
	case particleHearts:
		return 9 + snowHash(f*4.9+5)*5
	case particleGhosts:
		return 14 + snowHash(f*4.9+5)*10
	case particleSparkles:
		return 3 + snowHash(f*4.9+5)*3
	}
	return 3
}

func drawParticle(d *ui.DrawContext, shape int, rect gfx.Rect, color gfx.Color, f, seconds float64) {
	switch shape {
	case particlePetals:
		// A petal: a wide, short ellipse that tilts with its drift.
		petal := gfx.Rect{X: rect.X, Y: rect.Y + rect.Height*0.28, Width: rect.Width, Height: rect.Height * 0.44}
		d.Canvas.Rounded(petal, petal.Height/2, color)
	case particleLeaves:
		leaf := []gfx.PathCommand{
			gfx.MoveTo(3, 20), gfx.QuadTo(20, 4, 37, 20),
			gfx.QuadTo(20, 36, 3, 20), gfx.ClosePath(),
		}
		d.Canvas.DrawPath(gfx.NewPath(40, 40, leaf...), rect, gfx.PathStyle{Fill: color})
	case particleBubbles:
		d.Canvas.RoundedOutline(rect, rect.Width/2, 1.2, color)
	case particleHearts:
		if color.Alpha < 0.8 {
			color.Alpha = 0.85
		}
		heart := []gfx.PathCommand{
			gfx.MoveTo(20, 34),
			gfx.QuadTo(8, 25, 7, 16),
			gfx.QuadTo(6.5, 8, 13, 6.5),
			gfx.QuadTo(19, 5.5, 20, 12),
			gfx.QuadTo(21, 5.5, 27, 6.5),
			gfx.QuadTo(33.5, 8, 33, 16),
			gfx.QuadTo(32, 25, 20, 34),
			gfx.ClosePath(),
		}
		d.Canvas.DrawPath(gfx.NewPath(40, 40, heart...), rect, gfx.PathStyle{Fill: color})
	case particleGhosts:
		ghost := []gfx.PathCommand{
			gfx.MoveTo(8, 36),
			gfx.LineTo(8, 18), gfx.QuadTo(8, 5, 20, 5),
			gfx.QuadTo(32, 5, 32, 18), gfx.LineTo(32, 36),
			gfx.LineTo(26, 30), gfx.LineTo(20, 36),
			gfx.LineTo(14, 30), gfx.LineTo(8, 36),
			gfx.ClosePath(),
		}
		d.Canvas.DrawPath(gfx.NewPath(40, 40, ghost...), rect, gfx.PathStyle{Fill: color})
	case particleSparkles:
		if int(f)%2 == 0 {
			d.Canvas.Rounded(rect, rect.Width/2, color)
		} else {
			confetti := gfx.Rect{X: rect.X, Y: rect.Y + rect.Height*0.3, Width: rect.Width, Height: rect.Height * 0.4}
			d.Canvas.Rounded(confetti, 1, color)
		}
	default:
		d.Canvas.Rounded(rect, rect.Width/2, color)
	}
}

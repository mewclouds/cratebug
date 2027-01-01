package main

import (
	"math"
	"sync"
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

const (
	particleRotSteps      = 8
	particleFrameInterval = 33 * time.Millisecond
)

type particlePaths struct {
	petals      [particleRotSteps]gfx.Path
	leaves      [particleRotSteps]gfx.Path
	confetti    [particleRotSteps]gfx.Path
	heart       gfx.Path
	ghost       gfx.Path
	star        gfx.Path
	bubbleGlint gfx.Path
}

var (
	particlePathsOnce sync.Once
	cachedParticles   particlePaths
)

func getParticlePaths() *particlePaths {
	particlePathsOnce.Do(func() {
		rot := func(x, y float32, ang float64) (float32, float32) {
			dx, dy := float64(x-20), float64(y-20)
			c, s := math.Cos(ang), math.Sin(ang)
			return 20 + float32(dx*c-dy*s), 20 + float32(dx*s+dy*c)
		}
		rotCmds := func(ang float64, cmds []gfx.PathCommand) gfx.Path {
			out := make([]gfx.PathCommand, len(cmds))
			for i, cmd := range cmds {
				out[i] = cmd
				switch cmd.Kind {
				case gfx.PathCommandMove, gfx.PathCommandLine:
					out[i].Point.X, out[i].Point.Y = rot(cmd.Point.X, cmd.Point.Y, ang)
				case gfx.PathCommandQuad:
					out[i].Control1.X, out[i].Control1.Y = rot(cmd.Control1.X, cmd.Control1.Y, ang)
					out[i].Point.X, out[i].Point.Y = rot(cmd.Point.X, cmd.Point.Y, ang)
				case gfx.PathCommandCubic:
					out[i].Control1.X, out[i].Control1.Y = rot(cmd.Control1.X, cmd.Control1.Y, ang)
					out[i].Control2.X, out[i].Control2.Y = rot(cmd.Control2.X, cmd.Control2.Y, ang)
					out[i].Point.X, out[i].Point.Y = rot(cmd.Point.X, cmd.Point.Y, ang)
				}
			}
			return gfx.NewPath(40, 40, out...)
		}

		// Curved, notched sakura petal silhouette.
		petalBase := []gfx.PathCommand{
			gfx.MoveTo(4, 20),
			gfx.CubicTo(12, 8, 29, 9, 36, 17),
			gfx.LineTo(30, 20),
			gfx.LineTo(36, 23),
			gfx.CubicTo(29, 31, 12, 32, 4, 20),
			gfx.ClosePath(),
		}
		// Stylized 3-lobe autumn leaf silhouette.
		leafBase := []gfx.PathCommand{
			gfx.MoveTo(20, 35),
			gfx.QuadTo(8, 28, 6, 19),
			gfx.QuadTo(13, 19, 13.5, 13),
			gfx.QuadTo(17.5, 9, 20, 4),
			gfx.QuadTo(22.5, 9, 26.5, 13),
			gfx.QuadTo(27, 19, 34, 19),
			gfx.QuadTo(32, 28, 20, 35),
			gfx.ClosePath(),
		}
		confettiBase := []gfx.PathCommand{
			gfx.MoveTo(8, 15), gfx.LineTo(32, 15), gfx.LineTo(32, 25), gfx.LineTo(8, 25), gfx.ClosePath(),
		}

		for i := range particleRotSteps {
			ang := float64(i) * (math.Pi / float64(particleRotSteps))
			cachedParticles.petals[i] = rotCmds(ang-0.5, petalBase)
			rockAng := math.Sin(float64(i)*2*math.Pi/float64(particleRotSteps)) * 0.78
			cachedParticles.leaves[i] = rotCmds(rockAng, leafBase)
			cachedParticles.confetti[i] = rotCmds(ang, confettiBase)
		}

		cachedParticles.heart = gfx.NewPath(40, 40,
			gfx.MoveTo(20, 34),
			gfx.QuadTo(8, 25, 7, 16),
			gfx.QuadTo(6.5, 8, 13, 6.5),
			gfx.QuadTo(19, 5.5, 20, 12),
			gfx.QuadTo(21, 5.5, 27, 6.5),
			gfx.QuadTo(33.5, 8, 33, 16),
			gfx.QuadTo(32, 25, 20, 34),
			gfx.ClosePath(),
		)
		cachedParticles.ghost = gfx.NewPath(40, 40,
			gfx.MoveTo(8, 36),
			gfx.LineTo(8, 18), gfx.QuadTo(8, 5, 20, 5),
			gfx.QuadTo(32, 5, 32, 18), gfx.LineTo(32, 36),
			gfx.LineTo(26, 30), gfx.LineTo(20, 36),
			gfx.LineTo(14, 30), gfx.LineTo(8, 36),
			gfx.ClosePath(),
		)
		cachedParticles.star = gfx.NewPath(40, 40,
			gfx.MoveTo(20, 4),
			gfx.QuadTo(20, 20, 36, 20),
			gfx.QuadTo(20, 20, 20, 36),
			gfx.QuadTo(20, 20, 4, 20),
			gfx.QuadTo(20, 20, 20, 4),
			gfx.ClosePath(),
		)
		cachedParticles.bubbleGlint = gfx.NewPath(40, 40,
			gfx.MoveTo(11, 18),
			gfx.QuadTo(12, 11, 19, 10),
		)
	})
	return &cachedParticles
}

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
	if !a.prefs.ReduceMotion && a.windowActive {
		a.particleTime = c.Canvas().Now()
		c.Canvas().RequestFrameIn(particleFrameInterval)
	}
	ui.Overlay(c, ui.OverlaySpec{Band: ui.LayerDrag, Bounds: c.Bounds()}).Children(func() {
		ui.Slot(c).Fill().Draw(func(d *ui.DrawContext) {
			width, height := float64(d.Rect.Width), float64(d.Rect.Height)
			if width <= 0 || height <= 0 {
				return
			}
			seconds := 0.0
			if !a.prefs.ReduceMotion {
				seconds = float64(a.particleTime) / float64(time.Second)
			}
			if a.p.ParticleShape == particleSnow && (a.p.Style == styleWinterWonderland || a.p.Style == styleChristmas) {
				a.drawLayeredSnow(d, width, height, seconds, a.p.Style == styleChristmas)
				return
			}
			count, speedMin, speedMax, driftAmp := particleMotion(a.p.ParticleShape)
			track := height + 24
			paths := getParticlePaths()
			for i := range count {
				f := float64(i)
				color := a.p.Particles[i%len(a.p.Particles)]
				alpha := 0.35 + snowHash(f*6.3+6)*0.52
				speed := speedMin + snowHash(f*7.1+2)*(speedMax-speedMin)
				var x, y float64
				if a.p.ParticleShape == particleGhosts {
					x = float64(snowHash(f*3.7+1)) * width
					x += math.Sin(seconds*0.45+f*1.3) * float64(driftAmp)
					y = float64(snowHash(f*5.3+3))*height + math.Sin(seconds*0.75+f*2.1)*12
					alpha = 0.24 + snowHash(f*6.3+6)*0.34
				} else {
					rising := a.p.ParticleShape == particleBubbles || a.p.ParticleShape == particleHearts
					if rising {
						y = positiveMod(float64(snowHash(f*5.3+3))*track-seconds*float64(speed), track) - 12
					} else {
						y = positiveMod(float64(snowHash(f*5.3+3))*track+seconds*float64(speed), track) - 12
					}
					breeze := 0.0
					if a.p.ParticleShape == particlePetals {
						breeze = seconds * 9
					}
					drift := math.Sin(seconds*0.95+f*1.7) * float64(driftAmp*(0.4+snowHash(f*9.4+4)))
					x = positiveMod(float64(snowHash(f*3.7+1))*width+breeze+drift, width)
				}
				size := particleSize(a.p.ParticleShape, f)
				if a.p.ParticleShape == particleSparkles && i%2 == 0 {
					twinkle := float32(0.72 + 0.28*math.Sin(seconds*3.0+f*1.9))
					size *= twinkle
				}
				rect := gfx.Rect{
					X: d.Rect.X + float32(x) - size/2, Y: d.Rect.Y + float32(y) - size/2,
					Width: size, Height: size,
				}
				a.drawParticle(d, paths, a.p.ParticleShape, rect, color.WithAlpha(alpha), i, f, seconds)
			}
		})
	})
}

func particleMotion(shape int) (count int, speedMin, speedMax, drift float32) {
	switch shape {
	case particleSnow:
		return 42, 14, 40, 7
	case particlePetals:
		return 28, 11, 26, 14
	case particleLeaves:
		return 24, 15, 34, 18
	case particleBubbles:
		return 22, 9, 20, 6
	case particleHearts:
		return 18, 10, 22, 8
	case particleGhosts:
		return 13, 0, 0, 14
	case particleSparkles:
		return 32, 16, 38, 6
	}
	return 0, 0, 0, 0
}

func particleSize(shape int, f float64) float32 {
	switch shape {
	case particleSnow:
		return 2.2 + snowHash(f*4.9+5)*3.4
	case particlePetals:
		return 7 + snowHash(f*4.9+5)*5
	case particleLeaves:
		return 12 + snowHash(f*4.9+5)*6
	case particleBubbles:
		return 5 + snowHash(f*4.9+5)*7
	case particleHearts:
		return 9 + snowHash(f*4.9+5)*5
	case particleGhosts:
		return 15 + snowHash(f*4.9+5)*10
	case particleSparkles:
		return 5 + snowHash(f*4.9+5)*5
	}
	return 3
}

func (a *app) drawParticle(d *ui.DrawContext, paths *particlePaths, shape int, rect gfx.Rect, color gfx.Color, index int, f, seconds float64) {
	rotIdx := int(positiveMod(math.Floor(seconds*1.6+f*1.3), float64(particleRotSteps)))
	switch shape {
	case particlePetals:
		d.Canvas.DrawPath(paths.petals[rotIdx], rect, gfx.PathStyle{Fill: color})
	case particleLeaves:
		d.Canvas.DrawPath(paths.leaves[rotIdx], rect, gfx.PathStyle{Fill: color})
	case particleBubbles:
		d.Canvas.RoundedOutline(rect, rect.Width/2, 1.15, color)
		glintAlpha := min(float32(0.95), color.Alpha*1.15)
		d.Canvas.DrawPath(paths.bubbleGlint, rect, gfx.PathStyle{
			Stroke:      gfx.RGB24(0xffffff).WithAlpha(glintAlpha),
			StrokeWidth: 1.0,
			Cap:         gfx.CapRound,
		})
	case particleHearts:
		if index%3 == 0 {
			d.Canvas.DrawPath(paths.heart, rect, gfx.PathStyle{
				Stroke:      color.WithAlpha(min(float32(0.9), color.Alpha*1.1)),
				StrokeWidth: 1.15,
				Join:        gfx.JoinRound,
			})
		} else {
			d.Canvas.DrawPath(paths.heart, rect, gfx.PathStyle{Fill: color})
		}
	case particleGhosts:
		d.Canvas.DrawPath(paths.ghost, rect, gfx.PathStyle{Fill: color})
		eyeCol := a.p.Background.WithAlpha(min(float32(0.85), color.Alpha*1.8))
		eyeSize := max(float32(2.0), rect.Width*0.11)
		eyeY := rect.Y + rect.Height*0.36
		d.Canvas.Rounded(gfx.Rect{X: rect.X + rect.Width*0.34 - eyeSize/2, Y: eyeY, Width: eyeSize, Height: eyeSize}, eyeSize/2, eyeCol)
		d.Canvas.Rounded(gfx.Rect{X: rect.X + rect.Width*0.66 - eyeSize/2, Y: eyeY, Width: eyeSize, Height: eyeSize}, eyeSize/2, eyeCol)
	case particleSparkles:
		if index%2 == 0 {
			d.Canvas.DrawPath(paths.star, rect, gfx.PathStyle{Fill: color})
		} else {
			d.Canvas.DrawPath(paths.confetti[rotIdx], rect, gfx.PathStyle{Fill: color})
		}
	default:
		d.Canvas.Rounded(rect, rect.Width/2, color)
	}
}

// drawLayeredSnow draws three calm depth layers of crisp snowflakes for Winter
// Wonderland and Christmas (adding warm gold glints for Christmas, and a faint
// glacial halo in light mode so white flakes stay visible over pale panels).
func (a *app) drawLayeredSnow(d *ui.DrawContext, width, height, seconds float64, warmGlints bool) {
	const count = 64
	track := height + 24
	haloColor := gfx.RGB24(0x769cd0)
	warmGold := gfx.RGB24(0xf7dc94)
	for i := range count {
		f := float64(i)
		var sizeMin, sizeSpan, speedMin, speedSpan, alphaMin, alphaSpan float32
		switch {
		case i < 30:
			sizeMin, sizeSpan = 1.1, 0.9
			speedMin, speedSpan = 9, 8
			alphaMin, alphaSpan = 0.22, 0.22
		case i < 52:
			sizeMin, sizeSpan = 1.9, 1.1
			speedMin, speedSpan = 16, 12
			alphaMin, alphaSpan = 0.45, 0.28
		default:
			sizeMin, sizeSpan = 2.9, 1.1
			speedMin, speedSpan = 25, 12
			alphaMin, alphaSpan = 0.72, 0.22
		}
		size := sizeMin + snowHash(f*4.9+5)*sizeSpan
		speed := speedMin + snowHash(f*7.1+2)*speedSpan
		alpha := alphaMin + snowHash(f*6.3+6)*alphaSpan
		if !a.p.Dark {
			alpha = min(0.95, alpha*1.1)
		}
		driftAmp := 4 + snowHash(f*9.4+4)*7
		phase := float64(snowHash(f*8.1+1)) * 2 * math.Pi
		fall := positiveMod(float64(snowHash(f*5.3+3))*track+seconds*float64(speed), track) - 12
		drift := math.Sin(seconds*0.75+phase) * float64(driftAmp)
		x := positiveMod(float64(snowHash(f*3.7+1))*width+drift, width)
		y := fall

		if !a.p.Dark && i >= 30 {
			haloSize := size + 1.4
			haloRect := gfx.Rect{
				X: d.Rect.X + float32(x) - haloSize/2, Y: d.Rect.Y + float32(y) - haloSize/2,
				Width: haloSize, Height: haloSize,
			}
			d.Canvas.Rounded(haloRect, haloSize/2, haloColor.WithAlpha(0.35*alpha))
		}
		rect := gfx.Rect{
			X: d.Rect.X + float32(x) - size/2, Y: d.Rect.Y + float32(y) - size/2,
			Width: size, Height: size,
		}
		color := a.p.Particles[i%len(a.p.Particles)]
		if warmGlints && i%9 == 0 {
			color = warmGold
		}
		d.Canvas.Rounded(rect, size/2, color.WithAlpha(alpha))
	}
}

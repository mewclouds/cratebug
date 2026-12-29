package main

import (
	"math"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

const busyPeriod = 1600 * time.Millisecond

type mood uint8

const (
	resting mood = iota
	busy
	worried
	pleased
)

// mascot draws the ladybug in a crate on a 40 unit grid. phase runs 0 to 1 for the busy bob.
func (a *app) mascot(c ui.C, size float32, state mood, phase float32) ui.Box {
	ink := a.p.Foreground.WithAlpha(0.9)
	shell := gfx.RGB24(0xd2644a)
	if a.p.Dark {
		shell = gfx.RGB24(0xe2806a)
	}
	note := a.p.Primary
	if state == worried {
		note = a.p.Warning
	}
	dark := gfx.RGB24(0x2a1a14)
	return ui.Slot(c).Size(size, size).Shrink(0).Draw(func(d *ui.DrawContext) {
		unit := size / 40
		stroke := func(width float32, color gfx.Color, commands ...gfx.PathCommand) {
			d.Canvas.DrawPath(gfx.NewPath(40, 40, commands...), d.Rect, gfx.PathStyle{
				Stroke: color, StrokeWidth: width * unit, Cap: gfx.CapRound, Join: gfx.JoinRound,
			})
		}
		dot := func(x, y, radius float32, color gfx.Color) {
			r := radius * unit
			d.Canvas.Rounded(gfx.Rect{X: d.Rect.X + x*unit - r, Y: d.Rect.Y + y*unit - r, Width: 2 * r, Height: 2 * r}, r, color)
		}

		wave := float32(math.Sin(2 * math.Pi * float64(phase)))
		var lift float32
		switch state {
		case busy:
			lift = 1.4 + 1.4*wave
		case pleased:
			lift = 1.8
		}
		const rim, radius = float32(18.5), float32(7.8)
		top := rim - lift - radius

		antennae := func() {
			for _, side := range []float32{-1, 1} {
				rootX, rootY := 20+side*2.6, top+0.9
				tipX, tipY, bendX, bendY := side*3.4, float32(-4.6), side*0.3, float32(-3.6)
				switch state {
				case busy:
					tipX += 0.9 * wave
				case worried:
					tipX, tipY, bendX, bendY = side*5.6, 0.6, side*3.2, -3.8
				case pleased:
					tipX, tipY, bendX, bendY = side*4.4, -5.2, side*0.6, -4
				}
				stroke(1.5, ink, gfx.MoveTo(rootX, rootY+1), gfx.QuadTo(rootX+bendX, rootY+bendY, rootX+tipX, rootY+tipY))
				dot(rootX+tipX, rootY+tipY, 1.15, ink)
			}
		}
		antennae()

		body := []gfx.PathCommand{gfx.MoveTo(20-radius, rim)}
		for step := 0; step <= 28; step++ {
			angle := math.Pi * float64(step) / 28
			body = append(body, gfx.LineTo(20-radius*float32(math.Cos(angle)), rim-lift-radius*float32(math.Sin(angle))))
		}
		body = append(body, gfx.LineTo(20+radius, rim), gfx.ClosePath())
		d.Canvas.DrawPath(gfx.NewPath(40, 40, body...), d.Rect, gfx.PathStyle{Fill: shell})

		switch a.p.Style {
		case styleChristmas:
			hatY := rim - lift - 7.3
			cone := []gfx.PathCommand{
				gfx.MoveTo(13.8, hatY+1.2),
				gfx.QuadTo(14.6, hatY-5.8, 20.8, hatY-7.4),
				gfx.QuadTo(26.2, hatY-7, 28.6, hatY-3),
				gfx.QuadTo(29, hatY-0.6, 27.2, hatY-0.2),
				gfx.QuadTo(20, hatY+1.8, 13.8, hatY+1.2),
				gfx.ClosePath(),
			}
			d.Canvas.DrawPath(gfx.NewPath(40, 40, cone...), d.Rect, gfx.PathStyle{Fill: gfx.RGB24(0xc94c4c)})
			dot(28.9, hatY-1.8, 2, gfx.RGB24(0xfbf6ec))
			d.Canvas.Rounded(gfx.Rect{X: d.Rect.X + 12.9*unit, Y: d.Rect.Y + (hatY-0.3)*unit, Width: 14.2 * unit, Height: 3 * unit}, 1.5*unit, gfx.RGB24(0xfbf6ec))
			antennae()
		case styleHalloween:
			hatY := rim - lift - 6.4
			cone := []gfx.PathCommand{
				gfx.MoveTo(14.8, hatY+0.6),
				gfx.QuadTo(18.2, hatY-8.6, 23.4, hatY-9.4),
				gfx.QuadTo(27, hatY-9.2, 26.4, hatY-6.2),
				gfx.QuadTo(22.4, hatY-4.4, 25.4, hatY+0.6),
				gfx.ClosePath(),
			}
			d.Canvas.DrawPath(gfx.NewPath(40, 40, cone...), d.Rect, gfx.PathStyle{Fill: gfx.RGB24(0x342344)})
			d.Canvas.Rounded(gfx.Rect{X: d.Rect.X + 15.2*unit, Y: d.Rect.Y + (hatY-1.4)*unit, Width: 9.6 * unit, Height: 1.7 * unit}, 0.8*unit, gfx.RGB24(0xf59e42))
			d.Canvas.Rounded(gfx.Rect{X: d.Rect.X + 11*unit, Y: d.Rect.Y + (hatY-0.4)*unit, Width: 18 * unit, Height: 1.7 * unit}, 0.85*unit, gfx.RGB24(0x342344))
			antennae()
		case styleNewYearsEve:
			hatY := rim - lift - 6.6
			cone := []gfx.PathCommand{
				gfx.MoveTo(15, hatY+1.2), gfx.LineTo(20.4, hatY-8.4), gfx.LineTo(25, hatY+1.2), gfx.ClosePath(),
			}
			d.Canvas.DrawPath(gfx.NewPath(40, 40, cone...), d.Rect, gfx.PathStyle{Fill: gfx.RGB24(0xe8cb86)})
			d.Canvas.Rounded(gfx.Rect{X: d.Rect.X + 14.4*unit, Y: d.Rect.Y + (hatY-0.6)*unit, Width: 11.2 * unit, Height: 2.2 * unit}, 1*unit, gfx.RGB24(0x777bc4))
			dot(20.2, hatY-3.4, 0.9, gfx.RGB24(0x777bc4))
			dot(20.4, hatY-8.8, 1.7, gfx.RGB24(0xd2dae8))
			antennae()
		case styleSakuraSpring:
			cx, cy := float32(27.2), rim-lift-5.4
			for petal := range 5 {
				angle := float64(petal)*2*math.Pi/5 - math.Pi/2
				dot(cx+1.35*float32(math.Cos(angle)), cy+1.35*float32(math.Sin(angle)), 1.1, gfx.RGB24(0xf2a7be))
			}
			dot(cx, cy, 0.55, gfx.RGB24(0xf4d477))
		case styleAutumnHarvest:
			scarfY := rim - lift - 0.6
			d.Canvas.Rounded(gfx.Rect{X: d.Rect.X + 10.8*unit, Y: d.Rect.Y + scarfY*unit, Width: 18.4 * unit, Height: 3 * unit}, 1.5*unit, gfx.RGB24(0x9c4657))
			d.Canvas.Rounded(gfx.Rect{X: d.Rect.X + 24.6*unit, Y: d.Rect.Y + (scarfY+2.4)*unit, Width: 3 * unit, Height: 5.4 * unit}, 1.2*unit, gfx.RGB24(0x7e3846))
		case styleValentinesDay:
			heart := []gfx.PathCommand{
				gfx.MoveTo(28.6, top+2.4),
				gfx.QuadTo(25.4, top-0.8, 26.2, top-2.6),
				gfx.QuadTo(27.2, top-4.2, 28.6, top-2.4),
				gfx.QuadTo(30, top-4.2, 31, top-2.6),
				gfx.QuadTo(31.8, top-0.8, 28.6, top+2.4),
				gfx.ClosePath(),
			}
			d.Canvas.DrawPath(gfx.NewPath(40, 40, heart...), d.Rect, gfx.PathStyle{Fill: gfx.RGB24(0xbe527c)})
		}

		if size >= 64 {
			stroke(1, dark.WithAlpha(0.3), gfx.MoveTo(20, top+0.9), gfx.LineTo(20, top+4.4))
			for _, side := range []float32{-1, 1} {
				dot(20+side*4.8, top+3.7, 0.95, dark.WithAlpha(0.45))
			}
		}
		for _, side := range []float32{-1, 1} {
			x, y := 20+side*3, rim-lift-2.9
			if state == pleased {
				stroke(1.2, dark, gfx.MoveTo(x-1.4, y+0.6), gfx.QuadTo(x, y-1.9, x+1.4, y+0.6))
			} else {
				dot(x, y, 1.25, dark)
			}
		}
		if a.p.Style == styleSummerSolstice {
			glassesY := rim - lift - 4.4
			shade := gfx.RGB24(0x142c38).WithAlpha(0.92)
			for _, side := range []float32{-1, 1} {
				gx := 17 + side*3 - 2.5
				d.Canvas.Rounded(gfx.Rect{X: d.Rect.X + gx*unit, Y: d.Rect.Y + glassesY*unit, Width: 5 * unit, Height: 3 * unit}, 1.4*unit, shade)
			}
			stroke(1.1, shade, gfx.MoveTo(19.5, glassesY+1), gfx.LineTo(20.5, glassesY+1))
		}

		const left, right, bottom, corner = float32(5.5), float32(34.5), float32(35), float32(3.4)
		stroke(2.4, ink,
			gfx.MoveTo(left+corner, rim), gfx.LineTo(right-corner, rim), gfx.QuadTo(right, rim, right, rim+corner),
			gfx.LineTo(right, bottom-corner), gfx.QuadTo(right, bottom, right-corner, bottom),
			gfx.LineTo(left+corner, bottom), gfx.QuadTo(left, bottom, left, bottom-corner),
			gfx.LineTo(left, rim+corner), gfx.QuadTo(left, rim, left+corner, rim), gfx.ClosePath())
		for _, y := range []float32{rim + 5.6, rim + 11} {
			stroke(1.5, ink.WithAlpha(0.42), gfx.MoveTo(left, y), gfx.LineTo(right, y))
		}
		if a.p.Style == styleWinterWonderland {
			snowFill := gfx.RGB24(0xe6f0ff)
			snowStroke := gfx.RGB24(0x82a8e0).WithAlpha(0.4)
			if !a.p.Dark {
				snowFill = gfx.RGB24(0xffffff)
				snowStroke = gfx.RGB24(0x628cc6).WithAlpha(0.45)
			}
			tuftStyle := gfx.PathStyle{Fill: snowFill, Stroke: snowStroke, StrokeWidth: 0.6 * unit, Join: gfx.JoinRound}
			leftTuft := []gfx.PathCommand{
				gfx.MoveTo(4.6, rim+0.1),
				gfx.QuadTo(6.4, rim-2.7, 9.2, rim-2.0),
				gfx.QuadTo(11.0, rim-1.7, 12.2, rim),
				gfx.ClosePath(),
			}
			rightTuft := []gfx.PathCommand{
				gfx.MoveTo(27.8, rim),
				gfx.QuadTo(29.4, rim-2.1, 31.8, rim-2.3),
				gfx.QuadTo(34.2, rim-2.4, 35.4, rim+0.1),
				gfx.ClosePath(),
			}
			d.Canvas.DrawPath(gfx.NewPath(40, 40, leftTuft...), d.Rect, tuftStyle)
			d.Canvas.DrawPath(gfx.NewPath(40, 40, rightTuft...), d.Rect, tuftStyle)
		}

		switch state {
		case worried:
			stroke(1.8, note, gfx.MoveTo(34, 2.6), gfx.LineTo(34, 8.2))
			dot(34, 11.6, 1.1, note)
		case pleased:
			for _, spark := range [][3]float32{{34, 6.4, 2.3}, {6, 8.6, 1.6}} {
				x, y, arm := spark[0], spark[1], spark[2]
				stroke(1.4, note, gfx.MoveTo(x-arm, y), gfx.LineTo(x+arm, y))
				stroke(1.4, note, gfx.MoveTo(x, y-arm), gfx.LineTo(x, y+arm))
			}
		}
	})
}

func (a *app) mark(c ui.C, size float32) ui.Box { return a.mascot(c, size, resting, 0) }

// scene is the 96 pixel mascot of the empty, loading, error and success states.
func (a *app) scene(c ui.C, state mood) ui.Box {
	var phase float32
	if state == busy && !a.prefs.ReduceMotion {
		canvas := c.Canvas()
		phase = float32(canvas.Now()%busyPeriod) / float32(busyPeriod)
		canvas.RequestFrame()
	}
	return a.mascot(c, 96, state, phase)
}

package main

import (
	"fmt"

	"cratebug-viva/icons"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

func (a *app) ring() gfx.Color { return a.p.Ring.WithAlpha(0.6) }

// interactive gives a Hit box the hover, press and focus looks every control here shares.
func (a *app) interactive(box ui.Box, hover, pressed gfx.Color) ui.Box {
	return box.Transition().
		Hover(ui.Look{}.Background(hover)).
		Pressed(ui.Look{}.Background(pressed)).
		Focus(ui.Look{}.Ring(2, a.ring()))
}

// cardSurface is a rounded card body with seasonal border (and Winter Wonderland
// corner frost), without an outer snow cap (for clipped cards whose wrapper draws the cap).
func (a *app) cardSurface(c ui.C) ui.Box {
	box := ui.Column(c).Radius(a.p.CardRadius).Background(a.p.Surface)
	if a.winterFrost() {
		box.Border(1, a.p.Border)
		box.Draw(func(d *ui.DrawContext) {
			a.drawFrostCorners(d.Canvas, d.Rect, frostCard)
		})
	} else if a.hasSeasonalDecor() {
		box.Border(1, a.p.Border)
	}
	return box
}

func (a *app) card(c ui.C) ui.Box {
	box := a.cardSurface(c)
	if a.winterFrost() {
		box.DrawOver(func(d *ui.DrawContext) {
			a.drawSnowCapRect(d.Canvas, d.Rect, a.p.CardRadius, 4.4, 3.1)
		})
	}
	return box
}

func (a *app) modal(c ui.C, open *bool, title string, spec ui.ModalSpec, body, footer func()) bool {
	if !a.hasSeasonalDecor() || body == nil {
		return ui.Modal(c, open, title, spec, body, footer)
	}
	bounds := c.Bounds()
	return ui.Modal(c, open, title, spec, func() {
		ui.Column(c).Grow(1).Shrink(1).FillWidth().Draw(func(d *ui.DrawContext) {
			width := spec.Width
			if width <= 0 {
				width = 448
			}
			geometry := components.BeginDialog(d.Canvas, a.p.Theme, bounds, components.DialogOptions{
				ContentSize: gfx.Size{Width: width},
				FitBody:     true,
			}).Layout(spec.Description)
			sideInset := geometry.Header.X - geometry.Content.X
			topInset := geometry.Body.Y - geometry.Content.Y
			bottomInset := (geometry.Content.Y + geometry.Content.Height) - (geometry.Body.Y + geometry.Body.Height)
			rect := gfx.Rect{
				X:      d.Rect.X - sideInset,
				Y:      d.Rect.Y - topInset,
				Width:  d.Rect.Width + 2*sideInset,
				Height: d.Rect.Height + topInset + bottomInset,
			}
			a.drawModalDecor(d.Canvas, rect)
		}).Children(body)
	}, footer)
}

func (a *app) well(c ui.C) ui.Box {
	return ui.Column(c).Radius(a.p.ControlRadius + 2).Background(a.p.Background)
}

func (a *app) callout(c ui.C, icon gfx.Icon, color gfx.Color, content func()) ui.Box {
	return ui.Row(c).Items(ui.Start).Gap(10).PadX(14).PadY(11).Radius(a.p.ControlRadius).Background(color.WithAlpha(0.1)).Children(func() {
		ui.Icon(c, icon).Size(iconSize, iconSize).MarginTop(2).Shrink(0).Color(color)
		ui.Column(c).Grow(1).Children(content)
	})
}

func (a *app) sectionLabel(c ui.C, label string) ui.Box {
	return ui.Text(c, label).FontSize(smallSize).Weight(gfx.WeightMedium).Color(a.p.Subtle)
}

func (a *app) sectionHeading(c ui.C, title string) ui.Box {
	return ui.Text(c, title).FontSize(bodySize).Weight(gfx.WeightMedium)
}

func (a *app) muted(c ui.C, text string) ui.Box {
	return ui.Text(c, text).FontSize(secondarySize).Color(a.p.MutedForeground)
}

func (a *app) pageHeading(c ui.C, title string) ui.Box {
	return ui.Text(c, title).FontSize(headingSize).Weight(gfx.WeightMedium).Ellipsis()
}

// button is the neutral filled button. Use ui.Button(c, label) for the primary one.
func (a *app) button(c ui.C, label string) ui.Box {
	return ui.Button(c, label).Secondary().Radius(a.p.ButtonRadius)
}

func (a *app) iconButton(c ui.C, icon gfx.Icon, label string) ui.Box {
	button := ui.Row(c).Size(iconButtonSize, iconButtonSize).Shrink(0).Center().Radius(a.p.ButtonRadius).Hit(ui.ID(c), label).Tooltip(label)
	a.interactive(button, a.p.SurfaceHover, a.p.SurfaceActive)
	return button.Children(func() {
		ui.Icon(c, icon).Size(iconSize, iconSize).Color(a.p.MutedForeground).StateFrom(button).Hover(ui.Look{}.Color(a.p.Foreground))
	})
}

func (a *app) linkButton(c ui.C, label string) ui.Box { return a.namedLink(c, label, label) }

// namedLink is a link button whose accessible name says more than its text.
func (a *app) namedLink(c ui.C, label, name string) ui.Box {
	button := ui.Row(c).Height(24).PadX(8).Shrink(0).Center().Radius(a.p.ControlRadius).Hit(ui.ID(c), name)
	a.interactive(button, a.p.SurfaceHover, a.p.SurfaceActive)
	return button.Children(func() {
		ui.Text(c, label).FontSize(smallSize).Color(a.p.MutedForeground)
	})
}

func (a *app) segmented(c ui.C, segments func()) ui.Box {
	radius := a.p.ControlRadius + 2
	if a.p.Style == styleMaterialAccentYou {
		radius = a.p.ButtonRadius
	}
	container := ui.Row(c).Shrink(0).Items(ui.Center).Gap(2).Pad(3).Radius(radius).Background(a.p.Surface)
	return container.FocusGroup(ui.FocusHorizontal).Children(segments)
}

// segment reports a click. count below zero hides the count.
func (a *app) segment(c ui.C, label string, count int, active bool) bool {
	segmentRadius := a.p.ControlRadius - 1
	if a.p.Style == styleMaterialAccentYou {
		segmentRadius = a.p.ButtonRadius
	}
	segment := ui.Row(c.Key(label)).Height(controlHeight-6).PadX(11).Gap(6).Shrink(0).Items(ui.Center).Radius(segmentRadius).
		HitWith(ui.ID(c), label, gfx.HitOptions{Selected: active})
	color := a.p.MutedForeground
	if active {
		segment.Background(a.p.SegmentActive)
		color = a.p.Foreground
	}
	a.interactive(segment, a.p.SurfaceActive, a.p.SurfaceActive)
	return segment.Children(func() {
		ui.Text(c, label).FontSize(secondarySize).Weight(gfx.WeightMedium).Color(color)
		if count >= 0 {
			ui.Text(c, fmt.Sprint(count)).FontSize(smallSize).Color(a.p.Subtle)
		}
	}).Clicked()
}

// toggle is the 32 by 18 switch of the design. Read Changed from it.
func (a *app) toggle(c ui.C, value *bool, disabled bool, label, tip string) ui.Box {
	p := &a.p
	return ui.SwitchBase(c, value, label).Size(40, 26).Shrink(0).Disabled(disabled).Tooltip(tip).Draw(func(d *ui.DrawContext) {
		if p.Style == styleMaterialAccentYou {
			track := gfx.Rect{X: d.Rect.X + 2, Y: d.Rect.Y + 1, Width: 36, Height: 24}
			thumb, thumbSize := gfx.Rect{X: track.X + 5, Y: track.Y + 7, Width: 10, Height: 10}, float32(10)
			fill, dot := p.SurfaceActive, p.Outline
			if d.State.Checked {
				fill, dot = p.Primary, p.PrimaryForeground
				thumbSize = 18
				thumb = gfx.Rect{X: track.X + track.Width - thumbSize - 3, Y: track.Y + (track.Height-thumbSize)/2, Width: thumbSize, Height: thumbSize}
			}
			if disabled {
				fill, dot = fill.WithAlpha(fill.Alpha*0.4), dot.WithAlpha(dot.Alpha*0.4)
			}
			if d.State.FocusVisible {
				d.Canvas.RoundedOutline(d.Rect, 13, 1, p.Ring)
			}
			d.Canvas.Rounded(track, 12, d.Fade(fill))
			d.Canvas.Rounded(thumb, thumbSize/2, d.Fade(dot))
			if d.State.Checked {
				glyph := gfx.Rect{X: thumb.X + 4, Y: thumb.Y + 4, Width: 10, Height: 10}
				d.Canvas.DrawIcon(icons.Check, glyph, d.Fade(p.Primary.WithAlpha(0.9)))
			}
			return
		}
		track := gfx.Rect{X: d.Rect.X + 4, Y: d.Rect.Y + 4, Width: 32, Height: 18}
		fill, thumb, offset := p.Input, p.MutedForeground, float32(3)
		if d.State.Checked {
			fill, thumb, offset = p.Primary, p.PrimaryForeground, 17
		}
		if disabled {
			fill, thumb = fill.WithAlpha(fill.Alpha*0.4), thumb.WithAlpha(thumb.Alpha*0.4)
		}
		if d.State.FocusVisible {
			d.Canvas.RoundedOutline(d.Rect, 13, 1, p.Ring)
		}
		d.Canvas.Rounded(track, 9, d.Fade(fill))
		d.Canvas.Rounded(gfx.Rect{X: track.X + offset, Y: track.Y + 3, Width: 12, Height: 12}, 6, d.Fade(thumb))
	})
}

// check is the 16 pixel checkbox. Read Changed from it; mixed draws a dash.
func (a *app) check(c ui.C, value *bool, mixed, disabled bool, label string) ui.Box {
	p := &a.p
	return ui.CheckboxBase(c, value, label).Mixed(mixed).Size(20, 20).Shrink(0).Disabled(disabled).Tooltip(label).Draw(func(d *ui.DrawContext) {
		box := gfx.Rect{X: d.Rect.X + 2, Y: d.Rect.Y + 2, Width: 16, Height: 16}
		on := d.State.Checked || mixed
		opacity := float32(1)
		if d.State.Disabled {
			opacity = 0.45
		}
		if d.State.FocusVisible {
			d.Canvas.RoundedOutline(d.Rect, 6, 1, p.Ring)
		}
		corner := float32(5)
		if p.Style == styleMaterialAccentYou {
			corner = 3
		}
		if !on {
			if p.Style == styleMaterialAccentYou {
				d.Canvas.RoundedOutline(box, corner, 2, d.Fade(p.MutedForeground.WithAlpha(opacity)))
			} else {
				d.Canvas.RoundedOutline(box, corner, 1, d.Fade(p.MutedForeground.WithAlpha(0.55*opacity)))
			}
			return
		}
		d.Canvas.Rounded(box, corner, d.Fade(p.Primary.WithAlpha(opacity)))
		glyph := icons.Check
		if mixed {
			glyph = icons.Minus
		}
		d.Canvas.DrawIcon(glyph, gfx.Rect{X: box.X + 3, Y: box.Y + 3, Width: 10, Height: 10}, d.Fade(p.PrimaryForeground))
	})
}

// choice is a drop-down whose trigger is a neutral button.
func choice[T comparable](a *app, c ui.C, value *T, options []T, label func(T) string, name string) ui.Box {
	return ui.Select(c, value, options, label).Label(name).Background(a.p.Button).Border(1, a.p.Button).Radius(a.p.InputRadius).Shrink(0)
}

func plural(count int, one, many string) string {
	if count == 1 {
		return fmt.Sprintf("1 %s", one)
	}
	return fmt.Sprintf("%d %s", count, many)
}

func modCount(count int) string { return plural(count, "mod", "mods") }

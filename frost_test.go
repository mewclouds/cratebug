package main

import (
	"testing"
	"time"
)

func TestFrostStampsPremultipliedAndMasked(t *testing.T) {
	seenIDs := map[uint64]bool{}
	for _, dark := range []bool{true, false} {
		for kind := range frostKindCount {
			stamps := frostStamps(dark, kind)
			for corner, bmp := range stamps {
				if bmp.Width <= 0 || bmp.Height <= 0 || len(bmp.Pix) != bmp.Width*bmp.Height*4 {
					t.Fatalf("dark=%v kind=%d corner=%d: bad bitmap %dx%d len=%d", dark, kind, corner, bmp.Width, bmp.Height, len(bmp.Pix))
				}
				if bmp.ID < frostBitmapIDBase || seenIDs[bmp.ID] {
					t.Fatalf("dark=%v kind=%d corner=%d: bad or duplicate bitmap ID %d", dark, kind, corner, bmp.ID)
				}
				seenIDs[bmp.ID] = true

				nonZero := 0
				for i := 0; i < len(bmp.Pix); i += 4 {
					b, g, r, a := bmp.Pix[i], bmp.Pix[i+1], bmp.Pix[i+2], bmp.Pix[i+3]
					if r > a || g > a || b > a {
						t.Fatalf("dark=%v kind=%d corner=%d: non-premultiplied pixel BGRA=(%d,%d,%d,%d)", dark, kind, corner, b, g, r, a)
					}
					if a > 0 {
						nonZero++
					}
				}
				if nonZero == 0 {
					t.Fatalf("dark=%v kind=%d corner=%d: frost stamp is completely transparent", dark, kind, corner)
				}

				// The outer square vertex outside the rounded corner arc must be transparent.
				var outerX, outerY, innerX, innerY int
				if frostCorner(corner) == frostCornerTR {
					outerX, outerY = bmp.Width-1, 0
					innerX, innerY = 0, bmp.Height-1
				} else {
					outerX, outerY = 0, bmp.Height-1
					innerX, innerY = bmp.Width-1, 0
				}
				if alpha := bmp.Pix[(outerY*bmp.Width+outerX)*4+3]; alpha != 0 {
					t.Errorf("dark=%v kind=%d corner=%d: outer rounded vertex alpha=%d, want 0", dark, kind, corner, alpha)
				}
				// Inner opposite corner must smoothly fade to 0 so no hard seam appears.
				if alpha := bmp.Pix[(innerY*bmp.Width+innerX)*4+3]; alpha != 0 {
					t.Errorf("dark=%v kind=%d corner=%d: inner edge alpha=%d, want 0", dark, kind, corner, alpha)
				}
			}
		}
	}
}

func TestSnowCapGeometry(t *testing.T) {
	geom := buildSnowCapGeom(400, 18, 5.2, 1.4)
	if geom.capH <= 5.2 || !geom.hasCrest {
		t.Fatalf("expected non-empty snow cap geometry, got capH=%v hasCrest=%v", geom.capH, geom.hasCrest)
	}
	// Pill button with huge radius clamps cleanly via effectiveRadius in drawSnowCapRect,
	// and narrow spans return an empty geometry without panicking.
	if empty := buildSnowCapGeom(12, 10, 3.0, 1.0); empty.capH != 0 {
		t.Fatalf("expected empty snow cap for narrow span, got capH=%v", empty.capH)
	}
}

func TestWinterWonderlandRendersBothModesAndReduceMotion(t *testing.T) {
	old := nowFunc
	nowFunc = func() time.Time { return time.Date(2026, time.December, 29, 12, 0, 0, 0, time.Local) }
	defer func() { nowFunc = old }()

	for _, appearance := range []Appearance{appearanceDark, appearanceLight} {
		a, driver := open(t)
		a.prefs.Appearance = appearance
		a.prefs.ReduceMotion = true
		a.applyPreferences()
		if err := driver.Paint(); err != nil {
			t.Fatalf("appearance=%v library paint: %v", appearance, err)
		}
		if a.p.Style != styleWinterWonderland {
			t.Fatalf("appearance=%v: style=%v, want Winter Wonderland", appearance, a.p.Style)
		}
		a.page = PageSettings
		if err := driver.Paint(); err != nil {
			t.Fatalf("appearance=%v settings paint: %v", appearance, err)
		}
	}
}

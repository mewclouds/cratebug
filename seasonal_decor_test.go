package main

import (
	"testing"
	"time"
)

func TestSeasonalStampsPremultipliedAndMasked(t *testing.T) {
	seenIDs := map[uint64]bool{}
	for _, dark := range []bool{true, false} {
		for kind := range seasonalStampCount {
			bmp := seasonalStamp(dark, kind)
			if bmp.Width <= 0 || bmp.Height <= 0 || len(bmp.Pix) != bmp.Width*bmp.Height*4 {
				t.Fatalf("dark=%v kind=%d: bad bitmap %dx%d len=%d", dark, kind, bmp.Width, bmp.Height, len(bmp.Pix))
			}
			if bmp.ID < seasonalBitmapIDBase || seenIDs[bmp.ID] {
				t.Fatalf("dark=%v kind=%d: bad or duplicate bitmap ID %d", dark, kind, bmp.ID)
			}
			seenIDs[bmp.ID] = true

			nonZero := 0
			for i := 0; i < len(bmp.Pix); i += 4 {
				b, g, r, a := bmp.Pix[i], bmp.Pix[i+1], bmp.Pix[i+2], bmp.Pix[i+3]
				if r > a || g > a || b > a {
					t.Fatalf("dark=%v kind=%d: non-premultiplied pixel BGRA=(%d,%d,%d,%d)", dark, kind, b, g, r, a)
				}
				if a > 0 {
					nonZero++
				}
			}
			if nonZero == 0 {
				t.Fatalf("dark=%v kind=%d: stamp is completely transparent", dark, kind)
			}

			// Verify outer rounded corner vertex is clipped transparent and opposite
			// inner corner fades cleanly to zero so no rectangular edge shows.
			spec := seasonalStampSpecs[kind]
			var outerX, outerY, innerX, innerY int
			switch spec.corner {
			case cornerTopRight:
				outerX, outerY = bmp.Width-1, 0
				innerX, innerY = 0, bmp.Height-1
			case cornerBottomLeft:
				outerX, outerY = 0, bmp.Height-1
				innerX, innerY = bmp.Width-1, 0
			default: // cornerBottomRight
				outerX, outerY = bmp.Width-1, bmp.Height-1
				innerX, innerY = 0, 0
			}
			if alpha := bmp.Pix[(outerY*bmp.Width+outerX)*4+3]; alpha != 0 {
				t.Errorf("dark=%v kind=%d: outer rounded vertex alpha=%d, want 0", dark, kind, alpha)
			}
			if alpha := bmp.Pix[(innerY*bmp.Width+innerX)*4+3]; alpha != 0 {
				t.Errorf("dark=%v kind=%d: inner edge alpha=%d, want 0", dark, kind, alpha)
			}
		}
	}
}

func TestAllSeasonalThemesRenderCleanly(t *testing.T) {
	dates := []struct {
		name  string
		date  time.Time
		style ThemeStyle
	}{
		{"sakura", time.Date(2026, time.April, 15, 12, 0, 0, 0, time.Local), styleSakuraSpring},
		{"summer", time.Date(2026, time.July, 15, 12, 0, 0, 0, time.Local), styleSummerSolstice},
		{"autumn", time.Date(2026, time.September, 20, 12, 0, 0, 0, time.Local), styleAutumnHarvest},
		{"valentines", time.Date(2026, time.February, 14, 12, 0, 0, 0, time.Local), styleValentinesDay},
		{"halloween", time.Date(2026, time.October, 31, 12, 0, 0, 0, time.Local), styleHalloween},
		{"christmas", time.Date(2026, time.December, 24, 12, 0, 0, 0, time.Local), styleChristmas},
		{"nye", time.Date(2026, time.December, 31, 12, 0, 0, 0, time.Local), styleNewYearsEve},
	}

	old := nowFunc
	defer func() { nowFunc = old }()

	a, driver := open(t)
	for _, tc := range dates {
		nowFunc = func() time.Time { return tc.date }
		for _, appearance := range []Appearance{appearanceDark, appearanceLight} {
			a.prefs.Appearance = appearance
			a.prefs.ReduceMotion = true
			a.folderEdit = nil
			a.page = PageLibrary
			a.applyPreferences()
			if err := driver.Paint(); err != nil {
				t.Fatalf("%s appearance=%v library paint: %v", tc.name, appearance, err)
			}
			if a.p.Style != tc.style {
				t.Fatalf("%s appearance=%v: style=%v, want %v", tc.name, appearance, a.p.Style, tc.style)
			}
			a.page = PageSettings
			if err := driver.Paint(); err != nil {
				t.Fatalf("%s appearance=%v settings paint: %v", tc.name, appearance, err)
			}
			// Verify modal decoration renders without panicking.
			a.page = PageLibrary
			a.folderEdit = &folderEditor{Action: folderNew, Destination: Root, open: true}
			if err := driver.Paint(); err != nil {
				t.Fatalf("%s appearance=%v modal paint: %v", tc.name, appearance, err)
			}
		}
	}
}

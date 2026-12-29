package main

import (
	"math"

	vapp "github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

const (
	pageInset            = 42
	rowTrailingInset     = 24
	toolbarTrailingInset = 12
	controlHeight        = 34
	compactControlHeight = 30
	iconButtonSize       = 30
	iconSize             = 16
	portraitBadgeSize    = 18
	portraitBadgeIcon    = 11
	chevronSize          = 14
	bodySize             = 14
	secondarySize        = 13
	smallSize            = 12
	titleSize            = 16
	headingSize          = 21
	contentWidth         = 680
)

type Appearance int

const (
	appearanceDark Appearance = iota
	appearanceLight
	appearanceSystem
)

type Accent int

const (
	accentMoss Accent = iota
	accentHoney
	accentSky
	accentLavender
)

var accents = []Accent{accentMoss, accentHoney, accentSky, accentLavender}

func (a Accent) label() string { return [...]string{"Moss", "Honey", "Sky", "Lavender"}[a] }

func (a Accent) color(dark bool) gfx.Color {
	if dark {
		return gfx.RGB24([...]uint32{0xa9c691, 0xe3b56c, 0x9cc3cf, 0xc0a6e3}[a])
	}
	return gfx.RGB24([...]uint32{0x46703d, 0x8a5a12, 0x2f6577, 0x6a4a9e}[a])
}

func (a Accent) onAccent(dark bool) gfx.Color {
	if dark {
		return gfx.RGB24([...]uint32{0x1a2413, 0x2a1e0b, 0x10222a, 0x251737}[a])
	}
	return gfx.RGB24(0xffffff)
}

// ThemeStyle is the design family. Material Accent You is the default: the
// chosen accent is the seed its tonal palette is derived from.
type ThemeStyle int

const (
	styleMaterialAccentYou ThemeStyle = iota
	styleCratebug
	styleWinterWonderland
	styleChristmas
	styleHalloween
	styleSakuraSpring
	styleSummerSolstice
	styleAutumnHarvest
	styleValentinesDay
	styleNewYearsEve
)

var themeStyles = []ThemeStyle{styleMaterialAccentYou, styleWinterWonderland, styleChristmas, styleHalloween, styleSakuraSpring, styleSummerSolstice, styleAutumnHarvest, styleValentinesDay, styleNewYearsEve, styleCratebug}

func (s ThemeStyle) label() string {
	return [...]string{"Material Accent You", "Cratebug", "Winter Wonderland", "Christmas", "Halloween", "Sakura Spring", "Summer Solstice", "Autumn Harvest", "Valentine's Day", "New Year's Eve"}[s]
}

type Preferences struct {
	Appearance        Appearance
	Accent            Accent
	Style             ThemeStyle
	StylePinned       bool
	SeasonalSurprises bool
	Compact           bool
	ReduceMotion      bool
	ConfirmationDelay bool
	LocationMessage   string
}

func newPreferences(reduceMotion bool) Preferences {
	return Preferences{SeasonalSurprises: true, ReduceMotion: reduceMotion}
}

func (p *Preferences) dark() bool {
	switch p.Appearance {
	case appearanceLight:
		return false
	case appearanceSystem:
		return vapp.SystemAppearance() != vapp.AppearanceLight
	}
	return true
}

// palette is the theme the controls read plus the tones the design adds.
type palette struct {
	gfx.Theme
	Dark          bool
	Style         ThemeStyle
	ControlRadius float32
	ButtonRadius  float32
	InputRadius   float32
	CardRadius    float32
	DialogRadius  float32
	Sidebar       gfx.Color
	Surface       gfx.Color
	SurfaceHover  gfx.Color
	SurfaceActive gfx.Color
	Button        gfx.Color
	ButtonHover   gfx.Color
	ButtonActive  gfx.Color
	Subtle        gfx.Color
	ListActive    gfx.Color
	Info          gfx.Color
	Overlay       gfx.Color
	Outline       gfx.Color
	Field         gfx.Color
	FieldBorder   gfx.Color
	NavActive     gfx.Color
	SegmentActive gfx.Color
	// Backdrop holds the seasonal gradient stops; empty in the everyday styles.
	Backdrop      []gfx.Color
	Particles     []gfx.Color
	ParticleShape int
}

func tones(dark bool) (canvas, sidebar, surface, text gfx.Color) {
	if dark {
		return gfx.RGB24(0x211e1a), gfx.RGB24(0x191613), gfx.RGB24(0x2b2723), gfx.RGB24(0xede6da)
	}
	return gfx.RGB24(0xf6f1e8), gfx.RGB24(0xe9e2d5), gfx.RGB24(0xfdfaf4), gfx.RGB24(0x2f2820)
}

func clampRange(value, lo, hi float32) float32 { return min(max(value, lo), hi) }

// hsl builds a color from hue (degrees), saturation and lightness in [0,1].
func hsl(hue, sat, light float32) gfx.Color {
	hue = float32(math.Mod(float64(hue), 360))
	if hue < 0 {
		hue += 360
	}
	c := (1 - math.Abs(2*float64(light)-1)) * float64(sat)
	x := c * (1 - math.Abs(math.Mod(float64(hue/60), 2)-1))
	m := float64(light) - c/2
	var r, g, b float64
	switch {
	case hue < 60:
		r, g, b = c, x, 0
	case hue < 120:
		r, g, b = x, c, 0
	case hue < 180:
		r, g, b = 0, c, x
	case hue < 240:
		r, g, b = 0, x, c
	case hue < 300:
		r, g, b = x, 0, c
	default:
		r, g, b = c, 0, x
	}
	return gfx.Color{
		Red:   float32(r + m),
		Green: float32(g + m),
		Blue:  float32(b + m),
		Alpha: 1,
	}
}

func hslOf(color gfx.Color) (hue, sat, light float32) {
	r, g, b := float64(color.Red), float64(color.Green), float64(color.Blue)
	hi, lo := math.Max(r, math.Max(g, b)), math.Min(r, math.Min(g, b))
	light = float32((hi + lo) / 2)
	if hi == lo {
		return 0, 0, light
	}
	d := hi - lo
	if light > 0.5 {
		sat = float32(d / (2 - hi - lo))
	} else {
		sat = float32(d / (hi + lo))
	}
	switch hi {
	case r:
		hue = float32(math.Mod((g-b)/d, 6))
	case g:
		hue = float32((b-r)/d + 2)
	default:
		hue = float32((r-g)/d + 4)
	}
	hue *= 60
	if hue < 0 {
		hue += 360
	}
	return hue, sat, light
}

func newPalette(dark bool, accent Accent, style ThemeStyle, reduceMotion bool) palette {
	tone := func(darkColor, lightColor uint32) gfx.Color {
		if dark {
			return gfx.RGB24(darkColor)
		}
		return gfx.RGB24(lightColor)
	}
	theme := gfx.LightTheme()
	if dark {
		theme = gfx.DarkTheme()
	}
	var canvas, sidebar, surface, text gfx.Color
	var surfaceHover, surfaceActive, button, buttonHover, buttonActive gfx.Color
	var subtle, info, popover, mutedFill, mutedForeground, border, outline, input gfx.Color
	var success, warning, danger, dangerForeground gfx.Color
	var field, fieldBorder, navActive, segmentActive, onSecondary gfx.Color
	var backdrop, particles []gfx.Color
	particleShape := particleNone
	controlRadius, buttonRadius, inputRadius := float32(10), float32(10), float32(10)
	cardRadius, dialogRadius := float32(14), float32(18)
	radiusControl, radiusSurface := float32(10), float32(14)
	primary := accent.color(dark)
	onPrimary := accent.onAccent(dark)
	listActiveAlpha := float32(0.13)

	if style == styleMaterialAccentYou {
		hue, sat, _ := hslOf(primary)
		neutralSat := clampRange(sat*0.35, 0.06, 0.16)
		textSat := clampRange(sat*0.25, 0.05, 0.12)
		midSat := clampRange(sat*0.30, 0.08, 0.18)
		tertiarySat := clampRange(sat*0.70, 0.25, 0.45)
		// Tonal steps following Material 3 surface/container roles, tinted
		// by the seed hue at low saturation.
		neutral := func(light float32) gfx.Color { return hsl(hue, neutralSat, light) }
		if dark {
			// Surface order matches the Cratebug style in both modes, darkest
			// outside: sidebar, then the main panel, then cards on it.
			canvas, sidebar, surface = neutral(0.10), neutral(0.07), neutral(0.13)
			surfaceHover, surfaceActive = neutral(0.16), neutral(0.20)
			text = hsl(hue, textSat, 0.92)
			mutedForeground, subtle = hsl(hue, textSat, 0.78), hsl(hue, textSat, 0.68)
			// Border stays a tonal step next to the surfaces, never an outline:
			// edges read from the fill change, as in the Cratebug style.
			border, outline = neutral(0.14), neutral(0.58)
			popover = neutral(0.19)
			field = neutral(0.20)
			button = hsl(hue, midSat, 0.24)
			navActive = button
			info = hsl(hue+50, tertiarySat, 0.72)
			success, warning = tone(0xa3c99a, 0), tone(0xe3b168, 0)
			danger, dangerForeground = gfx.RGB24(0xffb4ab), gfx.RGB24(0x690005)
		} else {
			canvas, sidebar, surface = neutral(0.94), neutral(0.90), neutral(0.98)
			surfaceHover, surfaceActive = neutral(0.96), neutral(0.93)
			text = hsl(hue, textSat, 0.10)
			mutedForeground, subtle = hsl(hue, textSat, 0.30), hsl(hue, textSat, 0.38)
			border, outline = neutral(0.96), neutral(0.55)
			popover = neutral(0.995)
			field = neutral(0.89)
			button = hsl(hue, midSat, 0.90)
			navActive = surface
			info = hsl(hue+50, tertiarySat, 0.38)
			success, warning = tone(0, 0x3f7340), tone(0, 0x8a5a12)
			danger, dangerForeground = gfx.RGB24(0xba1a1a), gfx.RGB24(0xffffff)
			listActiveAlpha = 0.14
		}
		input = outline
		mutedFill = sidebar
		buttonHover = button.Mix(primary, 0.08)
		buttonActive = button.Mix(primary, 0.12)
		fieldBorder = field
		segmentActive = button
		controlRadius, inputRadius = 12, 6
		buttonRadius = gfx.RadiusFull
		cardRadius, dialogRadius = 16, 24
		radiusControl, radiusSurface = 8, dialogRadius
	} else if style == styleWinterWonderland {
		// A fixed seasonal scheme built on obsidian night / glacier mist with
		// crisp snow white and frost highlights; the accent does not drive this style.
		if dark {
			sidebar = gfx.RGB24(0x0a0c10)
			canvas = gfx.RGB24(0x11141b)
			surface = gfx.RGB24(0x181c25)
			surfaceHover, surfaceActive = gfx.RGB24(0x202633), gfx.RGB24(0x283040)
			text = gfx.RGB24(0xeef3fa)
			mutedForeground, subtle = gfx.RGB24(0x9aa7bc), gfx.RGB24(0x7a879d)
			border, outline = gfx.RGB24(0x232a38), gfx.RGB24(0x6e7d96)
			input = gfx.RGB24(0x323a4b)
			popover = gfx.RGB24(0x181c25)
			field, fieldBorder = gfx.RGB24(0x131720), gfx.RGB24(0x283244)
			button = gfx.RGB24(0x212734)
			primary = gfx.RGB24(0xd4e4fb)
			onPrimary = gfx.RGB24(0x0e1522)
			onSecondary = gfx.RGB24(0xdde7f6)
			info = gfx.RGB24(0x9ec0f0)
			success, warning = tone(0xa3c99a, 0), tone(0xe3b168, 0)
			danger, dangerForeground = gfx.RGB24(0xffb4ab), gfx.RGB24(0x690005)
			backdrop = []gfx.Color{gfx.RGB24(0x06070a), gfx.RGB24(0x090b10), gfx.RGB24(0x0f141e)}
			particles = []gfx.Color{gfx.RGB24(0xffffff), gfx.RGB24(0xdceaff), gfx.RGB24(0xb9d2f7)}
			particleShape = particleSnow
			navActive = gfx.RGB24(0x1f2633)
			segmentActive = gfx.RGB24(0x262e3d)
		} else {
			sidebar = gfx.RGB24(0xdbe3ef)
			canvas = gfx.RGB24(0xebf1f8)
			surface = gfx.RGB24(0xf9fbfe)
			surfaceHover, surfaceActive = gfx.RGB24(0xf1f5fb), gfx.RGB24(0xe4ecf7)
			text = gfx.RGB24(0x161e2b)
			mutedForeground, subtle = gfx.RGB24(0x49586e), gfx.RGB24(0x5f6f87)
			border, outline = gfx.RGB24(0xd2deee), gfx.RGB24(0x6d819e)
			input = gfx.RGB24(0xc2d0e4)
			popover = gfx.RGB24(0xf9fbfe)
			field, fieldBorder = gfx.RGB24(0xffffff), gfx.RGB24(0xc5d4e8)
			button = gfx.RGB24(0xe1eaf5)
			primary = gfx.RGB24(0x244a7a)
			onPrimary = gfx.RGB24(0xffffff)
			onSecondary = gfx.RGB24(0x18263a)
			info = gfx.RGB24(0x3a6499)
			success, warning = tone(0, 0x3f7340), tone(0, 0x8a5a12)
			danger, dangerForeground = gfx.RGB24(0xba1a1a), gfx.RGB24(0xffffff)
			backdrop = []gfx.Color{gfx.RGB24(0xd3deee), gfx.RGB24(0xdfe8f4), gfx.RGB24(0xd8e3f2)}
			particles = []gfx.Color{gfx.RGB24(0xffffff), gfx.RGB24(0xf5faff), gfx.RGB24(0xbdd4f2)}
			particleShape = particleSnow
			navActive = surface
			segmentActive = gfx.RGB24(0xe2ebf7)
			listActiveAlpha = 0.14
		}
		mutedFill = sidebar
		buttonHover = button.Mix(primary, 0.08)
		buttonActive = button.Mix(primary, 0.12)
		controlRadius, inputRadius = 11, 10
		buttonRadius = gfx.RadiusFull
		cardRadius, dialogRadius = 18, 22
		radiusControl, radiusSurface = 10, dialogRadius
	} else if style == styleChristmas {
		if dark {
			sidebar = hsl(160, 0.30, 0.08)
			canvas = hsl(158, 0.28, 0.12)
			surface = hsl(156, 0.25, 0.16)
			surfaceHover, surfaceActive = hsl(156, 0.25, 0.19), hsl(156, 0.22, 0.23)
			text = hsl(38, 0.65, 0.90)
			mutedForeground, subtle = hsl(40, 0.30, 0.78), hsl(40, 0.25, 0.66)
			border, outline = hsl(155, 0.20, 0.19), hsl(150, 0.15, 0.52)
			popover = hsl(156, 0.22, 0.20)
			field = hsl(156, 0.25, 0.23)
			button = hsl(152, 0.28, 0.28)
			primary = hsl(0, 0.50, 0.70)
			onPrimary = hsl(0, 0.45, 0.16)
			info = hsl(152, 0.35, 0.70)
			success, warning = tone(0xa3c99a, 0), tone(0xe3b168, 0)
			danger, dangerForeground = hsl(0, 0.60, 0.74), hsl(0, 0.50, 0.16)
			backdrop = []gfx.Color{hsl(152, 0.35, 0.07), hsl(160, 0.30, 0.11), hsl(38, 0.40, 0.09)}
			particles = []gfx.Color{gfx.RGB24(0xffffff)}
			particleShape = particleSnow
			onSecondary = hsl(152, 0.28, 0.88)
			navActive = button
		} else {
			sidebar = hsl(38, 0.50, 0.85)
			canvas = gfx.RGB24(0xf5e8d0)
			surface = hsl(40, 0.70, 0.97)
			surfaceHover, surfaceActive = hsl(40, 0.60, 0.95), hsl(40, 0.50, 0.91)
			text = hsl(160, 0.30, 0.12)
			mutedForeground, subtle = hsl(150, 0.15, 0.30), hsl(150, 0.12, 0.42)
			border, outline = hsl(40, 0.35, 0.84), hsl(150, 0.12, 0.55)
			popover = hsl(40, 0.70, 0.99)
			field = hsl(40, 0.45, 0.87)
			button = hsl(152, 0.28, 0.87)
			primary = hsl(0, 0.50, 0.42)
			onPrimary = gfx.RGB24(0xffffff)
			info = hsl(152, 0.35, 0.36)
			success, warning = tone(0, 0x3f7340), tone(0, 0x8a5a12)
			danger, dangerForeground = hsl(0, 0.55, 0.40), gfx.RGB24(0xffffff)
			backdrop = []gfx.Color{hsl(152, 0.30, 0.78), gfx.RGB24(0xf5e8d0), hsl(38, 0.70, 0.82)}
			particles = []gfx.Color{gfx.RGB24(0xffffff)}
			particleShape = particleSnow
			onSecondary = hsl(152, 0.28, 0.14)
			navActive = surface
			listActiveAlpha = 0.14
		}
		input = outline
		mutedFill = sidebar
		buttonHover = button.Mix(primary, 0.08)
		buttonActive = button.Mix(primary, 0.12)
		fieldBorder = field
		segmentActive = button
		controlRadius, inputRadius = 12, 8
		buttonRadius = gfx.RadiusFull
		cardRadius, dialogRadius = 18, 24
		radiusControl, radiusSurface = 8, dialogRadius
	} else if style == styleHalloween {
		if dark {
			sidebar = hsl(262, 0.30, 0.09)
			canvas = hsl(260, 0.28, 0.13)
			surface = hsl(258, 0.25, 0.17)
			surfaceHover, surfaceActive = hsl(258, 0.25, 0.20), hsl(258, 0.22, 0.24)
			text = hsl(260, 0.40, 0.91)
			mutedForeground, subtle = hsl(260, 0.20, 0.78), hsl(260, 0.18, 0.67)
			border, outline = hsl(260, 0.22, 0.19), hsl(260, 0.20, 0.55)
			popover = hsl(258, 0.24, 0.21)
			field = hsl(258, 0.22, 0.24)
			button = hsl(262, 0.30, 0.32)
			primary = hsl(33, 0.85, 0.68)
			onPrimary = hsl(25, 0.60, 0.16)
			onSecondary = hsl(262, 0.30, 0.88)
			info = hsl(262, 0.45, 0.74)
			success, warning = tone(0xa3c99a, 0), tone(0xe3b168, 0)
			danger, dangerForeground = hsl(4, 0.60, 0.74), hsl(4, 0.50, 0.16)
			backdrop = []gfx.Color{hsl(262, 0.35, 0.07), hsl(275, 0.30, 0.11), hsl(33, 0.40, 0.09)}
			particles = []gfx.Color{hsl(260, 0.40, 0.92), hsl(262, 0.45, 0.80)}
			navActive = button
		} else {
			sidebar = hsl(260, 0.35, 0.88)
			canvas = hsl(260, 0.45, 0.93)
			surface = hsl(260, 0.70, 0.98)
			surfaceHover, surfaceActive = hsl(260, 0.55, 0.95), hsl(260, 0.40, 0.91)
			text = hsl(262, 0.35, 0.16)
			mutedForeground, subtle = hsl(260, 0.20, 0.36), hsl(260, 0.18, 0.48)
			border, outline = hsl(260, 0.30, 0.84), hsl(260, 0.22, 0.58)
			popover = hsl(260, 0.70, 0.99)
			field = hsl(260, 0.35, 0.87)
			button = hsl(262, 0.35, 0.90)
			primary = hsl(28, 0.80, 0.38)
			onPrimary = gfx.RGB24(0xffffff)
			onSecondary = hsl(262, 0.30, 0.20)
			info = hsl(262, 0.40, 0.48)
			success, warning = tone(0, 0x3f7340), tone(0, 0x8a5a12)
			danger, dangerForeground = hsl(4, 0.65, 0.42), gfx.RGB24(0xffffff)
			backdrop = []gfx.Color{hsl(262, 0.40, 0.78), hsl(260, 0.45, 0.93), hsl(33, 0.70, 0.84)}
			particles = []gfx.Color{hsl(262, 0.35, 0.68)}
			navActive = surface
			listActiveAlpha = 0.14
		}
		input = outline
		mutedFill = sidebar
		buttonHover = button.Mix(primary, 0.08)
		buttonActive = button.Mix(primary, 0.12)
		fieldBorder = field
		segmentActive = button
		particleShape = particleGhosts
		controlRadius, inputRadius = 12, 8
		buttonRadius = gfx.RadiusFull
		cardRadius, dialogRadius = 18, 24
		radiusControl, radiusSurface = 8, dialogRadius
	} else if style == styleSakuraSpring {
		if dark {
			sidebar = hsl(280, 0.18, 0.09)
			canvas = hsl(282, 0.15, 0.13)
			surface = hsl(280, 0.14, 0.17)
			surfaceHover, surfaceActive = hsl(280, 0.14, 0.20), hsl(280, 0.12, 0.24)
			text = hsl(335, 0.60, 0.92)
			mutedForeground, subtle = hsl(300, 0.15, 0.78), hsl(300, 0.12, 0.66)
			border, outline = hsl(282, 0.15, 0.19), hsl(300, 0.12, 0.55)
			popover = hsl(280, 0.16, 0.21)
			field = hsl(280, 0.15, 0.24)
			button = hsl(140, 0.18, 0.30)
			primary = hsl(340, 0.65, 0.78)
			onPrimary = hsl(330, 0.35, 0.18)
			onSecondary = hsl(140, 0.25, 0.88)
			info = hsl(265, 0.35, 0.76)
			success, warning = tone(0xa3c99a, 0), tone(0xe3b168, 0)
			danger, dangerForeground = hsl(4, 0.60, 0.74), hsl(4, 0.50, 0.16)
			backdrop = []gfx.Color{hsl(282, 0.25, 0.07), hsl(300, 0.20, 0.11), hsl(340, 0.30, 0.09)}
			particles = []gfx.Color{hsl(340, 0.70, 0.82), hsl(335, 0.75, 0.88)}
			navActive = button
		} else {
			sidebar = hsl(335, 0.55, 0.89)
			canvas = hsl(335, 0.75, 0.94)
			surface = hsl(335, 0.85, 0.98)
			surfaceHover, surfaceActive = hsl(335, 0.70, 0.96), hsl(335, 0.60, 0.92)
			text = hsl(285, 0.20, 0.16)
			mutedForeground, subtle = hsl(320, 0.18, 0.36), hsl(320, 0.15, 0.48)
			border, outline = hsl(335, 0.40, 0.88), hsl(320, 0.15, 0.58)
			popover = hsl(335, 0.85, 0.99)
			field = hsl(335, 0.50, 0.90)
			button = hsl(140, 0.22, 0.88)
			primary = hsl(340, 0.50, 0.42)
			onPrimary = gfx.RGB24(0xffffff)
			onSecondary = hsl(150, 0.25, 0.18)
			info = hsl(265, 0.35, 0.52)
			success, warning = tone(0, 0x3f7340), tone(0, 0x8a5a12)
			danger, dangerForeground = hsl(4, 0.65, 0.42), gfx.RGB24(0xffffff)
			backdrop = []gfx.Color{hsl(340, 0.60, 0.82), hsl(335, 0.75, 0.94), hsl(265, 0.45, 0.86)}
			particles = []gfx.Color{hsl(340, 0.65, 0.78), hsl(335, 0.70, 0.85)}
			navActive = surface
			listActiveAlpha = 0.14
		}
		input = outline
		mutedFill = sidebar
		buttonHover = button.Mix(primary, 0.08)
		buttonActive = button.Mix(primary, 0.12)
		fieldBorder = field
		segmentActive = button
		particleShape = particlePetals
		controlRadius, inputRadius = 12, 8
		buttonRadius = gfx.RadiusFull
		cardRadius, dialogRadius = 18, 24
		radiusControl, radiusSurface = 8, dialogRadius
	} else if style == styleSummerSolstice {
		if dark {
			sidebar = hsl(200, 0.45, 0.09)
			canvas = hsl(198, 0.40, 0.13)
			surface = hsl(196, 0.35, 0.17)
			surfaceHover, surfaceActive = hsl(196, 0.35, 0.20), hsl(196, 0.30, 0.24)
			text = hsl(160, 0.50, 0.90)
			mutedForeground, subtle = hsl(180, 0.30, 0.78), hsl(180, 0.25, 0.66)
			border, outline = hsl(198, 0.25, 0.19), hsl(180, 0.25, 0.55)
			popover = hsl(196, 0.30, 0.21)
			field = hsl(196, 0.30, 0.24)
			button = hsl(24, 0.45, 0.34)
			primary = hsl(178, 0.55, 0.66)
			onPrimary = hsl(200, 0.45, 0.12)
			onSecondary = hsl(30, 0.60, 0.90)
			info = hsl(44, 0.70, 0.72)
			success, warning = tone(0xa3c99a, 0), tone(0xe3b168, 0)
			danger, dangerForeground = hsl(4, 0.60, 0.74), hsl(4, 0.50, 0.16)
			backdrop = []gfx.Color{hsl(200, 0.45, 0.07), hsl(198, 0.35, 0.11), hsl(24, 0.40, 0.09)}
			particles = []gfx.Color{hsl(180, 0.60, 0.85), hsl(160, 0.55, 0.85)}
			navActive = button
		} else {
			sidebar = hsl(165, 0.40, 0.87)
			canvas = hsl(180, 0.45, 0.93)
			surface = hsl(180, 0.60, 0.97)
			surfaceHover, surfaceActive = hsl(182, 0.50, 0.95), hsl(182, 0.40, 0.91)
			text = hsl(200, 0.40, 0.14)
			mutedForeground, subtle = hsl(190, 0.25, 0.36), hsl(190, 0.20, 0.48)
			border, outline = hsl(180, 0.35, 0.86), hsl(185, 0.25, 0.55)
			popover = hsl(180, 0.70, 0.99)
			field = hsl(180, 0.40, 0.89)
			button = hsl(24, 0.70, 0.89)
			primary = hsl(180, 0.50, 0.34)
			onPrimary = gfx.RGB24(0xffffff)
			onSecondary = hsl(25, 0.50, 0.20)
			info = hsl(44, 0.80, 0.38)
			success, warning = tone(0, 0x3f7340), tone(0, 0x8a5a12)
			danger, dangerForeground = hsl(4, 0.65, 0.42), gfx.RGB24(0xffffff)
			backdrop = []gfx.Color{hsl(180, 0.50, 0.80), hsl(180, 0.45, 0.93), hsl(24, 0.70, 0.85)}
			particles = []gfx.Color{hsl(178, 0.55, 0.55), hsl(165, 0.50, 0.60)}
			navActive = surface
			listActiveAlpha = 0.14
		}
		input = outline
		mutedFill = sidebar
		buttonHover = button.Mix(primary, 0.08)
		buttonActive = button.Mix(primary, 0.12)
		fieldBorder = field
		segmentActive = button
		particleShape = particleBubbles
		controlRadius, inputRadius = 12, 8
		buttonRadius = gfx.RadiusFull
		cardRadius, dialogRadius = 18, 24
		radiusControl, radiusSurface = 8, dialogRadius
	} else if style == styleAutumnHarvest {
		if dark {
			sidebar = hsl(18, 0.25, 0.10)
			canvas = hsl(18, 0.22, 0.14)
			surface = hsl(20, 0.20, 0.18)
			surfaceHover, surfaceActive = hsl(20, 0.20, 0.21), hsl(20, 0.18, 0.25)
			text = hsl(38, 0.60, 0.90)
			mutedForeground, subtle = hsl(35, 0.25, 0.78), hsl(35, 0.20, 0.66)
			border, outline = hsl(20, 0.18, 0.20), hsl(30, 0.15, 0.55)
			popover = hsl(20, 0.20, 0.22)
			field = hsl(20, 0.20, 0.25)
			button = hsl(345, 0.25, 0.32)
			primary = hsl(36, 0.65, 0.68)
			onPrimary = hsl(20, 0.40, 0.14)
			onSecondary = hsl(350, 0.30, 0.88)
			info = hsl(80, 0.25, 0.70)
			success, warning = tone(0xa3c99a, 0), tone(0xe3b168, 0)
			danger, dangerForeground = hsl(4, 0.60, 0.74), hsl(4, 0.50, 0.16)
			backdrop = []gfx.Color{hsl(18, 0.30, 0.08), hsl(25, 0.25, 0.12), hsl(36, 0.35, 0.10)}
			particles = []gfx.Color{hsl(24, 0.60, 0.55), hsl(36, 0.65, 0.62), hsl(345, 0.40, 0.55), hsl(80, 0.30, 0.55)}
			navActive = button
		} else {
			sidebar = hsl(36, 0.45, 0.87)
			canvas = hsl(38, 0.60, 0.92)
			surface = hsl(38, 0.75, 0.97)
			surfaceHover, surfaceActive = hsl(38, 0.60, 0.95), hsl(38, 0.50, 0.91)
			text = hsl(15, 0.25, 0.16)
			mutedForeground, subtle = hsl(25, 0.18, 0.36), hsl(25, 0.15, 0.48)
			border, outline = hsl(36, 0.35, 0.86), hsl(30, 0.15, 0.56)
			popover = hsl(38, 0.80, 0.99)
			field = hsl(38, 0.45, 0.89)
			button = hsl(350, 0.30, 0.88)
			primary = hsl(24, 0.55, 0.36)
			onPrimary = gfx.RGB24(0xffffff)
			onSecondary = hsl(345, 0.30, 0.20)
			info = hsl(80, 0.28, 0.38)
			success, warning = tone(0, 0x3f7340), tone(0, 0x8a5a12)
			danger, dangerForeground = hsl(4, 0.65, 0.42), gfx.RGB24(0xffffff)
			backdrop = []gfx.Color{hsl(36, 0.55, 0.80), hsl(38, 0.60, 0.92), hsl(345, 0.40, 0.84)}
			particles = []gfx.Color{hsl(24, 0.60, 0.50), hsl(36, 0.65, 0.55), hsl(345, 0.40, 0.50), hsl(80, 0.30, 0.48)}
			navActive = surface
			listActiveAlpha = 0.14
		}
		input = outline
		mutedFill = sidebar
		buttonHover = button.Mix(primary, 0.08)
		buttonActive = button.Mix(primary, 0.12)
		fieldBorder = field
		segmentActive = button
		particleShape = particleLeaves
		controlRadius, inputRadius = 12, 8
		buttonRadius = gfx.RadiusFull
		cardRadius, dialogRadius = 18, 24
		radiusControl, radiusSurface = 8, dialogRadius
	} else if style == styleValentinesDay {
		if dark {
			sidebar = hsl(330, 0.25, 0.09)
			canvas = hsl(328, 0.22, 0.13)
			surface = hsl(326, 0.20, 0.17)
			surfaceHover, surfaceActive = hsl(326, 0.20, 0.20), hsl(326, 0.18, 0.24)
			text = hsl(335, 0.70, 0.92)
			mutedForeground, subtle = hsl(325, 0.20, 0.78), hsl(325, 0.15, 0.66)
			border, outline = hsl(328, 0.18, 0.19), hsl(320, 0.18, 0.55)
			popover = hsl(326, 0.20, 0.21)
			field = hsl(326, 0.20, 0.24)
			button = hsl(320, 0.25, 0.32)
			primary = hsl(335, 0.55, 0.72)
			onPrimary = hsl(330, 0.45, 0.16)
			onSecondary = hsl(325, 0.30, 0.90)
			info = hsl(270, 0.35, 0.78)
			success, warning = tone(0xa3c99a, 0), tone(0xe3b168, 0)
			danger, dangerForeground = hsl(4, 0.60, 0.74), hsl(4, 0.50, 0.16)
			backdrop = []gfx.Color{hsl(330, 0.30, 0.07), hsl(320, 0.25, 0.11), hsl(270, 0.25, 0.10)}
			particles = []gfx.Color{hsl(340, 0.70, 0.75), hsl(335, 0.65, 0.82)}
			navActive = button
		} else {
			sidebar = hsl(335, 0.45, 0.89)
			canvas = hsl(340, 0.65, 0.93)
			surface = hsl(340, 0.80, 0.97)
			surfaceHover, surfaceActive = hsl(340, 0.65, 0.95), hsl(340, 0.50, 0.91)
			text = hsl(320, 0.25, 0.16)
			mutedForeground, subtle = hsl(325, 0.18, 0.36), hsl(325, 0.15, 0.48)
			border, outline = hsl(335, 0.35, 0.88), hsl(320, 0.18, 0.58)
			popover = hsl(340, 0.85, 0.99)
			field = hsl(340, 0.50, 0.89)
			button = hsl(320, 0.35, 0.90)
			primary = hsl(335, 0.50, 0.44)
			onPrimary = gfx.RGB24(0xffffff)
			onSecondary = hsl(325, 0.30, 0.20)
			info = hsl(270, 0.35, 0.52)
			success, warning = tone(0, 0x3f7340), tone(0, 0x8a5a12)
			danger, dangerForeground = hsl(4, 0.65, 0.42), gfx.RGB24(0xffffff)
			backdrop = []gfx.Color{hsl(335, 0.55, 0.82), hsl(340, 0.65, 0.93), hsl(270, 0.40, 0.85)}
			particles = []gfx.Color{hsl(338, 0.60, 0.62), hsl(330, 0.55, 0.70)}
			navActive = surface
			listActiveAlpha = 0.14
		}
		input = outline
		mutedFill = sidebar
		buttonHover = button.Mix(primary, 0.08)
		buttonActive = button.Mix(primary, 0.12)
		fieldBorder = field
		segmentActive = button
		particleShape = particleHearts
		controlRadius, inputRadius = 12, 8
		buttonRadius = gfx.RadiusFull
		cardRadius, dialogRadius = 18, 24
		radiusControl, radiusSurface = 8, dialogRadius
	} else if style == styleNewYearsEve {
		if dark {
			sidebar = hsl(222, 0.40, 0.09)
			canvas = hsl(223, 0.38, 0.13)
			surface = hsl(222, 0.32, 0.17)
			surfaceHover, surfaceActive = hsl(222, 0.32, 0.20), hsl(222, 0.28, 0.24)
			text = hsl(42, 0.80, 0.92)
			mutedForeground, subtle = hsl(220, 0.25, 0.78), hsl(220, 0.20, 0.66)
			border, outline = hsl(222, 0.25, 0.19), hsl(225, 0.25, 0.58)
			popover = hsl(222, 0.30, 0.21)
			field = hsl(222, 0.30, 0.24)
			button = hsl(238, 0.30, 0.34)
			primary = hsl(42, 0.65, 0.72)
			onPrimary = hsl(222, 0.40, 0.14)
			onSecondary = hsl(230, 0.35, 0.90)
			info = hsl(230, 0.35, 0.76)
			success, warning = tone(0xa3c99a, 0), tone(0xe3b168, 0)
			danger, dangerForeground = hsl(4, 0.60, 0.74), hsl(4, 0.50, 0.16)
			backdrop = []gfx.Color{hsl(222, 0.45, 0.07), hsl(238, 0.35, 0.11), hsl(42, 0.45, 0.10)}
			particles = []gfx.Color{hsl(42, 0.75, 0.75), hsl(220, 0.30, 0.88), hsl(238, 0.45, 0.78)}
			navActive = button
		} else {
			sidebar = hsl(42, 0.60, 0.88)
			canvas = hsl(42, 0.85, 0.94)
			surface = hsl(45, 0.90, 0.98)
			surfaceHover, surfaceActive = hsl(44, 0.75, 0.96), hsl(44, 0.60, 0.92)
			text = hsl(222, 0.35, 0.16)
			mutedForeground, subtle = hsl(225, 0.20, 0.36), hsl(225, 0.18, 0.48)
			border, outline = hsl(42, 0.45, 0.88), hsl(225, 0.20, 0.58)
			popover = hsl(45, 0.95, 0.99)
			field = hsl(42, 0.55, 0.90)
			button = hsl(238, 0.30, 0.90)
			primary = hsl(38, 0.60, 0.36)
			onPrimary = gfx.RGB24(0xffffff)
			onSecondary = hsl(235, 0.35, 0.18)
			info = hsl(238, 0.35, 0.50)
			success, warning = tone(0, 0x3f7340), tone(0, 0x8a5a12)
			danger, dangerForeground = hsl(4, 0.65, 0.42), gfx.RGB24(0xffffff)
			backdrop = []gfx.Color{hsl(238, 0.35, 0.82), hsl(42, 0.85, 0.94), hsl(42, 0.70, 0.84)}
			particles = []gfx.Color{hsl(38, 0.70, 0.45), hsl(230, 0.30, 0.60), hsl(42, 0.80, 0.55)}
			navActive = surface
			listActiveAlpha = 0.14
		}
		input = outline
		mutedFill = sidebar
		buttonHover = button.Mix(primary, 0.08)
		buttonActive = button.Mix(primary, 0.12)
		fieldBorder = field
		segmentActive = button
		particleShape = particleSparkles
		controlRadius, inputRadius = 12, 8
		buttonRadius = gfx.RadiusFull
		cardRadius, dialogRadius = 18, 24
		radiusControl, radiusSurface = 8, dialogRadius
	} else {
		canvas, sidebar, surface, text = tones(dark)
		surfaceHover = tone(0x332e29, 0xefe9dd)
		surfaceActive = tone(0x3c362f, 0xe6dfd1)
		button = tone(0x37312b, 0xebe4d7)
		buttonHover = tone(0x403932, 0xe2dacb)
		buttonActive = tone(0x484038, 0xd9d0bf)
		subtle = tone(0x8c8377, 0x74695c)
		info = tone(0x9dbfd8, 0x2f6577)
		popover = tone(0x302b26, 0xfffdf8)
		mutedFill = surface
		mutedForeground = tone(0xa89e90, 0x6b6156)
		border = tone(0x38322c, 0xe2dacb)
		outline = border
		input = tone(0x443d36, 0xd2c8b6)
		success = tone(0xa3c99a, 0x3f7340)
		warning = tone(0xe3b168, 0x8a5a12)
		danger = tone(0xe58c7a, 0xa8402f)
		dangerForeground = tone(0x2b110c, 0xffffff)
		field, fieldBorder = surface, surface
		navActive, segmentActive = surface, surfaceActive
		if !dark {
			listActiveAlpha = 0.14
		}
	}

	p := palette{
		Dark:          dark,
		Style:         style,
		ControlRadius: controlRadius,
		ButtonRadius:  buttonRadius,
		InputRadius:   inputRadius,
		CardRadius:    cardRadius,
		DialogRadius:  dialogRadius,
		Sidebar:       sidebar,
		Surface:       surface,
		SurfaceHover:  surfaceHover,
		SurfaceActive: surfaceActive,
		Button:        button,
		ButtonHover:   buttonHover,
		ButtonActive:  buttonActive,
		Subtle:        subtle,
		Info:          info,
		Outline:       outline,
		Field:         field,
		FieldBorder:   fieldBorder,
		NavActive:     navActive,
		SegmentActive: segmentActive,
		Backdrop:      backdrop,
		Particles:     particles,
		ParticleShape: particleShape,
	}
	p.ListActive = primary.WithAlpha(listActiveAlpha)
	if dark {
		p.Overlay = gfx.RGB24(0x0c0a08).WithAlpha(0.58)
	} else {
		p.Overlay = gfx.RGB24(0x2f2820).WithAlpha(0.28)
	}
	if style == styleWinterWonderland {
		p.Overlay = gfx.RGB24(0x142236).WithAlpha(0.32)
		if dark {
			p.Overlay = gfx.RGB24(0x020408).WithAlpha(0.68)
		}
	}
	if style == styleMaterialAccentYou {
		p.Overlay = gfx.RGB24(0x141218).WithAlpha(0.32)
		if dark {
			p.Overlay = gfx.RGB24(0x000000).WithAlpha(0.6)
		}
	}
	theme.Background = canvas
	theme.Foreground = text
	theme.Card = surface
	theme.CardForeground = text
	theme.CardElevated = surfaceHover
	theme.Popover = popover
	theme.PopoverForeground = text
	theme.Muted = mutedFill
	theme.MutedForeground = mutedForeground
	theme.Border = border
	theme.Hover = surfaceHover
	theme.Input = input
	theme.Primary = primary
	theme.PrimaryForeground = onPrimary
	theme.Secondary = button
	if style == styleMaterialAccentYou {
		// The tonal button's label is the on-secondary-container tone, a
		// shade of the seed rather than the full-strength text tone.
		hue, sat, _ := hslOf(primary)
		midSat := clampRange(sat*0.30, 0.08, 0.18)
		if dark {
			theme.SecondaryForeground = hsl(hue, midSat, 0.90)
		} else {
			theme.SecondaryForeground = hsl(hue, midSat, 0.14)
		}
	} else if onSecondary != (gfx.Color{}) {
		theme.SecondaryForeground = onSecondary
	} else {
		theme.SecondaryForeground = text
	}
	theme.Accent = surfaceHover
	theme.AccentForeground = text
	theme.Selection = primary.WithAlpha(0.3)
	theme.Ring = primary
	theme.Success = success
	theme.Warning = warning
	theme.Danger = danger
	theme.DangerForeground = dangerForeground
	theme.Metrics.ControlHeight = controlHeight
	theme.Metrics.RadiusControl = radiusControl
	theme.Metrics.RadiusSurface = radiusSurface
	theme.Metrics.FontSizeM = bodySize
	theme.Metrics.FontSizeS = smallSize
	if reduceMotion {
		theme.Transition = gfx.Motion{}
	}
	p.Theme = theme
	return p
}

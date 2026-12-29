# Cratebug themes

Cratebug has two everyday styles. Material Accent You, the default, tints the window and controls
with the selected accent. The original Cratebug style keeps its cream and brown backgrounds.

"Seasonal surprises" is on by default. The calendar covers the whole year, so a fresh install opens
with a seasonal theme. Let users discover it without banners or notifications.

## How Cratebug chooses a style

Open Appearance in Settings to change the style. System, Light and Dark work with every style.
Seasonal themes use their own colors without changing the saved accent.

- Choose an everyday style to pin it year-round.
- A seasonal pin applies only during that theme's dates. For example, pinning Winter Wonderland
  overrides Christmas in December. When the window ends, the saved seasonal style is wiped back
  to Material Accent You and the pin is cleared: seasonal styles are limited edition and do not
  carry to next year.
- Choose "Follow seasons" to clear the pin. When no pin applies, Cratebug uses the calendar.

With "Seasonal surprises" on, Settings lists the everyday styles and the themes currently in
season. Turning it off clears the pin and hides seasonal tiles, effects and pin controls. Cratebug
uses the saved everyday style, or Material Accent You if the saved style is seasonal.

## Calendar

Cratebug uses the local date and includes both the first and last day. Holidays have priority 20
and take precedence over seasons at priority 10. For example, Winter Wonderland runs between
Christmas and New Year's Eve from December 27 through 30.

| Theme | Dates | Effect | Ladybug accessory |
| --- | --- | --- | --- |
| Winter Wonderland | December through February | Snow, snow caps & corner frost | Crate snow rim |
| Sakura Spring | March through May | Tumbling petals, corner branch & rested petals | Blossom |
| Summer Solstice | June through August | Gleaming bubbles, sunlit rim & corner caustics | Sunglasses |
| Autumn Harvest | September through November | Swaying leaves & settled lower-corner leaf clusters | Scarf |
| Valentine's Day | February 10 to 14 | Rising hearts & rose-gold corner filigree | Heart |
| Halloween | October 1 to 31 | Expressive ghosts & corner cobweb | Witch hat |
| Christmas | December 1 to 26 | Warm-glint snow, string lights, pine holly & warm snow caps | Santa hat |
| New Year's Eve | December 31 to January 2 | Star sparkles, confetti & champagne starburst corners | Party hat |

## Colors

These colors guide the palettes. For the exact light and dark colors of each control, see
`newPalette` in [theme.go](theme.go).

| Theme | Reference colors |
| --- | --- |
| Winter Wonderland | Obsidian night `#0A0C10`, glacier mist `#EBF1F8`, snow white `#F1F6FF`, glacial frost `#D4E4FB` / `#244A7A` |
| Sakura Spring | Sakura pink `#F2A7BE`, sage `#98B89A`, petal white `#FFF0F5`, lavender `#C4B5DE`, plum `#251D2D` |
| Summer Solstice | Turquoise `#54C7C3`, peach `#FFB38A`, gold `#F4D477`, seafoam `#BCE5D5`, deep blue `#142C38` |
| Autumn Harvest | Burnt orange `#C97945`, amber `#E5B567`, burgundy `#9C4657`, olive `#929B70`, chestnut `#2D211F` |
| Valentine's Day | Dusty rose `#D989A6`, raspberry `#BE527C`, blush `#F5C5D5`, lavender `#BFA5D9`, rosewood `#301F2C` |
| Halloween | Pumpkin orange `#F59E42`, purple `#9875D1`, dark violet `#191426`, ghost white `#E8E3F3`, violet `#342344` |
| Christmas | Cranberry `#C94C4C`, gold `#E8C581`, evergreen `#39785B`, pine `#142B23`, cream `#F5E8D0` |
| New Year's Eve | Gold `#E8CB86`, midnight blue `#17243F`, silver `#D2DAE8`, indigo `#777BC4`, warm white `#FFF4DF` |

Keep the sidebar darkest, the main panel lighter and the cards lightest in both modes. Separate
cards, fields and segmented controls with different fills. Keep keyboard focus rings and checkbox
outlines visible. Maintain at least 4.5:1 contrast for text on panels, cards and buttons.

## Rendering

`Preferences.Style` records the user's choice. `effectiveStyleAt` in [seasonal.go](seasonal.go)
returns the style to display. Use it for the selection marker and appearance previews too.

On each paint, `view` checks whether the active style changed. If it did, `applyPreferences`
rebuilds `a.p`. No timer is needed: startup and `view` also wipe an expired saved seasonal
style (see `resetExpiredSeasonalStyle`) and save that reset to `settings.json` once.

[particles.go](particles.go) draws a fixed number of particles above the page and below menus and
dialogs. The overlay never handles input. With "Reduce motion" on, the overlay draws the particles
in fixed positions and stops requesting frames. [frost.go](frost.go) adds static organic snow caps
along top surface rims and cached crystalline corner hoarfrost stamps for Winter Wonderland, and
[seasonal_decor.go](seasonal_decor.go) adds tailored non-duplicated surface touches for the other
seven seasonal themes (single touch on Library and Settings, full signature touch on Modals).

[brand.go](brand.go) changes the ladybug's accessories with the active style. Keep its expressions
visible. The window icon changes only at startup. If Christmas is active, `config()` in
[app.go](app.go) loads `assets/cratebug-icon-christmas.png` instead of `assets/cratebug-icon.png`.
Keep seasonal SVGs and PNGs separate from the originals.

## Add a seasonal theme

1. Append a `ThemeStyle` value in `theme.go`. Keep existing numbers stable because `settings.json`
   stores them. Add the label and place the style in `themeStyles`.
2. Extend the range of valid styles in both places that read saved preferences, `startup` in
   [scan.go](scan.go) and `savedEffectiveStyle` in `seasonal.go`.
3. Add an entry to `seasonalThemes` in `seasonal.go`. Set its priority and use `inWindow` for the
   date range. It handles periods that span two years.
4. Define both palettes in `newPalette`, including the three gradient stops and particle colors.
   Reuse the existing particle shapes and mascot drawing code where possible. Avoid new dependencies.
5. Cover the first and last day, adjacent dates and overlaps in `TestSeasonalResolution`.
   `TestSeasonalPalettes` checks every registered theme in both modes.

For a screenshot on a specific date, set `CRATEBUG_SEASONAL_DATE=2026-10-31` on the
[headless command](AGENTS.md#check-the-ui-without-a-window). This example selects Halloween with
fresh settings. Tests can replace `nowFunc` without changing the system clock.

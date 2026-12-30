# Cratebug themes

Cratebug has two everyday styles. Material Accent You is the default and tints the window and controls with the chosen accent. The original Cratebug style keeps its cream and brown backgrounds while still using the chosen accent for controls.

Seasonal surprises are on by default. The calendar covers the whole year, so a fresh install opens with the theme currently in season. Let users discover seasonal themes without banners or notifications.

## Preview

All ten styles work with Dark, Light, and System modes. The screenshots below show dark mode, with the Lavender accent selected for the two everyday styles.

### Everyday styles

| Material Accent You | Cratebug |
| --- | --- |
| ![Material Accent You dark mode with Lavender accent](assets/library-preview.png) | ![Cratebug dark mode with Lavender accent](assets/themes/cratebug.png) |

### Seasons

| Winter Wonderland, December through February | Sakura Spring, March through May |
| --- | --- |
| ![Winter Wonderland theme](assets/themes/winter-wonderland.png) | ![Sakura Spring theme](assets/themes/sakura-spring.png) |

| Summer Solstice, June through August | Autumn Harvest, September through November |
| --- | --- |
| ![Summer Solstice theme](assets/themes/summer-solstice.png) | ![Autumn Harvest theme](assets/themes/autumn-harvest.png) |

### Holidays

| Valentine's Day, February 10 to 14 | Halloween, October 1 to 31 |
| --- | --- |
| ![Valentine's Day theme](assets/themes/valentines-day.png) | ![Halloween theme](assets/themes/halloween.png) |

| Christmas, December 1 to 26 | New Year's Eve, December 31 to January 2 |
| --- | --- |
| ![Christmas theme](assets/themes/christmas.png) | ![New Year's Eve theme](assets/themes/new-years-eve.png) |

## How Cratebug chooses a style

Open Appearance in Settings to change the style. System, Light, and Dark work with every style. Seasonal themes use their own colors and leave your saved accent alone.

- Pick an everyday style to pin it year-round.
- Pin a seasonal theme to keep it active during its date window. For example, pinning Winter Wonderland overrides Christmas in December. Once the window ends, Cratebug resets the saved seasonal style to Material Accent You and clears the pin. Seasonal styles do not carry over to next year.
- Pick "Follow seasons" to clear the pin. When no pin applies, Cratebug follows the calendar.

When "Seasonal surprises" is on, Settings lists the everyday styles and the themes in season. Turning it off clears any pin and hides seasonal tiles, effects, and pin controls. Cratebug then falls back to the saved everyday style, or Material Accent You if the saved style was seasonal.

## Calendar

Cratebug reads the local date and includes both the first and last day of each range. Holidays have priority 20 and override seasons at priority 10. For example, Winter Wonderland shows between Christmas and New Year's Eve from December 27 through December 30.

| Theme | Dates | Effect | Ladybug accessory |
| --- | --- | --- | --- |
| Winter Wonderland | December through February | Snow, snow caps, and corner frost | Crate snow rim |
| Sakura Spring | March through May | Tumbling petals, corner branch, and rested petals | Blossom |
| Summer Solstice | June through August | Bubbles, sunlit rim, and corner caustics | Sunglasses |
| Autumn Harvest | September through November | Swaying leaves and lower-corner leaf clusters | Scarf |
| Valentine's Day | February 10 to 14 | Rising hearts and rose-gold corner filigree | Heart |
| Halloween | October 1 to 31 | Ghosts and corner cobweb with a spider | Witch hat |
| Christmas | December 1 to 26 | Warm-glint snow, string lights, pine holly, and warm snow caps | Santa hat |
| New Year's Eve | December 31 to January 2 | Star sparkles, confetti, and champagne starburst corners | Party hat |

## Colors

These values guide the palettes. See `newPalette` in [theme.go](theme.go) for the exact light and dark color of each control.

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

Keep the sidebar darkest, the main panel lighter, and the cards lightest in both modes. Give cards, fields, and segmented controls separate fills. Keep keyboard focus rings and checkbox outlines easy to see, and keep at least 4.5:1 contrast for text on panels, cards, and buttons.

## Rendering

`Preferences.Style` stores the user's choice. `effectiveStyleAt` in [seasonal.go](seasonal.go) returns the style to display, and both selection markers and appearance previews use it.

On each paint, `view` checks whether the active style changed and calls `applyPreferences` to rebuild `a.p` if needed. No timer runs for theme expiration. Both startup and `view` call `resetExpiredSeasonalStyle` to clear an expired seasonal style and save that change to `settings.json` once.

[particles.go](particles.go) draws a fixed number of particles above the page and below menus and dialogs. That overlay never handles input. When "Reduce motion" is on, the overlay draws particles in fixed positions and stops requesting frames. [frost.go](frost.go) adds static snow caps along top surface rims and cached corner hoarfrost stamps for Winter Wonderland. [seasonal_decor.go](seasonal_decor.go) handles surface touches for the other seven seasonal themes, drawing a single touch on Library and Settings and the full touch on modals.

[brand.go](brand.go) swaps the ladybug's accessories for the active style. Keep its expressions visible. The window icon changes only at startup. When Christmas is active, `config()` in [app.go](app.go) loads `assets/cratebug-icon-christmas.png` instead of `assets/cratebug-icon.png`. Keep seasonal SVGs and PNGs separate from the originals.

## Add a seasonal theme

1. Append a `ThemeStyle` value in [theme.go](theme.go). Keep existing numbers unchanged because `settings.json` stores them. Add the label and place the style in `themeStyles`.
2. Extend the valid style range in both places that read saved preferences, `startup` in [scan.go](scan.go) and `savedEffectiveStyle` in [seasonal.go](seasonal.go).
3. Add an entry to `seasonalThemes` in [seasonal.go](seasonal.go). Set its priority and pass the date range to `inWindow`, which handles ranges that cross the new year.
4. Define both light and dark palettes in `newPalette`, including the three backdrop gradient stops and particle colors. Reuse existing particle shapes and mascot drawing code where possible, and avoid new dependencies.
5. Test the first and last day, adjacent dates, and overlaps in `TestSeasonalResolution`. `TestSeasonalPalettes` checks every registered theme in both modes.

To take a screenshot on a specific date, set `CRATEBUG_SEASONAL_DATE=2026-10-31` when running the [headless command](AGENTS.md#check-the-ui-without-a-window). That example selects Halloween with fresh settings. Tests can replace `nowFunc` instead of changing the system clock.

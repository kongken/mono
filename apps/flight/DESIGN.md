---
version: alpha
name: Pigment Mist
description: "A quiet painter's-workbench iOS style: a mist-blue paper canvas, slate-blue semibold titles, one tonal blue-grey card with a 1pt outline as the primary call to action, and flat posterized artwork whose extracted swatch strip and nine-step value scale are the only real colour on screen. Chrome stays monochrome slate so the pigments can speak."
colors:
  primary: "#33608C"
  accent: "#C98F3C"
  light:
    canvas: "#F7F9FE"
    surface: "#FFFFFF"
    tonal: "#E2E9F2"
    tonal-deep: "#CFDAE7"
    outline: "#B7C5D6"
    hairline: "#DFE5EE"
    slate: "#33608C"
    slate-deep: "#1F3F5F"
    ink: "#1C2530"
    secondary: "#6F7885"
    tertiary: "#9AA3B0"
    snackbar: "#2C3238"
    snackbar-action: "#A9C7E6"
    value-1: "#161B22"
    value-5: "#7A8592"
    value-9: "#EEF1F5"
  dark:
    canvas: "#11161C"
    surface: "#1A2129"
    tonal: "#222D3A"
    tonal-deep: "#2D3B4C"
    outline: "#3D4E62"
    hairline: "#28323E"
    slate: "#9DC0E4"
    slate-deep: "#CFE1F3"
    ink: "#E8EDF3"
    secondary: "#98A2AF"
    tertiary: "#667180"
    snackbar: "#E3E8EE"
    snackbar-action: "#33608C"
    value-1: "#0B0E12"
    value-5: "#7A8592"
    value-9: "#EEF1F5"
typography:
  display: { fontFamily: SF Pro, fontSize: 30px, fontWeight: 600, lineHeight: 1.15, letterSpacing: -0.4px }
  nav-title: { fontFamily: SF Pro, fontSize: 18px, fontWeight: 600, lineHeight: 1.2 }
  card-title: { fontFamily: SF Pro, fontSize: 17px, fontWeight: 600, lineHeight: 1.25 }
  figure: { fontFamily: SF Pro, fontSize: 21px, fontWeight: 600, lineHeight: 1.1 }
  section: { fontFamily: SF Pro, fontSize: 15px, fontWeight: 500, lineHeight: 1.2 }
  card-head: { fontFamily: SF Pro, fontSize: 15px, fontWeight: 600, lineHeight: 1.2 }
  body: { fontFamily: SF Pro, fontSize: 14.5px, fontWeight: 400, lineHeight: 1.4 }
  meta: { fontFamily: SF Pro, fontSize: 13.5px, fontWeight: 400, lineHeight: 1.3 }
  button: { fontFamily: SF Pro, fontSize: 15.5px, fontWeight: 600, lineHeight: 1.0 }
  chip: { fontFamily: SF Pro, fontSize: 13.5px, fontWeight: 500, lineHeight: 1.0 }
  pigment-code: { fontFamily: SF Mono, fontSize: 11.5px, fontWeight: 400, lineHeight: 1.0 }
  tab: { fontFamily: SF Pro, fontSize: 11px, fontWeight: 500, lineHeight: 1.0 }
rounded:
  swatch-strip: 3px
  snackbar: 6px
  chip: 9px
  thumb: 10px
  button: 14px
  tile: 16px
  card: 18px
  tab-indicator: 9999px
  disc: 9999px
spacing:
  margin: 20px
  card-padding: 16px
  card-gap: 12px
  section-gap: 24px
  swatch-gap: 2px
  button-height: 50px
  chip-height: 32px
  snackbar-height: 48px
  tab-indicator: 58px
---

# Design System: Pigment Mist (iOS)

All dimensions are iOS points (front matter writes `px`; 1px = 1pt). Reference device: iPhone 17 Pro, 402pt wide. Demo product: **Limnery**, a study tool that breaks a reference photo into flat shapes, a nine-step value scale and a mixable paint recipe.

## 1. Visual Theme & Atmosphere

Pigment Mist is a studio wall on an overcast morning. The canvas is a barely-blue paper white (`#F7F9FE`) — cool enough that warm pigments look warmer on it, light enough that it never competes with a painting. Everything the app itself says is spoken in one hue family: **slate blue** (`#33608C`) for titles and actions, blue-greys for surfaces and outlines, neutral cool greys for prose. The interface is deliberately tonal and a little shy.

That restraint exists for one reason: **the only saturated colour on screen comes from the user's own picture.** Artwork is drawn as flat, hard-edged posterized shapes — no gradients, no blur — and every piece of art travels with its **swatch strip**, a contiguous row of the six colours it was simplified to. Next to it lives the **nine-step value scale**, dark to light, which reappears as a histogram, a selector and a legend. Strip and scale are the system's signature; they should be recognisable at thumbnail size.

Surfaces come in two tiers: the **tonal card** (`#E2E9F2`, 1pt `#B7C5D6` outline) marks the one thing to tap; the **paper card** (white, 1pt `#DFE5EE` hairline) holds what you read. Cards carry no shadow; only the temporary charcoal snackbar floats.

**Key Characteristics:**
- Slate-blue `#33608C` semibold titles, left-aligned, 30pt on root screens
- Tonal card `#E2E9F2` + 1pt outline `#B7C5D6`, 18pt continuous radius — one primary per screen
- Flat posterized artwork: hard polygon edges, 5–6 fills, no gradients
- Swatch strip glued to every artwork (2pt gaps in rows, 0pt gaps when full-bleed under an image)
- Nine-step cool-grey value scale used as chart, picker and legend
- Charcoal snackbar `#2C3238`, 6pt radius, pale-blue action label

## 2. Color Palette & Roles

### Chrome (the app's own voice)
- **Slate** `#33608C`: display titles, primary card titles, solid button fill, selected chart bar, links such as "All 14".
- **Slate Deep** `#1F3F5F`: labels sitting on tonal-deep (selected chip, selected tab, overlay badges).
- **Ink** `#1C2530`: card heads, figures, row titles, toolbar glyphs.
- **Secondary** `#6F7885` for prose and labels; **Tertiary** `#9AA3B0` for timestamps, codes and axes.

### Surfaces
- **Canvas** `#F7F9FE` — the only background, also the tab dock and bottom action bar fill.
- **Tonal** `#E2E9F2` — primary card, hero tile, secondary button.
- **Tonal Deep** `#CFDAE7` — icon discs, selected chip/tab/segment, inactive chart bars.
- **Surface** `#FFFFFF` — reading cards and list rows.
- **Outline** `#B7C5D6` (1pt) on tonal surfaces and artwork; **Hairline** `#DFE5EE` (1pt) on paper cards and dividers.

### Content colour (never used for chrome)
- **Extracted palettes**: six swatches per study, e.g. Harbour at Dusk `#E9C9A0 #F3E3C4 #9FB2C6 #5C7A99 #2B4560 #D98A5B`.
- **Value scale**: `#161B22 #2B333D #434D59 #5D6875 #7A8592 #98A2AE #B6BEC8 #D3D9E0 #EEF1F5`. Steps 8–9 receive a 1pt outline so they hold their shape on white.

## 3. Typography & Hierarchy

| Role | Font | Size | Weight | Tracking | Use |
|---|---|---|---|---|---|
| Display | SF Pro | 30pt | 600 | −0.4 | Root screen title in Slate |
| Card Title | SF Pro | 17pt | 600 | 0 | Primary card and featured study titles |
| Figure | SF Pro | 21pt | 600 | 0 | Stat tiles, monospaced digits |
| Section | SF Pro | 15pt | 500 | 0 | "Get started", "Recent" in Secondary |
| Body | SF Pro | 14.5pt | 400 | 0 | Tips and descriptions, +2pt line spacing |
| Button | SF Pro | 15.5pt | 600 | 0 | Bottom action pair |
| Pigment Code | SF Mono | 11.5pt | 400 | 0 | `PB29`, `PBr7`, `PW6` |

Principles: one sans family; weight does the hierarchy (600 titled, 500 labels, 400 prose) and colour separates voice — Slate is the app, Ink is your data, grey explains. Sentence case; changing numerals use `.monospacedDigit()`; pigment codes are the only monospaced text.

## 4. Component & Surface Craft

- **Tonal primary card**: tonal fill, 1pt outline, 18pt radius, 16pt padding. 48pt icon disc · title (17/600 Slate) + one-line description (13.5 Secondary) · trailing 13pt chevron in Slate.
- **Paper card**: white, 1pt hairline, 18pt radius, 14–16pt padding. Head row = card head left, a short insight or link right.
- **Artwork frame**: 18pt radius, 1pt outline, clipped. Overlays: a 24–26pt capsule badge (canvas at 92% opacity) top-left over the sky, never over the tree line, or a three-way mode segment on opaque canvas (11pt radius, 4pt inset, selected = tonal-deep 8pt radius). Metadata under a colour name breaks at a separator onto its own line rather than wrapping mid-string.
- **Swatch strip**: under a hero image it is full-bleed, 8pt tall, no gaps; inside rows it is 12pt tall, 2pt gaps, 3pt outer radius; on the cover it is 26pt tall with a 2pt canvas-coloured keyline.
- **Buttons**: 50pt tall, 14pt radius, side by side with 10pt gap. Secondary = tonal + outline + Slate label; primary = solid Slate + white label. Pressed: opacity 0.85.
- **Snackbar**: 48pt, 6pt radius, charcoal, message left, text action right, shadow `black 18% / r8 / y4`, 8pt above the home indicator.
- **Tab dock**: canvas fill with a 1pt top hairline; four items; selected glyph is filled, Slate Deep, on a 58×30 tonal-deep capsule.

## 5. Layout, Spacing & Rhythm

- Screen margin 20pt; cards span the full content width (362pt).
- Root header: display title 8pt below the safe area, 14pt Secondary subtitle 3pt beneath, trailing 40pt circular actions.
- Card gap 12–14pt; section label sits 22–24pt below the previous block and 12–16pt above its content.

## 6. Data, Media & Interactive States

- **Value histogram**: nine columns, each filled with its own value-scale grey, 4pt radius, height proportional to share; the percentage sits above in 10.5pt, the step number below. The dominant step's labels turn Slate.
- **Hue donut**: 11pt stroke, butt caps, 5° gaps between segments, colours taken from the hue families themselves; centre shows one figure plus a one-word caption. Legend lists at most three families.
- **Weekly bars**: tonal-deep columns, best day in solid Slate; match quality is a Slate check + "96% match", never green.
- **Value selector**: nine 26pt chips; the active step gets a 2.5pt Slate ring offset 3pt outward and a 4pt Slate dot beneath.

## 7. Do's & Don'ts

**Do**
- Keep chrome within the slate / blue-grey family so extracted pigments are the only strong colour.
- Attach a swatch strip to every artwork, at every size.
- Draw art as flat hard-edged shapes; simplification is the product's promise.

**Don't**
- Don't use more than one tonal primary card per screen.
- Don't put gradients, blurs or glass over artwork or swatches.
- Don't borrow a pigment colour for a button, tab or status label.
- Don't round swatch strips into pills; they are paint chips, not progress bars.

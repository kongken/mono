---
version: alpha
name: Lime Runway
description: "A calm daily-money iOS style: a sage-stone canvas, borderless white cards, and one deep pine card per screen that carries the number that matters. Money left is always lime; money already spent is a quiet translucent grey; going over is a soft peach, never red. Three unit-based marks repeat everywhere — the split allowance band, the bead runway to payday, and the $100 goal tiles — so every amount is something you can count rather than a chart you have to read."
colors:
  primary: "#0E3B2E"
  accent: "#C6F26A"
  light:
    canvas: "#EEF0EA"
    surface: "#FFFFFF"
    well: "#E3E7DF"
    hairline: "#DADFD6"
    pine: "#0E3B2E"
    pine-soft: "#1C4D3E"
    lime: "#C6F26A"
    lime-soft: "#E4F5BE"
    lime-ink: "#34500A"
    peach: "#FFB38A"
    peach-soft: "#FFE4D4"
    peach-ink: "#8A3A10"
    mist: "#DCE6EE"
    mist-ink: "#33506B"
    sand: "#F0E8D3"
    sand-ink: "#6B5320"
    sage: "#6F9A86"
    ink: "#10201A"
    secondary: "#5C6962"
    tertiary: "#97A19B"
  dark:
    canvas: "#0B1512"
    surface: "#14211C"
    well: "#1D2C26"
    hairline: "#263730"
    pine: "#17503F"
    pine-soft: "#226351"
    lime: "#C6F26A"
    lime-soft: "#2C3D12"
    lime-ink: "#D6F598"
    peach: "#FFB38A"
    peach-soft: "#46281A"
    peach-ink: "#FFCDB0"
    mist: "#1F2D38"
    mist-ink: "#B5CBDD"
    sand: "#332C1A"
    sand-ink: "#E2D2A4"
    sage: "#7FAE98"
    ink: "#F1F4EE"
    secondary: "#A2ADA6"
    tertiary: "#6B7770"
typography:
  hero-figure: { fontFamily: SF Pro Rounded, fontSize: 84px, fontWeight: 600, lineHeight: 1.0, letterSpacing: -2.5px }
  figure: { fontFamily: SF Pro Rounded, fontSize: 52px, fontWeight: 600, lineHeight: 1.0, letterSpacing: -1.6px }
  title: { fontFamily: SF Pro, fontSize: 32px, fontWeight: 600, lineHeight: 1.1, letterSpacing: -0.9px }
  section: { fontFamily: SF Pro, fontSize: 19px, fontWeight: 600, lineHeight: 1.2, letterSpacing: -0.3px }
  row-title: { fontFamily: SF Pro, fontSize: 16px, fontWeight: 500, lineHeight: 1.25 }
  row-amount: { fontFamily: SF Pro Rounded, fontSize: 16.5px, fontWeight: 600, lineHeight: 1.0 }
  meta: { fontFamily: SF Pro, fontSize: 13.5px, fontWeight: 400, lineHeight: 1.3 }
  pill: { fontFamily: SF Pro, fontSize: 12.5px, fontWeight: 600, lineHeight: 1.0 }
  button: { fontFamily: SF Pro, fontSize: 16.5px, fontWeight: 600, lineHeight: 1.0 }
rounded:
  goal-tile: 8px
  glyph-tile: 14px
  tile: 26px
  card: 28px
  hero: 34px
  pill: 9999px
  tab-capsule: 9999px
spacing:
  margin: 20px
  card-padding: 20px
  card-gap: 14px
  row-height: 58px
  band-height: 16px
  button-height: 56px
  tab-height: 62px
---

# Design System: Lime Runway (iOS)

All dimensions are iOS points (front matter writes `px`; 1px = 1pt). Reference device: iPhone 17 Pro, 402pt wide.

## 1. Visual Theme & Atmosphere

Lime Runway is a money app built to lower the pulse. It answers one question — *how much can I spend today without thinking about it?* — and then gets out of the way. The canvas is a cool sage-stone (`#EEF0EA`), slightly green so that white cards feel fresh rather than clinical. Cards are borderless and shadowless; separation comes from the canvas showing through 14pt gutters.

Each screen has exactly **one pine card** (`#0E3B2E`): the place the eye lands. On Today it holds the safe-to-spend figure, on Activity the week, on Insights the calm-day count, on a goal the tile grid. Inside pine, **lime (`#C6F26A`) always means money that is still yours** — the remaining part of the band, today's bead, filled goal tiles.

The signature is **counting instead of charting** — three marks built from the same rounded units: the **allowance band** (a capsule split by a 3pt gap into spent and left), the **bead runway** (one bead per day until payday) and the **goal tiles** (a 10 × 4 grid where each tile is $100).

Numbers are set in SF Pro Rounded so they read friendly, with the dollar sign and cents shrunk to half size and dimmed: the whole dollars are the message.

**Key Characteristics:**
- Sage-stone canvas `#EEF0EA`; white cards, 28pt continuous radius, no border, no shadow
- One pine card per screen (34pt radius on heroes)
- Lime = left / saved; translucent white or pine = spent; peach = over. No red anywhere
- Rounded numerals with half-size dimmed `$` and cents
- Category glyphs in 42pt soft-tinted rounded squares
- Floating white tab capsule; selected tab expands into a pine pill with lime glyph + label
- A plain-language verdict pill on every day

## 2. Color Palette & Roles

### Structure
- **Canvas** `#EEF0EA` — the only page background.
- **Surface** `#FFFFFF` — cards, tiles, outlined buttons, the tab capsule.
- **Well** `#E3E7DF` — band tracks on white, empty states.
- **Hairline** `#DADFD6` (0.5pt) — only on floating chrome (tab capsule, circle buttons) and inset row separators.

### Ink
- **Ink** `#10201A` — titles, figures, row names. A green-black, never neutral black.
- **Secondary** `#5C6962` — labels, notes, legends.
- **Tertiary** `#97A19B` — dates, axis labels, dimmed `$` and cents on white.

### Meaning
- **Pine** `#0E3B2E` — hero cards, the primary button, the selected tab, "within allowance" bars.
- **Lime** `#C6F26A` — money left, money saved, today. On white it appears only as a fill with pine text or outline; text on white uses **Lime Ink** `#34500A` over **Lime Soft** `#E4F5BE`.
- **Peach** `#FFB38A` — over-allowance days and upcoming bills; tags use **Peach Soft** `#FFE4D4` with **Peach Ink** `#8A3A10`.

Category tints (sage, mist, sand) are content colour only. Body text pairs all clear WCAG AA.

## 3. Typography & Hierarchy

| Role | Font | Size | Weight | Tracking | Use |
|---|---|---|---|---|---|
| Hero figure | SF Pro Rounded | 84pt | 600 | −2.5 | Safe-to-spend today |
| Figure | SF Pro Rounded | 52–56pt | 600 | −1.6 | Average day, goal balance |
| Title | SF Pro | 32pt | 600 | −0.9 | Screen titles, goal name |
| Section | SF Pro | 19pt | 600 | −0.3 | Card headings |
| Row title | SF Pro | 16pt | 500 | 0 | Merchant names |
| Row amount | SF Pro Rounded | 16.5pt | 600 | 0 | Transaction amounts |
| Meta | SF Pro | 13.5pt | 400 | 0 | Category · time |
| Pill | SF Pro | 12.5pt | 600 | 0 | Verdict pills |

Principles: rounded for anything that is an amount, plain SF for anything that is a word. `$` and cents are 50% of the figure size and dimmed; the `$` is raised to cap height. All amounts use `.monospacedDigit()`. Sentence case throughout — no all-caps eyebrows, no letter-spaced labels.

## 4. Component & Surface Craft

- **Hero card**: pine, 34pt radius, 22pt padding. Label row with an "On track" status pill (white 10% fill, lime dot + text) → 84pt figure → 16pt allowance band → spent/allowance caption → 0.5pt white-12% rule → bead runway.
- **Allowance band**: full capsule track (white 16% on pine, Well on white); two capsules inside separated by a 3pt gap. When over, a single peach capsule fills the track.
- **Bead runway**: 13 marks spread edge to edge in a 22pt row. Today 18pt lime with 6pt pine pupil; ordinary days 8pt white-30% dots; bills 10pt peach diamonds; payday a 22pt lime capsule reading "Pay".
- **Transaction row**: 42pt tinted glyph square (14pt radius), name + note, right-aligned rounded amount. Inflows sit in a lime-soft capsule with lime-ink text; sweeps use a pine square with a lime moon.
- **Goal tiles**: 10 columns, 5pt gaps, 27pt tall, 8pt radius; filled = lime, empty = white 12%, current = lime rising from the bottom.
- **Buttons**: 56pt capsules. Primary = pine with lime label; secondary = white with hairline and ink label. Circle buttons are 44pt white with hairline.
- **Tab capsule**: floating, 44pt side margins, 6pt inner padding; selected item is a pine pill that expands to show its label in lime; others are 58pt icon-only in Secondary. Shadow `pine 10% / r22 / y10` — the only shadow in the system.

## 5. Layout, Spacing & Rhythm

- Screen margin 20pt; gap between every card 14pt; half tiles split the row with a 14pt gutter.
- Bottom content inset 120pt so the last row clears the tab capsule or the action bar.
- Floating bottom chrome (tab capsule, action bar) sits on a canvas fade: transparent at the top, 30pt above the chrome, reaching solid canvas behind it, so scrolled rows dissolve instead of colliding with the controls.
- Half tiles in a row share one height, top-aligned; their captions stay on a single line.

## 6. Data, Media & Interactive States

- **Daily bars**: one capsule per day, 3pt gaps, width derived from the card. Pine = within allowance, peach = over, today = lime with a 1.5pt pine outline. A dashed ink-35% line marks the allowance; it is named in the legend row (dashed swatch + "$86 a day", right-aligned) rather than by a label inside the plot, so nothing ever covers a bar.
- **Calm-day pips**: 9pt dots in rows of ten on pine — lime for calm, peach for over, white 14% for days not yet lived.
- **Pressed**: scale 0.97 and 8% darker fill. **Disabled**: 40% opacity. **Over allowance**: the figure stays ink/white; only the band and pill turn peach — the app never scolds.

## 7. Do's & Don'ts

**Do**
- Keep lime for money that is left or saved, and nothing else.
- Give every day a plain-language verdict pill.
- Draw amounts as countable units — band, beads, tiles, pips — before reaching for a chart.

**Don't**
- Don't use red, warning triangles or negative copy; over-spend is peach and matter-of-fact.
- Don't put borders or shadows on cards; the canvas gutter is the separator.
- Don't place lime text directly on white — use lime-ink on lime-soft.
- Don't use system `List`/`Form` grouped styling or a standard tab bar.

// The bar field of the slate band (components/Band.tsx): flat vertical bars that rise from the band's bottom edge,
// tall at both sides and low in the middle, where the words are. Pure geometry, so it can be checked without a browser.
// Nothing here is data: the field is decoration, hidden from assistive technology, and never stands for a figure.
// The shape comes from a fixed hash and not from Math.random, so a re-render or a resize never reshuffles it.

/** One column is a bar and the gap after it; a bar's length is a whole number of rows. */
export const PITCH = 8;
export const BAR = 4;
export const ROW = 12;
/** How many steps the light takes across the band. Bars of one step light up together. */
export const BEAMS = 40;
/** Below this width the words fill the whole line, so the bars stay under them instead of beside them. */
export const NARROW = 720;

/** The three flat tones a resting bar is drawn in, from the crest (quietest) down to the foot. */
export const TONES = 3;

export interface BarField {
  /** One SVG path per tone: the bars at rest. */
  rest: string[];
  /** One SVG path per beam, in the order the light reaches them; `at` runs from 0 to 1. */
  beams: { at: number; path: string }[];
}

/** A fixed pseudo-random number in [0, 1) for a pair of whole numbers. */
function hash(a: number, b: number): number {
  let h = Math.imul(a ^ 0x9e3779b9, 0x85ebca6b) ^ Math.imul(b ^ 0xc2b2ae35, 0x27d4eb2f);
  h = Math.imul(h ^ (h >>> 15), 0x2c1b3c6d);
  h ^= h >>> 13;
  return (h >>> 0) / 4294967296;
}

const ease = (t: number) => t * t * (3 - 2 * t);
const clamp = (t: number) => Math.min(1, Math.max(0, t));

/** Smooth noise over the plane: neighbouring bars get related values, so the outline reads as hills, not static. */
function noise(x: number, y: number): number {
  const x0 = Math.floor(x);
  const y0 = Math.floor(y);
  const fx = ease(x - x0);
  const fy = ease(y - y0);
  const top = hash(x0, y0) + (hash(x0 + 1, y0) - hash(x0, y0)) * fx;
  const bottom = hash(x0, y0 + 1) + (hash(x0 + 1, y0 + 1) - hash(x0, y0 + 1)) * fx;
  return top + (bottom - top) * fy;
}

/**
 * How high, in pixels, the bars may rise at `u` (0 left edge, 1 right edge). `room` is the free height under the
 * words: in the middle the bars never leave it, and in a narrow band, where the words fill the line, nowhere.
 */
export function crest(u: number, width: number, height: number, room: number): number {
  const low = Math.min(height, Math.max(0, room - ROW));
  const peak = width < NARROW ? low : Math.max(low, height * 0.84);
  const fromCentre = Math.abs(u - 0.5) * 2;
  return low + (peak - low) * ease(clamp((fromCentre - 0.6) / 0.4));
}

export function barField(width: number, height: number, room: number): BarField {
  const rest = Array.from({ length: TONES }, () => "");
  const beams = Array.from({ length: BEAMS }, () => "");
  const columns = Math.floor((width + PITCH - BAR) / PITCH);
  const rows = Math.ceil(height / ROW);
  if (columns < 1 || rows < 1 || room < ROW) return { rest, beams: [] };
  const left = (width - (columns * PITCH - (PITCH - BAR))) / 2;

  for (let column = 0; column < columns; column++) {
    const u = columns === 1 ? 0.5 : column / (columns - 1);
    const reach = Math.floor(crest(u, width, height, room) / ROW);
    // Hills of up to four rows plus a little unevenness, always taken off the reach and never added to it.
    const tall = Math.max(1, reach - Math.round(noise(column / 7, 0) * 4 + hash(column, 7)));
    for (let row = 0; row < tall; row++) {
      // Openings in the field: clusters of missing cells, never at the very foot.
      if (row > 0 && noise(column / 6 + 40, row / 2.2) > 0.7) continue;
      const below = tall - 1 - row;
      const tone = below < 2 ? 0 : below < 6 ? 1 : 2;
      const cell = `M${round(left + column * PITCH)} ${round(height - (row + 1) * ROW)}h${BAR}v${ROW}h-${BAR}z`;
      rest[tone] += cell;
      // The light leans: the foot of the field is reached first and the crest of the same column a little later.
      const at = u * 0.84 + (row / rows) * 0.16;
      beams[Math.min(BEAMS - 1, Math.floor(at * BEAMS))] += cell;
    }
  }
  return { rest, beams: beams.map((path, index) => ({ at: index / (BEAMS - 1), path })).filter((beam) => beam.path !== "") };
}

const round = (n: number) => Math.round(n * 2) / 2;

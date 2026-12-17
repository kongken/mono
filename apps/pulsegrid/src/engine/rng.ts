/** A small seedable generator (mulberry32). The state is one 32-bit integer so a game state stays plain data. */
export function nextRandom(state: number): { value: number; state: number } {
  const next = (state + 0x6d2b79f5) >>> 0;
  let t = next;
  t = Math.imul(t ^ (t >>> 15), t | 1);
  t ^= t + Math.imul(t ^ (t >>> 7), t | 61);
  return { value: ((t ^ (t >>> 14)) >>> 0) / 4294967296, state: next };
}

export interface Rng {
  rng: number;
}

/** A random float in [0, 1) drawn from `holder.rng`, which is advanced. */
export function random(holder: Rng): number {
  const { value, state } = nextRandom(holder.rng);
  holder.rng = state;
  return value;
}

export function randomInt(holder: Rng, minInclusive: number, maxInclusive: number): number {
  return minInclusive + Math.floor(random(holder) * (maxInclusive - minInclusive + 1));
}

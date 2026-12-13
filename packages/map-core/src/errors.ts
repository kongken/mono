/**
 * What a map `error` event means for the reader.
 *
 * - `tile`: one vector tile failed. One is not worth an alarm; all of them failing is (see {@link tilesUnavailable}).
 * - `style`: the style did not load, so there is nothing to draw.
 * - `source`: a source's own description (its TileJSON) failed after the style loaded, so that source will never
 *   deliver a tile.
 * - `resource`: a font, icon or other file failed after the style had loaded; labels may be incomplete.
 * - `ignore`: nothing the reader can act on, such as a non-network diagnostic after the style loaded (for example
 *   "Source layer … does not exist", which a tile that simply has no such layer produces).
 */
export type MapErrorKind = "tile" | "style" | "source" | "resource" | "ignore";

export interface MapErrorEvent {
  /** Present when the error belongs to a tile request. */
  tile?: unknown;
  /** The source the error belongs to, when it belongs to one. */
  sourceId?: unknown;
  error?: { status?: unknown; name?: unknown; message?: unknown } | null;
}

/** A request that did not get an answer: an HTTP status, or the browser's own "Failed to fetch". */
function isNetworkFailure(error: MapErrorEvent["error"]): boolean {
  if (!error) return false;
  if (typeof error.status === "number") return true;
  return error.name === "TypeError" || (typeof error.message === "string" && /failed to fetch|networkerror|load failed/i.test(error.message));
}

export function classifyMapError(event: MapErrorEvent | null | undefined, state: { styleReady: boolean }): MapErrorKind {
  if (event?.tile) return "tile";
  if (!state.styleReady) return "style";
  if (!isNetworkFailure(event?.error)) return "ignore";
  return typeof event?.sourceId === "string" && event.sourceId !== "" ? "source" : "resource";
}

/** Vector tiles that fail with none ever loaded before the tiles count as unavailable. */
export const TILE_FAILURE_LIMIT = 3;

export interface TileCounts {
  ok: number;
  failed: number;
}

/**
 * Whether the tiles are unavailable: none has ever loaded and either enough have failed, or the map has gone
 * idle (everything it asked for has settled) with failures and no success. A map that has drawn at least one
 * tile is not unavailable, however many others fail.
 */
export function tilesUnavailable(counts: TileCounts, options: { settled?: boolean; limit?: number } = {}): boolean {
  if (counts.ok > 0 || counts.failed === 0) return false;
  return counts.failed >= (options.limit ?? TILE_FAILURE_LIMIT) || Boolean(options.settled);
}

/** Without a loaded style and a first vector tile after this long, the reader is told the map is slow or down. */
export const LOAD_TIMEOUT_MS = 15000;

/** Whether loading has taken too long: the style is not ready, or no vector tile has arrived, past the timeout. */
export function isSlowLoad(state: { styleReady: boolean; tilesOk: number; elapsedMs: number }, timeoutMs: number = LOAD_TIMEOUT_MS): boolean {
  if (state.elapsedMs < timeoutMs) return false;
  return !(state.styleReady && state.tilesOk > 0);
}

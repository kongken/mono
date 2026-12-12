export type MapErrorKind = "style" | "resource" | "ignore";

type ErrorLike = { status?: unknown; url?: unknown } | null | undefined;

/**
 * What a MapLibre `error` event that is not about a vector tile means for the visitor.
 *
 * - `style`: the style (or the standard style behind the active theme) did not load or is unusable.
 * - `resource`: a font, icon or other file failed after the style loaded; labels may be incomplete.
 * - `ignore`: nothing the visitor can act on. A failed request for the standard style while the game theme is
 *   drawn is a stale answer to a load the visitor already switched away from. A non-network diagnostic after the
 *   style loaded (for example "Source layer … does not exist", which a tile that simply has no such layer
 *   produces) is not a failed resource.
 */
export function classifyMapError(error: ErrorLike, state: { styleReady: boolean; theme: "game" | "standard"; styleUrl: string }): MapErrorKind {
  const network = typeof error?.status === "number";
  if (network && state.theme === "game" && error?.url === state.styleUrl) return "ignore";
  if (!state.styleReady) return "style";
  return network ? "resource" : "ignore";
}

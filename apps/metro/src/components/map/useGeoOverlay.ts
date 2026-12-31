import { useCallback, useEffect, useMemo, useState } from "react";
import { cachedGeoCity, cachedGeoManifest, createGeoCache, type GeoCache } from "@kongken/map-core/geo-fetch";
import { fitExtent, geoCityIn, type GeoBBox, type GeoCity, type GeoManifest } from "@kongken/map-core/geo-package";

/** What the overlay is doing, as the map frame reports it. */
export type OverlayState = "off" | "loading" | "drawn" | "error" | "absent";

export interface Overlay {
  state: OverlayState;
  /** Why the network is not drawn, when it could not be read; a reader can retry. */
  error?: string;
  /** What the package says it is, once read: its snapshot, its credit and its NOTICE. */
  manifest?: GeoManifest;
  /** The city's document, once read. */
  city?: GeoCity;
  /** The extent to fit: the document's own, else the manifest's, else the catalog position. */
  extent: GeoBBox | null;
  retry: () => void;
}

/** One page's read cache: shared by every map on the page, so opening a city twice reads the package once. */
let pageCache: GeoCache | undefined;
const cache = () => (pageCache ??= createGeoCache());

export interface OverlayInput {
  /** The build's package address; empty means this build draws no network. */
  base: string;
  slug: string;
  position: { latitude: number; longitude: number } | null;
}

/**
 * The result of one read, tagged with what it was a read of. Tagging rather than clearing on every new attempt means
 * a previous city's result is never shown for the next one, and an attempt that has been superseded writes nothing.
 */
interface Read {
  key: string;
  state: OverlayState;
  manifest?: GeoManifest;
  city?: GeoCity;
  error?: string;
}

/**
 * Reads the geographic package for one city: the manifest, then the city's document, each at most once per page
 * (`cachedGeoManifest` / `cachedGeoCity`), and only when the map is actually on screen — the caller renders this hook
 * from the map component, which the page mounts only when its tab is opened.
 *
 * Nothing here paints. A failure is a state, not an exception: the base map keeps working and the frame says what
 * could not be read and offers a retry. The effect writes state only when a read settles, never synchronously on the
 * way in, so a new attempt shows "loading" by derivation rather than by a second render.
 */
export function useGeoOverlay({ base, slug, position }: OverlayInput): Overlay {
  const [read, setRead] = useState<Read>();
  const [attempt, setAttempt] = useState(0);
  const key = `${base}\u0000${slug}\u0000${attempt}`;

  useEffect(() => {
    if (!base) return;
    let live = true;
    void (async () => {
      const settle = (next: Omit<Read, "key">) => {
        if (live) setRead({ key, ...next });
      };
      const manifestRead = await cachedGeoManifest(cache(), base);
      if (!manifestRead.ok) return settle({ state: "error", error: manifestRead.error });
      const entry = geoCityIn(manifestRead.value, slug);
      // The package is fine; it just does not cover this city. That is not an error to retry.
      if (!entry) return settle({ state: "absent", manifest: manifestRead.value });
      const cityRead = await cachedGeoCity(cache(), base, entry);
      if (!cityRead.ok) return settle({ state: "error", manifest: manifestRead.value, error: cityRead.error });
      settle({ state: "drawn", manifest: manifestRead.value, city: cityRead.value });
    })();
    return () => { live = false; };
  }, [base, slug, key]);

  // Only a read of this exact key is shown: anything else is a read of another city, or of an earlier attempt.
  const current = base && read?.key === key ? read : undefined;
  const state: OverlayState = !base ? "off" : current?.state ?? "loading";

  const extent = useMemo(() => {
    const center: [number, number] | null = position ? [position.longitude, position.latitude] : null;
    if (current?.city) return fitExtent(current.city.bbox, center);
    if (current?.manifest) return fitExtent(geoCityIn(current.manifest, slug)?.bbox, center);
    return null;
  }, [current, position, slug]);

  const retry = useCallback(() => setAttempt((n) => n + 1), []);

  return { state, error: current?.error, manifest: current?.manifest, city: current?.city, extent, retry };
}

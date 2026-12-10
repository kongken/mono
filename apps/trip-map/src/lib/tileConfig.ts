import {
  describeTileSource,
  describeVectorSource,
  resolveTileConfig,
  resolveVectorBasemap,
} from "@/lib/tiles";

/** Build-time raster tile source shared by the map and the basemap messages. */
export const TILES = resolveTileConfig({
  VITE_OSM_TILE_URL: import.meta.env.VITE_OSM_TILE_URL,
  VITE_OSM_TILE_MAX_ZOOM: import.meta.env.VITE_OSM_TILE_MAX_ZOOM,
  VITE_OSM_TILE_ATTRIBUTION: import.meta.env.VITE_OSM_TILE_ATTRIBUTION,
  VITE_OSM_TILE_PROVIDER: import.meta.env.VITE_OSM_TILE_PROVIDER,
  VITE_OSM_TILE_VERSION: import.meta.env.VITE_OSM_TILE_VERSION,
});

/** The PNG basemap, which is also the fallback of the vector basemap. */
export const PNG_SOURCE = describeTileSource(TILES);

/** Build-time vector basemap (off unless VITE_VECTOR_BASEMAP_STYLE_URL is valid). */
export const VECTOR = resolveVectorBasemap({
  VITE_VECTOR_BASEMAP_STYLE_URL: import.meta.env.VITE_VECTOR_BASEMAP_STYLE_URL,
  VITE_VECTOR_BASEMAP_MAX_ZOOM: import.meta.env.VITE_VECTOR_BASEMAP_MAX_ZOOM,
});

/** What the toggle and the map label call the basemap the visitor asked for. */
export const TILE_SOURCE = VECTOR.enabled
  ? describeVectorSource(VECTOR, TILES)
  : PNG_SOURCE;

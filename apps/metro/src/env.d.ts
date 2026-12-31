/// <reference types="vite/client" />

/**
 * The optional city-map style address (VITE_METRO_MAP_STYLE_URL), validated and normalised by vite.config.ts at
 * build time: the empty string means the build has no geographic map at all.
 */
declare const __METRO_MAP_STYLE_URL__: string;

/**
 * The optional base address of the static geographic package (VITE_METRO_GEOJSON_BASE_URL), validated and
 * normalised by vite.config.ts at build time: the empty string means the build draws no line network, which is the
 * plain base map. A build with an address but no map style is refused at build time, so this being set implies
 * `__METRO_MAP_STYLE_URL__` is set too.
 */
declare const __METRO_GEO_BASE_URL__: string;

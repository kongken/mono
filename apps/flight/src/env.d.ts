/// <reference types="vite/client" />

/**
 * The optional airport-map style address (VITE_FLIGHT_MAP_STYLE_URL), validated and normalised by vite.config.ts
 * at build time: the empty string means the build has no map at all.
 */
declare const __FLIGHT_MAP_STYLE_URL__: string;

/**
 * True when the build offers the global airport directory (VITE_FLIGHT_DIRECTORY=1), decided by vite.config.ts.
 * False removes every directory component from the bundle.
 */
declare const __FLIGHT_DIRECTORY__: boolean;

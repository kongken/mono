/// <reference types="vite/client" />

interface ImportMetaEnv {
  /** Address of the map style (see src/lib/config.ts); unset means the default. */
  readonly VITE_PULSEGRID_STYLE_URL?: string;
}
